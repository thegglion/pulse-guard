//go:build darwin || linux

package main

import (
	"bufio"
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"syscall"
	"time"
)

type Event struct {
	At         int64
	Text, Kind string
	Level      int
	Away       bool
}
type Defense struct {
	Engine, Status, Platform, Error                                        string
	Scanned, Infected, Failures, Extensions, Startup, Skipped, Connections int
	Running, Auto, AC                                                      bool
	Last, Inventory                                                        int64
}

var guard struct {
	sync.Mutex
	view      Defense
	cancel    context.CancelFunc
	lastAlert int64
	log       []Event
}

func protection() (Defense, []Event) {
	guard.Lock()
	defer guard.Unlock()
	return guard.view, append([]Event(nil), guard.log...)
}
func loadJournal() {
	for _, name := range []string{"journal.prev", "journal.jsonl"} {
		p := filepath.Join(baseDir, name)
		f, e := os.OpenFile(p, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
		if e != nil {
			continue
		}
		if i, e := f.Stat(); e == nil && i.Mode().IsRegular() {
			if i.Size() > 256<<10 {
				f.Seek(-256<<10, io.SeekEnd)
			}
			scan := bufio.NewScanner(f)
			for scan.Scan() {
				var v Event
				if json.Unmarshal(scan.Bytes(), &v) == nil {
					guard.log = append(guard.log, v)
				}
			}
		}
		f.Close()
	}
	record("system", "Наблюдение запущено", 0)
}
func record(kind, text string, level int) {
	state.Lock()
	away := state.r.Idle >= 300
	state.Unlock()
	v := Event{time.Now().Unix(), text, kind, level, away}
	notify := level > 0 && options().Notify
	guard.Lock()
	defer guard.Unlock()
	if notify && v.At-guard.lastAlert >= 120 {
		guard.lastAlert = v.At
		go func() {
			if runtime.GOOS == "darwin" {
				cmd("/usr/bin/osascript", "-e", `display notification "Есть новые предупреждения. Откройте журнал." with title "Pulse Guard"`)
			} else {
				cmd("/usr/bin/notify-send", "Pulse Guard", "Есть новые предупреждения. Откройте журнал.")
			}
		}()
	}
	guard.log = append(guard.log, v)
	if len(guard.log) > 500 {
		guard.log = guard.log[len(guard.log)-500:]
	}
	p := filepath.Join(baseDir, "journal.jsonl")
	if i, e := os.Lstat(p); e == nil && i.Size() >= 16<<20 {
		if os.Rename(p, filepath.Join(baseDir, "journal.prev")) != nil {
			guard.view.Error = "Ошибка ротации журнала"
			return
		}
	}
	f, e := os.OpenFile(p, os.O_WRONLY|os.O_APPEND|os.O_CREATE|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0600)
	if e == nil {
		e = json.NewEncoder(f).Encode(v)
		f.Close()
	}
	if e != nil {
		guard.view.Error = "Ошибка записи журнала"
	}
}
func canWork() bool {
	state.Lock()
	r := state.r
	state.Unlock()
	if r.Idle < 300 || r.CPU < 0 || r.CPU > 25 || r.GPU > 45 || time.Now().Unix()-r.At > 25 {
		return false
	}
	guard.Lock()
	ac := guard.view.AC
	guard.Unlock()
	return ac && !options().Paused
}
func mains() bool {
	if runtime.GOOS == "darwin" {
		return strings.Contains(cmd("/usr/bin/pmset", "-g", "batt"), "AC Power")
	}
	paths, _ := filepath.Glob("/sys/class/power_supply/*/status")
	for _, p := range paths {
		v, _ := os.ReadFile(p)
		if strings.TrimSpace(string(v)) == "Discharging" {
			return false
		}
	}
	return true
}
func risky(path string, i os.FileInfo) bool {
	if i.Mode()&0111 != 0 {
		return true
	}
	switch strings.ToLower(filepath.Ext(path)) {
	case ".sh", ".command", ".run", ".py", ".js", ".appimage", ".so", ".dylib", ".dmg", ".pkg", ".desktop", ".plist", ".jar", ".deb", ".rpm", ".docm", ".xlsm", ".crx":
		return true
	}
	return false
}
func engine() string {
	paths := []string{"/usr/bin/clamscan", "/usr/local/bin/clamscan"}
	if runtime.GOOS == "darwin" {
		paths = append(paths, "/opt/homebrew/bin/clamscan")
	}
	for _, p := range paths {
		if s, e := os.Stat(p); e == nil && s.Mode().IsRegular() && s.Mode()&0111 != 0 && s.Mode()&0002 == 0 {
			return p
		}
	}
	return ""
}
func stopAV() {
	guard.Lock()
	defer guard.Unlock()
	if guard.cancel != nil {
		guard.cancel()
	}
}
func startAV(roots []string, auto bool) error {
	exe := engine()
	if exe == "" {
		return fmt.Errorf("ClamAV не найден. Установите clamscan и обновите базы")
	}
	if len(roots) == 0 {
		return denied
	}
	for _, p := range roots {
		if !validRoot(p) {
			return denied
		}
	}
	guard.Lock()
	defer guard.Unlock()
	if guard.cancel != nil {
		return fmt.Errorf("Проверка уже запущена")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Hour)
	guard.cancel = cancel
	g := &guard.view
	g.Running = true
	g.Auto = auto
	g.Infected = 0
	g.Scanned = 0
	g.Failures = 0
	g.Status = "Проверка ClamAV"
	go func() {
		defer cancel()
		record("av", "Начата проверка ClamAV", 0)
		for _, p := range roots {
			if auto && !canWork() {
				cancel()
				break
			}
			if ctx.Err() != nil {
				break
			}
			scanAV(ctx, exe, p)
			if runtime.GOOS == "darwin" && p == "/" && ctx.Err() == nil {
				if a, e := os.Stat("/"); e == nil {
					if b, e := os.Stat("/Users"); e == nil && id(a).dev != id(b).dev {
						scanAV(ctx, exe, "/Users")
					}
				}
			}
		}
		guard.Lock()
		g.Running = false
		guard.cancel = nil
		g.Last = time.Now().Unix()
		lvl := 0
		g.Status = "Проверка завершена"
		if ctx.Err() != nil {
			g.Status = "Проверка прервана"
		} else if g.Failures > 0 || g.Scanned == 0 {
			g.Status = "Проверка неполная. Проверьте доступ и базы ClamAV"
			lvl = 1
		}
		if g.Infected > 0 {
			g.Status = "Обнаружения ClamAV"
			lvl = 2
		}
		summary := fmt.Sprintf("%s · файлов %d · обнаружений %d · ошибок %d", g.Status, g.Scanned, g.Infected, g.Failures)
		guard.Unlock()
		record("av", summary, lvl)
		if auto && ctx.Err() == nil && lvl == 0 {
			store.Lock()
			store.opts.LastFull = time.Now().Unix()
			if !store.invalid {
				_ = saveLocal("options.json", store.opts)
			}
			store.Unlock()
		}
	}()
	return nil
}
func scanAV(ctx context.Context, exe, p string, db ...string) {
	args := []string{"--recursive=yes", "--infected", "--follow-dir-symlinks=0", "--follow-file-symlinks=0", "--cross-fs=no", "--exclude-dir=^/(proc|sys|dev|run|net|Network|System/Volumes)(/|$)", p}
	args = append(db, args...)
	if _, e := os.Stat("/usr/bin/nice"); e == nil {
		args = append([]string{"-n", "15", exe}, args...)
		exe = "/usr/bin/nice"
	}
	c := exec.CommandContext(ctx, exe, args...)
	c.Env = append(os.Environ(), "LC_ALL=C")
	reader, e := c.StdoutPipe()
	if e != nil || c.Start() != nil {
		guard.Lock()
		guard.view.Failures++
		guard.Unlock()
		return
	}
	var scanned, found, failed int
	s := bufio.NewScanner(reader)
	for s.Scan() {
		line := s.Text()
		if strings.HasSuffix(line, " FOUND") {
			record("detection", line, 2)
		}
		if strings.HasPrefix(line, "Scanned files:") {
			fmt.Sscanf(line, "Scanned files: %d", &scanned)
		}
		if strings.HasPrefix(line, "Infected files:") {
			fmt.Sscanf(line, "Infected files: %d", &found)
		}
		if strings.HasPrefix(line, "Total errors:") {
			fmt.Sscanf(line, "Total errors: %d", &failed)
		}
	}
	if s.Err() != nil {
		reader.Close()
		failed++
	}
	e = c.Wait()
	if e != nil {
		if c.ProcessState.ExitCode() == 1 {
			found = max(found, 1)
		} else {
			failed = max(failed, 1)
		}
	}
	guard.Lock()
	guard.view.Scanned += scanned
	guard.view.Infected += found
	guard.view.Failures += failed
	guard.Unlock()
}
func inventory(home string) (map[string]string, int, int, int) {
	files := startup(home)
	starts := len(files)
	ext, gaps := 0, 0
	root := filepath.Join(home, ".config")
	names := []string{"google-chrome", "chromium", "BraveSoftware/Brave-Browser", "microsoft-edge", "vivaldi"}
	if runtime.GOOS == "darwin" {
		root = filepath.Join(home, "Library/Application Support")
		names = []string{"Google/Chrome", "Chromium", "BraveSoftware/Brave-Browser", "Microsoft Edge", "Vivaldi"}
	}
	budget := int64(128 << 20)
	for _, name := range names {
		profiles, _ := filepath.Glob(filepath.Join(root, name, "*", "Extensions"))
		for _, dir := range profiles {
			versions, _ := filepath.Glob(filepath.Join(dir, "*", "*"))
			for _, v := range versions {
				if budget <= 0 || ext >= 512 {
					gaps++
					continue
				}
				if !canonical(v) {
					gaps++
					continue
				}
				h := sha256.New()
				count := 0
				filepath.WalkDir(v, func(path string, d os.DirEntry, e error) error {
					if e != nil || d.Type()&os.ModeSymlink != 0 {
						gaps++
						return nil
					}
					if d.IsDir() {
						return nil
					}
					switch strings.ToLower(filepath.Ext(path)) {
					case ".js", ".mjs", ".json", ".html", ".wasm":
					default:
						return nil
					}
					if !d.Type().IsRegular() {
						return nil
					}
					if budget <= 0 || count >= 4096 {
						gaps++
						return filepath.SkipAll
					}
					f, e := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
					if e != nil {
						gaps++
						return nil
					}
					defer f.Close()
					fmt.Fprintln(h, strings.TrimPrefix(path, v))
					n, err := io.Copy(h, io.LimitReader(f, budget))
					budget -= n
					if err != nil {
						gaps++
					}
					count++
					if count%64 == 0 {
						time.Sleep(10 * time.Millisecond)
					}
					return nil
				})
				if count > 0 && budget > 0 {
					files["ext:"+v] = fmt.Sprintf("%x", h.Sum(nil))
					ext++
				}
			}
		}
	}
	return files, starts, ext, gaps
}
func compareInventory(before, after map[string]string) {
	n := 0
	for k, v := range after {
		if old, ok := before[k]; !ok || old != v {
			if strings.HasPrefix(k, "ext:") {
				lvl := 1
				if ok {
					lvl = 2
				}
				record("extension", "Изменение расширения · "+filepath.Base(filepath.Dir(k))+" · "+filepath.Base(k), lvl)
			} else {
				record("startup", "Изменение автозапуска · "+filepath.Base(k), 1)
			}
			n++
			if n >= 80 {
				record("guard", "Достигнут предел событий за проход", 1)
				return
			}
		}
	}
	for k := range before {
		if _, ok := after[k]; !ok {
			record("inventory", "Удалена запись · "+filepath.Base(k), 0)
			n++
			if n >= 80 {
				return
			}
		}
	}
}
func updateInventory() {
	fresh, starts, ext, gaps := inventory(homeDir)
	var prev map[string]string
	if e := readLocal("baseline.json", &prev); e == nil && prev != nil {
		compareInventory(prev, fresh)
	} else {
		record("guard", "Первый снимок контроля. Подлинность не установлена", 0)
	}
	if gaps == 0 && saveLocal("baseline.json", fresh) != nil {
		record("guard", "Ошибка записи контрольного снимка", 1)
	}
	platform := "Linux"
	if runtime.GOOS == "darwin" {
		platform = "macOS · " + strings.TrimSpace(cmd("/usr/sbin/spctl", "--status"))
		if _, e := os.Stat("/Library/Apple/System/Library/CoreServices/XProtect.bundle"); e == nil {
			platform += " · XProtect установлен"
		}
	} else {
		if _, e := os.Stat("/sys/module/apparmor"); e == nil {
			platform += " · AppArmor"
		}
		if b, e := os.ReadFile("/sys/fs/selinux/enforce"); e == nil && strings.TrimSpace(string(b)) == "1" {
			platform += " · SELinux enforcing"
		}
	}
	guard.Lock()
	defer guard.Unlock()
	g := &guard.view
	g.Platform = platform
	g.Extensions = ext
	g.Startup = starts
	g.Skipped = gaps
	g.Inventory = time.Now().Unix()
	g.Engine = engine()
}
func disksAndProjects() []string {
	var roots []string
	for _, d := range drives() {
		roots = append(roots, d.Path)
	}
	return roots
}
func guardLoop() {
	go reviewIdle()
	var lastScan, lastProjects, lastAV, lastInv int64
	for {
		now := time.Now().Unix()
		ac := mains()
		guard.Lock()
		guard.view.AC = ac
		auto := guard.view.Auto && guard.view.Running
		guard.Unlock()
		idle := canWork()
		if auto && (!idle || !options().IdleAV) {
			stopAV()
		}
		o := options()
		if !o.Paused {
			if now-lastInv >= 300 {
				updateInventory()
				lastInv = now
			}
			if idle && o.IdleAV && now-o.LastFull > 7*86400 && now-lastAV > 1800 && engine() != "" {
				if startAV(disksAndProjects(), true) == nil {
					lastAV = now
				}
			}
			if roots := projects(); now-lastProjects > 1800 && len(roots) > 0 {
				if startScan(roots[:min(len(roots), 32)], false) == nil {
					lastProjects = now
				}
			}
			if now-lastScan > 7200 && len(drives()) > 0 && (idle || lastScan == 0) {
				if startScan(disksAndProjects(), idle) == nil {
					lastScan = now
				}
			}
		}
		time.Sleep(8 * time.Second)
	}
}
