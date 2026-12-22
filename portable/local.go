//go:build darwin || linux

package main

import (
	"bytes"
	"crypto/rand"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"pulse/internal/desktop"
	"pulse/internal/shield"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode"
)

type obj = map[string]any

var baseDir, homeDir string
var denied = errors.New("Путь недоступен или действие не разрешено")
var unavailable = errors.New("Не удалось сохранить данные Pulse")

type Options struct {
	IdleAV, Paused, AutoMark, Notify bool
	DiskFree, RAMFree                int
	Roots                            []string
	LastFull                         int64
}
type Mark struct {
	Path, Level, Reason, Restore, Source string
	At                                   int64
}

var store struct {
	sync.Mutex
	opts    Options
	labels  map[string]Mark
	invalid bool
}

func readLocal(name string, v any) error {
	p := filepath.Join(baseDir, name)
	s, e := os.Lstat(p)
	if e != nil {
		return e
	}
	if !s.Mode().IsRegular() || s.Size() > 16<<20 {
		return denied
	}
	b, e := os.ReadFile(p)
	if e != nil {
		return e
	}
	return json.Unmarshal(b, v)
}
func saveLocal(name string, v any) error {
	if baseDir == "" {
		return unavailable
	}
	b, e := json.Marshal(v)
	if e != nil || len(b) > 16<<20 {
		return unavailable
	}
	f, e := os.CreateTemp(baseDir, ".pulse-")
	if e != nil {
		return unavailable
	}
	defer os.Remove(f.Name())
	_, e = f.Write(b)
	ec := f.Close()
	if e != nil || ec != nil || os.Rename(f.Name(), filepath.Join(baseDir, name)) != nil {
		return unavailable
	}
	return nil
}
func initLocal(home string) error {
	homeDir = home
	dir, e := os.UserConfigDir()
	if e != nil || !filepath.IsAbs(dir) {
		return unavailable
	}
	baseDir = filepath.Join(dir, "pulse-guard")
	if os.MkdirAll(baseDir, 0700) != nil {
		return unavailable
	}
	i, e := os.Lstat(baseDir)
	if e != nil || !i.IsDir() || i.Sys().(*syscall.Stat_t).Uid != uint32(os.Getuid()) || i.Mode().Perm()&0077 != 0 {
		return errors.New("Pulse требует личную папку настроек с правами 0700")
	}
	style.path = filepath.Join(baseDir, "widget.json")
	_ = readLocal("widget.json", &style.data)
	store.opts = Options{DiskFree: 5, RAMFree: 8}
	store.labels = map[string]Mark{}
	for name, v := range map[string]any{"options.json": &store.opts, "labels.json": &store.labels} {
		if e := readLocal(name, v); e != nil && !os.IsNotExist(e) {
			store.invalid = true
		}
	}
	if store.labels == nil {
		store.invalid = true
		store.labels = map[string]Mark{}
	}
	return nil
}
func options() Options { store.Lock(); defer store.Unlock(); return store.opts }
func setOptions(o Options) error {
	store.Lock()
	defer store.Unlock()
	if store.invalid || len(o.Roots) > 64 || o.DiskFree < 0 || o.DiskFree > 95 || o.RAMFree < 0 || o.RAMFree > 95 {
		return denied
	}
	for _, p := range o.Roots {
		if !rootOK(p) && !contains(store.opts.Roots, p) {
			return denied
		}
	}
	o.LastFull = store.opts.LastFull
	if e := saveLocal("options.json", o); e != nil {
		return e
	}
	store.opts = o
	return nil
}
func contains(a []string, s string) bool {
	for _, v := range a {
		if s == v {
			return true
		}
	}
	return false
}
func under(p, dir string) bool {
	return dir != "" && (p == dir || strings.HasPrefix(p, strings.TrimSuffix(dir, "/")+"/"))
}
func note(s string, max int) bool {
	return len([]rune(s)) <= max && strings.IndexFunc(s, func(r rune) bool { return unicode.IsControl(r) || unicode.Is(unicode.Cf, r) }) < 0
}
func canonical(p string) bool {
	if !filepath.IsAbs(p) || filepath.Clean(p) != p || !note(p, 4096) {
		return false
	}
	real, e := filepath.EvalSymlinks(p)
	return e == nil && real == p
}
func private(p string) bool {
	if under(p, baseDir) || under(p, filepath.Join(homeDir, ".codex")) || under(p, os.Getenv("CODEX_HOME")) {
		return true
	}
	for _, s := range strings.Split(strings.ToLower(p), "/") {
		switch s {
		case ".git", ".ssh", ".gnupg", ".aws", "auth.json", "credentials.json", "config.toml", "keychains", "cookies", "login data", ".trash", ".local-share-trash":
			return true
		}
		if strings.HasPrefix(s, ".env") {
			return true
		}
	}
	return false
}
func rootOK(p string) bool {
	if p == "/" || p == homeDir || under(homeDir, p) || private(p) || !localPath(p) || !canonical(p) {
		return false
	}
	s, e := os.Stat(p)
	return e == nil && s.IsDir()
}
func projects() []string {
	o := options()
	all := append([]string{}, o.Roots...)
	state.Lock()
	ps := state.r.Projects
	state.Unlock()
	seen := map[string]bool{}
	for _, p := range all {
		seen[p] = true
	}
	for _, p := range ps {
		if !seen[p] && filepath.IsAbs(p) && filepath.Clean(p) == p && p != "/" && p != homeDir && !private(p) {
			all = append(all, p)
			seen[p] = true
		}
	}
	return all
}
func tracked(p string) bool {
	if private(p) || !localPath(p) || !canonical(p) {
		return false
	}
	for _, root := range projects() {
		if under(p, root) && rootOK(root) {
			return true
		}
	}
	return false
}
func setMark(m Mark, source string) error {
	if !tracked(m.Path) {
		return denied
	}
	s, e := os.Lstat(m.Path)
	if e != nil || !(s.IsDir() || s.Mode().IsRegular()) {
		return denied
	}
	m.Reason = strings.TrimSpace(m.Reason)
	strength := map[string]int{"keep": 4, "review": 3, "rebuildable": 2, "temporary": 1}
	if m.Level != "remove" && (strength[m.Level] == 0 || m.Reason == "" || !note(m.Reason, 200) || !note(m.Restore, 250) || m.Level == "rebuildable" && strings.TrimSpace(m.Restore) == "") {
		return denied
	}
	store.Lock()
	defer store.Unlock()
	if store.invalid {
		return unavailable
	}
	old, exists := store.labels[m.Path]
	if source != "Pulse" && (m.Level == "remove" || exists && (source == "Auto" || old.Source == "Pulse" || old.Source != "Auto" && strength[old.Level] > strength[m.Level])) {
		return denied
	}
	if !exists && len(store.labels) >= 8000 {
		return unavailable
	}
	m.Source = source
	m.At = time.Now().Unix()
	if m.Level == "remove" {
		delete(store.labels, m.Path)
	} else {
		store.labels[m.Path] = m
	}
	if saveLocal("labels.json", store.labels) != nil {
		if exists {
			store.labels[m.Path] = old
		} else {
			delete(store.labels, m.Path)
		}
		return unavailable
	}
	return nil
}
func protected(p string) bool {
	for root, m := range store.labels {
		if (m.Level == "keep" || m.Level == "review") && under(p, root) {
			return true
		}
	}
	return store.invalid
}

