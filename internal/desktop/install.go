package desktop

import (
	"context"
	"debug/buildinfo"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/pelletier/go-toml/v2"
)

type location struct{ Path, Version, Hash string }

// v1.2 had no installation record. Only recognise its published executable,
// even if an old startup entry or MCP profile points at another program.
var previous = map[string]string{
	"windows/amd64": "E32BB4A8F00BE7951AA14E8F14142422BEB78F953EE0E1CED4F276E960540B5A",
	"darwin/arm64":  "1CF1A374900A76BB96B3D61615AE5AE0F78AC8701835BC168045E8DABF2439CA",
	"darwin/amd64":  "83FA181DB2B29FC0A0D541AE5BBE5D32BE2D4F0F766DDB253EC3473F2139FB9D",
	"linux/amd64":   "162F2C122707B1A5F47CBE528BC461EF83DC18CF2BD2559454804DAEF03FCB7D",
	"linux/arm64":   "338FA21948C3B1EC1725F468418DCA0C6FAEC7E91053DC8742FD9CC312FFC6C8",
}

func targetOf(path string) string {
	if !filepath.IsAbs(path) || strings.HasPrefix(path, `\\`) || filepath.Clean(path) != path {
		return ""
	}
	if runtime.GOOS == "darwin" {
		root := filepath.Dir(filepath.Dir(filepath.Dir(path)))
		if !strings.HasSuffix(root, ".app") || executable(root) != path || strings.Contains(root, "/AppTranslocation/") {
			return ""
		}
		return root
	}
	if runtime.GOOS == "windows" && !strings.EqualFold(filepath.Ext(path), ".exe") {
		return ""
	}
	return path
}
func (l location) valid() bool {
	if targetOf(l.Path) == "" || l.Hash == "" || !versionPattern.MatchString("v"+l.Version) {
		return false
	}
	if runtime.GOOS == "darwin" {
		for d := filepath.Dir(l.Path); ; d = filepath.Dir(d) {
			i, e := os.Lstat(d)
			if e != nil || !i.IsDir() {
				return false
			}
			if d == targetOf(l.Path) {
				break
			}
		}
	}
	if digest(l.Path) != l.Hash {
		return false
	}
	info, e := buildinfo.ReadFile(l.Path)
	return e == nil && info.Main.Path == "pulse" && (info.Path == "pulse" || info.Path == "pulse/portable")
}
func (m *Manager) locate() {
	self := location{Path: m.exe, Version: Version, Hash: digest(m.exe)}
	m.target = self
	file := filepath.Join(m.dir, "installation.json")
	var old location
	if i, e := os.Lstat(file); e == nil && i.Mode().IsRegular() && i.Size() < 16384 {
		data, _ := os.ReadFile(file)
		if json.Unmarshal(data, &old) == nil && !sameExe(old.Path, m.exe) && old.valid() {
			m.target = old
			if newer("v"+Version, old.Version) {
				m.update.Installed = old.Path
				m.update.From = old.Version
			}
			return
		}
	} else if os.IsNotExist(e) {
		var cfg struct {
			Servers map[string]tomlServer `toml:"mcp_servers"`
		}
		if b, _, e := localConfig(m.codex); e == nil {
			_ = toml.Unmarshal(b, &cfg)
		}
		candidates := []string{cfg.Servers["pulse"].Command}
		if os.Getenv("PULSE_TEST_DIR") == "" {
			candidates = append(candidates, loginPath())
		}
		name := "Pulse"
		if runtime.GOOS == "windows" {
			name += ".exe"
		}
		if runtime.GOOS == "darwin" {
			root := targetOf(m.exe)
			if root != "" {
				candidates = append(candidates, executable(filepath.Join(filepath.Dir(root), "Pulse.app")))
			}
		} else {
			candidates = append(candidates, filepath.Join(filepath.Dir(m.exe), name))
		}
		for _, p := range candidates {
			if p == "" || sameExe(p, m.exe) {
				continue
			}
			old = location{p, "1.2.0", strings.ToLower(previous[runtime.GOOS+"/"+runtime.GOARCH])}
			if newer("v"+Version, old.Version) && old.valid() {
				m.target = old
				m.update.Installed = p
				m.update.From = old.Version
				return
			}
		}
	}
	if self.Hash == "" || targetOf(self.Path) == "" {
		return
	}
	f, e := os.CreateTemp(m.dir, ".location-")
	if e != nil {
		return
	}
	defer os.Remove(f.Name())
	e = json.NewEncoder(f).Encode(self)
	if f.Close() == nil && e == nil {
		_ = os.Rename(f.Name(), file)
	}
}

type change struct {
	target, backup, folder string
	oldHash, newHash       string
}

func (t *change) restore() bool {
	if digest(executable(t.backup)) != t.oldHash || digest(executable(t.target)) != t.newHash {
		return false
	}
	return swapBack(t) == nil && digest(executable(t.target)) == t.oldHash
}

func (m *Manager) progress(s string) { m.mu.Lock(); m.update.Phase = s; m.mu.Unlock() }

