//go:build darwin || linux

package main

import (
	"bufio"
	"context"
	"crypto/sha256"
	"crypto/subtle"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"pulse/internal/desktop"
	"pulse/internal/shield"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

//go:embed index.html
var page []byte

type Disk struct {
	Name, Path  string
	Used, Total uint64
}
type Process struct {
	parent            int
	PID               int
	Name              string
	exe               string
	RAM               uint64
	CPU               float64
	Group             string
	TCP               int
	Peak, Write, Rate uint64
}
type Report struct {
	Platform                 string
	At                       int64
	CPU, GPU                 float64
	RAM, Total               uint64
	Disks                    []Disk
	Idle                     int64
	Top                      []Process
	Codex, Count             int
	Projects                 []string
	Sessions, Files, Skipped int
	Size                     int64
	All                      []Process `json:"-"`
}
type Style struct {
	Scale             int
	Mint, Wide, Plain bool
	Hidden, Order     []string
}

var style struct {
	sync.Mutex
	path string
	data Style
}

func preferences(w http.ResponseWriter, r *http.Request) {
	style.Lock()
	defer style.Unlock()
	if r.Method == "POST" {
		if style.path == "" {
			http.Error(w, "config", 500)
			return
		}
		var d Style
		if json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&d) != nil || d.Scale < 75 || d.Scale > 175 {
			http.Error(w, "settings", 400)
			return
		}
		b, _ := json.Marshal(d)
		f, e := os.CreateTemp(filepath.Dir(style.path), "widget-")
		if e != nil {
			http.Error(w, "config", 500)
			return
		}
		defer os.Remove(f.Name())
		_, e = f.Write(b)
		ec := f.Close()
		if e != nil || ec != nil || os.Rename(f.Name(), style.path) != nil {
			http.Error(w, "save", 500)
			return
		}
		style.data = d
	}
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(style.data)
}

var state struct {
	sync.Mutex
	r Report
}