type endpoint struct {
	Port int
	Key  string
}

func (ep endpoint) url() string { return "http://127.0.0.1:" + strconv.Itoa(ep.Port) }

var client = &http.Client{Timeout: 8 * time.Second, Transport: &http.Transport{Proxy: nil}, CheckRedirect: func(*http.Request, []*http.Request) error { return denied }}

func (ep endpoint) call(api string, payload []byte) ([]byte, error) {
	method := "GET"
	if payload != nil {
		method = "POST"
	}
	r, e := http.NewRequest(method, ep.url()+"/"+api, bytes.NewReader(payload))
	if e != nil {
		return nil, e
	}
	r.Header.Set("X-Pulse", ep.Key)
	res, e := client.Do(r)
	if e != nil {
		return nil, e
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return nil, denied
	}
	return io.ReadAll(io.LimitReader(res.Body, 4<<20))
}
func existing() (endpoint, bool) {
	var ep endpoint
	if readLocal("instance.json", &ep) == nil && ep.Port > 0 && len(ep.Key) >= 24 {
		if b, e := ep.call("ping", nil); e == nil && string(b) == "pulse" {
			return ep, true
		}
	}
	return endpoint{}, false
}
func ensureBackground(_ string) (endpoint, bool) {
	if ep, ok := existing(); ok {
		return ep, true
	}
	exe, e := os.Executable()
	if e != nil {
		return endpoint{}, false
	}
	c := exec.Command(exe, "--background")
	c.Dir = homeDir
	c.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	if c.Start() != nil {
		return endpoint{}, false
	}
	c.Process.Release()
	for range 40 {
		time.Sleep(100 * time.Millisecond)
		if ep, ok := existing(); ok {
			return ep, true
		}
	}
	return endpoint{}, false
}
func openPanel(ep endpoint, headless bool) {
	url := ep.url() + "/#" + ep.Key
	path := "/usr/bin/xdg-open"
	if runtime.GOOS == "darwin" {
		path = "/usr/bin/open"
	}
	if headless || exec.Command(path, url).Run() != nil {
		fmt.Println(url)
	}
}
func run(flag string) error {
	home, e := os.UserHomeDir()
	if e != nil {
		return e
	}
	if e = initLocal(home); e != nil {
		return e
	}
	if flag == "--mcp" {
		serveStdio(baseDir)
		return nil
	}
	if flag == "--stop" {
		ep, ok := existing()
		if !ok {
			return denied
		}
		_, e = ep.call("stop", []byte("{}"))
		return e
	}
	lock, e := os.OpenFile(filepath.Join(baseDir, "instance.lock"), os.O_CREATE|os.O_RDWR|syscall.O_NOFOLLOW, 0600)
	if e != nil {
		return e
	}
	defer lock.Close()
	if syscall.Flock(int(lock.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) != nil {
		if flag == "--background" {
			return nil
		}
		for range 25 {
			if ep, ok := existing(); ok {
				if b, e := ep.call("control?brief=1", nil); e == nil && desktop.ShouldOffer(b) {
					if _, e = ep.call("control", []byte(`{"Action":"offer"}`)); e != nil {
						fmt.Fprintln(os.Stderr, "Заверши текущую версию Pulse и запусти загруженную копию ещё раз.")
					}
				}
				openPanel(ep, desktop.IsHeadless(flag))
				return nil
			}
			time.Sleep(100 * time.Millisecond)
		}
		return errors.New("Не удалось подключиться к Pulse")
	}
	ln, e := net.Listen("tcp4", "127.0.0.1:0")
	if e != nil {
		return e
	}
	defer ln.Close()
	ep := endpoint{ln.Addr().(*net.TCPAddr).Port, rand.Text()}
	if e = saveLocal("instance.json", ep); e != nil {
		return e
	}
	defer os.Remove(filepath.Join(baseDir, "instance.json"))
	srv := &http.Server{ReadHeaderTimeout: 4 * time.Second, ReadTimeout: 8 * time.Second, IdleTimeout: 30 * time.Second, WriteTimeout: 60 * time.Second, MaxHeaderBytes: 32768}
	quit := func() { stopAV(); cancelScan(); srv.Close() }
	srv.Handler = handler(ln.Addr().String(), ep.Key, quit)
	desktop.App.Start(baseDir, flag, quit)
	loadJournal()
	shield.App.Start(baseDir, home, nil, func() bool { return options().Paused }, func(i shield.Item) {
		level := 0
		if i.Level == 2 {
			level = 2
		}
		record("extension", i.Browser+" · "+i.Profile+" · "+i.ID+" · "+i.Version+" · "+i.Reason, level)
	})
	go sample(home)
	go guardLoop()
	if flag == "--updated" || flag == "--updated-headless" {
		go func() {
			if _, ok := existing(); ok {
				desktop.Ready(flag)
			}
		}()
	}
	if flag != "--background" && flag != "--updated-headless" {
		go openPanel(ep, desktop.IsHeadless(flag))
	}
	if e = srv.Serve(ln); e != nil && e != http.ErrServerClosed {
		return e
	}
	return nil
}