func (m *Manager) prepare(ctx context.Context, version string) (*change, error) {
	l := m.target
	if !newer("v"+version, l.Version) || !l.valid() {
		return nil, errors.New("Установка изменилась. Перезапусти Pulse и повтори проверку.")
	}
	target := targetOf(l.Path)
	folder, e := os.MkdirTemp(filepath.Dir(target), ".pulse-update-")
	if e != nil {
		return nil, noWrite
	}
	clean := true
	defer func() {
		if clean {
			os.RemoveAll(folder)
		}
	}()
	file, e := m.download(ctx, folder, version)
	if e != nil {
		return nil, e
	}
	m.progress("Проверяю сборку")
	staged, e := stage(ctx, file, folder, version)
	if e != nil {
		return nil, badPackage
	}
	t := &change{target: target, folder: folder, oldHash: l.Hash, newHash: digest(executable(staged))}
	if t.newHash == "" || !l.valid() || ctx.Err() != nil {
		return nil, badPackage
	}
	m.progress("Устанавливаю обновление")
	clean = false
	if err := swap(t, staged); err != nil {
		if l.valid() {
			os.RemoveAll(folder)
		}
		return nil, err
	}
	return t, nil
}

func (m *Manager) install() error { return m.beginInstall(false) }
func (m *Manager) beginInstall(auto bool) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.closing || m.quit == nil || m.update.Phase != "" || m.update.Checking {
		return errors.New("Дождись завершения текущей операции")
	}
	v := m.update.Latest
	if auto && (!m.prefs.AutoInstall || m.prefs.ManualOnly || m.prefs.Dismissed == v || m.update.Installed != "" || m.update.Problem != "") {
		return errors.New("Автоустановка отменена")
	}
	replaceCopy := !auto && m.update.Installed != "" && v == Version && newer("v"+v, m.target.Version)
	if !replaceCopy && (m.update.URL == "" || !newer("v"+v, Version) || m.target.Version != "" && !newer("v"+v, m.target.Version)) {
		return errors.New("Сначала проверь обновления")
	}
	m.update.Result = ""
	m.update.Phase = "Проверяю выпуск"
	m.update.Problem = ""
	m.update.Offered = true
	ctx, cancel := context.WithCancel(context.Background())
	m.cancel = cancel
	m.pending.Add(1)
	go func() {
		defer m.pending.Done()
		defer cancel()
		t, e := m.prepare(ctx, v)
		m.mu.Lock()
		m.cancel = nil
		if e != nil {
			m.update.Phase = ""
			if errors.Is(e, releaseChanged) {
				m.update.URL = ""
				m.update.Latest = ""
				m.update.Offered = false
			}
			m.update.Problem = e.Error()
			m.mu.Unlock()
			return
		}
		m.tx = t
		m.update.Phase = "Перезапускаю Pulse"
		m.mu.Unlock()
		time.Sleep(1400 * time.Millisecond)
		m.quit()
	}()
	return nil
}

// Called after the old server has released its profile lock and flushed logs.
// Only the just-installed process receives a pipe for the readiness signal.
func (m *Manager) Finish() {
	m.mu.Lock()
	m.closing = true
	if m.cancel != nil {
		m.cancel()
	}
	m.mu.Unlock()
	m.pending.Wait()
	t := m.tx
	if t == nil {
		return
	}
	flag := "--updated"
	if m.headless {
		flag = "--updated-headless"
	}
	if digest(executable(t.target)) == t.newHash && startAndWait(executable(t.target), flag) {
		// Keep the preceding executable/bundle for recovery. Never recursively
		// delete a previous app bundle, which might contain local additions.
		_ = os.Remove(filepath.Join(t.folder, "package"))
		return
	}
	if t.restore() {
		flag = "--rollback"
		if m.headless {
			flag = "--headless"
		}
		c := exec.Command(executable(t.target), flag)
		if c.Start() == nil {
			_ = c.Process.Release()
			return
		}
	}
	fmt.Fprintln(os.Stderr, "Pulse: не удалось запустить приложение. Проверьте резервную копию", t.folder)
}

func startAndWait(path, flag string) bool {
	r, w, e := os.Pipe()
	if e != nil {
		return false
	}
	defer r.Close()
	c := exec.Command(path, flag)
	c.Stdout = w
	e = c.Start()
	w.Close()
	if e != nil {
		return false
	}
	ready := make(chan bool, 1)
	go func() {
		b := make([]byte, len("pulse-ready"))
		_, err := io.ReadFull(r, b)
		ready <- err == nil && string(b) == "pulse-ready"
	}()
	select {
	case ok := <-ready:
		if ok {
			_ = c.Process.Release()
			return true
		}
	case <-time.After(45 * time.Second):
	}
	_ = c.Process.Kill()
	_ = c.Wait()
	return false
}
func Ready(flag string) {
	if flag == "--updated" || flag == "--updated-headless" {
		_, _ = os.Stdout.WriteString("pulse-ready")
		_ = os.Stdout.Close()
	}
}
func IsHeadless(flag string) bool { return flag == "--headless" || flag == "--updated-headless" }
func VersionCommand() bool {
	if len(os.Args) != 2 || os.Args[1] != "--pulse-version" {
		return false
	}
	fmt.Println(identity(Version))
	return true
}