func cmd(path string, args ...string) string {
	ctx, stop := context.WithTimeout(context.Background(), 4*time.Second)
	defer stop()
	c := exec.CommandContext(ctx, path, args...)
	c.Env = append(os.Environ(), "LC_ALL=C")
	b, e := c.Output()
	if e != nil {
		return ""
	}
	return string(b)
}
func number(s string) uint64    { n, _ := strconv.ParseUint(strings.TrimSpace(s), 10, 64); return n }
func percent(n float64) float64 { return min(100, max(0, n)) }
func disk(path string, name string) (Disk, bool) {
	var s syscall.Statfs_t
	if syscall.Statfs(path, &s) != nil || s.Blocks == 0 || uint64(s.Bfree) > uint64(s.Blocks) {
		return Disk{}, false
	}
	return Disk{name, path, (uint64(s.Blocks) - uint64(s.Bfree)) * uint64(s.Bsize), uint64(s.Blocks) * uint64(s.Bsize)}, true
}
func collectCodex(home string) {
	base := os.Getenv("CODEX_HOME")
	if !filepath.IsAbs(base) {
		base = filepath.Join(home, ".codex")
	}
	total, skipped, files := 0, 0, 0
	var size int64
	projects := map[string]bool{}
	for _, folder := range []string{"sessions", "archived_sessions"} {
		dir := filepath.Join(base, folder)
		if _, e := os.Lstat(dir); os.IsNotExist(e) {
			continue
		}
		filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
			if err != nil || d.Type()&os.ModeSymlink != 0 {
				skipped++
				return nil
			}
			if d.IsDir() {
				return nil
			}
			if files >= 50000 {
				skipped++
				return fs.SkipAll
			}
			if info, e := d.Info(); e == nil {
				size += info.Size()
				files++
			} else {
				skipped++
			}
			if !d.Type().IsRegular() || !strings.HasPrefix(d.Name(), "rollout-") || !strings.HasSuffix(path, ".jsonl") {
				return nil
			}
			total++
			if total > 2500 {
				skipped++
				return nil
			}
			f, e := os.Open(path)
			if e != nil {
				skipped++
				return nil
			}
			scan := bufio.NewScanner(io.LimitReader(f, 256<<10))
			scan.Buffer(make([]byte, 4096), 256<<10)
			var meta struct {
				Type    string
				Payload struct{ Cwd string }
			}
			if scan.Scan() && json.Unmarshal(scan.Bytes(), &meta) == nil && meta.Type == "session_meta" && meta.Payload.Cwd != "" {
				projects[meta.Payload.Cwd] = true
			} else {
				skipped++
			}
			f.Close()
			if total%16 == 0 {
				time.Sleep(10 * time.Millisecond)
			}
			return nil
		})
	}
	var names []string
	for name := range projects {
		names = append(names, name)
	}
	sort.Strings(names)
	state.Lock()
	defer state.Unlock()
	state.r.Projects = names
	state.r.Sessions = total
	state.r.Size = size
	state.r.Files = files
	state.r.Skipped = skipped
}
func startup(home string) map[string]string {
	files := map[string]string{}
	paths := []string{filepath.Join(home, ".config/autostart"), filepath.Join(home, ".config/systemd/user"), "/etc/xdg/autostart", "/etc/systemd/system", "/etc/cron.d", "/etc/profile.d", filepath.Join(home, ".config/systemd/user/default.target.wants")}
	if runtime.GOOS == "darwin" {
		paths = []string{filepath.Join(home, "Library/LaunchAgents"), "/Library/LaunchAgents", "/Library/LaunchDaemons"}
	}
	for _, root := range paths {
		if st, e := os.Lstat(root); e != nil || !st.IsDir() {
			continue
		}
		list, _ := os.ReadDir(root)
		for _, item := range list {
			if item.IsDir() || len(files) >= 2048 {
				continue
			}
			p := filepath.Join(root, item.Name())
			if item.Type()&os.ModeSymlink != 0 {
				target, _ := os.Readlink(p)
				files[p] = target
				continue
			}
			if !item.Type().IsRegular() {
				continue
			}
			f, e := os.OpenFile(p, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
			if e != nil {
				continue
			}
			h := sha256.New()
			io.Copy(h, io.LimitReader(f, 1<<20))
			f.Close()
			files[p] = hex.EncodeToString(h.Sum(nil))
		}
	}
	addProfiles(files, home)
	return files
}
func delta(old, now map[string]string) []string {
	var changes []string
	for k, v := range now {
		if prev, ok := old[k]; !ok || prev != v {
			changes = append(changes, "Изменение автозапуска · "+filepath.Base(k))
		}
	}
	for k := range old {
		if _, ok := now[k]; !ok {
			changes = append(changes, "Удалена запись · "+filepath.Base(k))
		}
	}
	return changes
}
func handler(host, key string, quit func()) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Referrer-Policy", "no-referrer")
		w.Header().Set("Content-Security-Policy", "default-src 'none'; script-src 'self' 'unsafe-inline'; style-src 'unsafe-inline'; connect-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'none'")
		if r.Host != host || r.Header.Get("Sec-Fetch-Site") == "cross-site" {
			http.Error(w, "Forbidden", 403)
			return
		}
		if r.URL.Path == "/settings.js" && r.Method == "GET" {
			desktop.Script(w)
			return
		}
		if r.URL.Path == "/" && r.Method == "GET" {
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Write(page)
			return
		}
		if subtle.ConstantTimeCompare([]byte(key), []byte(r.Header.Get("X-Pulse"))) != 1 {
			http.Error(w, "Forbidden", 403)
			return
		}
		if r.Header.Get("Origin") != "" && r.Header.Get("Origin") != "http://"+host {
			http.Error(w, "Forbidden", 403)
			return
		}
		if r.Method == "GET" && r.URL.Path == "/ping" {
			io.WriteString(w, "pulse")
			return
		}
		if r.Method == "POST" && nativeCommand(w, r.URL.Path) {
			return
		}
		if r.URL.Path == "/shield" {
			shield.App.Handle(w, r)
			return
		}
		if r.URL.Path == "/control" {
			desktop.App.Handle(w, r)
			return
		}
		if extra(w, r) {
			return
		}
		if r.URL.Path == "/settings" && (r.Method == "GET" || r.Method == "POST") {
			preferences(w, r)
			return
		}
		if r.URL.Path == "/stop" && r.Method == "POST" {
			w.Write([]byte("ok"))
			if f, ok := w.(http.Flusher); ok {
				f.Flush()
			}
			go quit()
			return
		}
		if r.URL.Path != "/status" || r.Method != "GET" {
			http.NotFound(w, r)
			return
		}
		state.Lock()
		data, _ := json.Marshal(state.r)
		state.Unlock()
		w.Header().Set("Content-Type", "application/json")
		w.Write(data)
	})
}
func init() { runtime.LockOSThread() }

func main() {
	if desktop.VersionCommand() {
		return
	}
	defer desktop.App.Finish()
	if len(os.Args) > 1 && os.Args[1] == "--check" {
		r := Report{CPU: -1, GPU: -1}
		metrics(&r, 0)
		time.Sleep(350 * time.Millisecond)
		metrics(&r, 1)
		fmt.Printf("%s/%s disks=%d memory=%t cpu=%.1f gpu=%.1f processes=%d\n", runtime.GOOS, runtime.GOARCH, len(r.Disks), r.Total > 0, r.CPU, r.GPU, len(processes()))
		if len(r.Disks) == 0 || r.Total == 0 || r.CPU < 0 || len(processes()) == 0 {
			os.Exit(1)
		}
		return
	}
	flag := ""
	if len(os.Args) > 1 {
		flag = os.Args[1]
	}
	if e := run(flag); e != nil {
		fmt.Fprintln(os.Stderr, e)
		os.Exit(1)
	}
}
