package desktop

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"pulse/internal/shield"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
)

var Version = "1.7.0"

const repo = "https://github.com/thegglion/pulse-guard/releases/"
const latest = "https://api.github.com/repos/thegglion/pulse-guard/releases/latest"
const interval = 30 * time.Minute

//go:embed settings.js
var script []byte

func Script(w http.ResponseWriter) {
	w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
	w.Write(script)
	w.Write(shield.Risk)
	w.Write(shield.Solutions)
	w.Write(shield.Script)
}

type Prefs struct {
	Muted, GuardMuted, ManualOnly, Still, AutoInstall bool
	Dismissed                                         string
}
type Update struct {
	Latest, URL, Problem, Phase, Installed, From, Result string
	Offered                                              bool
	Checked                                              int64
	Checking                                             bool
}
type View struct {
	Version    string
	Prefs      Prefs
	Update     Update
	Connection *Connection
	Notice     string
}
type Manager struct {
	mu, link          sync.Mutex
	target            location
	tx                *change
	headless, closing bool
	quit              func()
	pending           sync.WaitGroup
	cancel            context.CancelFunc
	prefs             Prefs
	update            Update
	dir, codex, exe   string
	Idle              func() bool
	get               func() (string, string, error)
}

var App Manager

func ShouldOffer(b []byte) bool {
	var v struct{ Version string }
	return json.Unmarshal(b, &v) == nil && newer("v"+Version, v.Version)
}

func (m *Manager) Start(dir, flag string, quit func()) {
	m.quit = quit
	m.headless = IsHeadless(flag)
	if flag == "--rollback" {
		m.update.Result = "Обновление не запустилось. Восстановлена предыдущая версия Pulse."
	}
	if flag == "--updated" || flag == "--updated-headless" {
		m.update.Result = "Pulse обновлён до " + Version + ". Настройки сохранены."
	}
	exe, _ := os.Executable()
	c := codexDir()
	test := os.Getenv("PULSE_TEST_DIR") != ""
	if test {
		c = filepath.Join(dir, ".codex")
	}
	m.dir = dir
	m.exe = exe
	m.codex = c
	if b, e := os.ReadFile(filepath.Join(dir, "preferences.json")); e == nil {
		if json.Unmarshal(b, &m.prefs) != nil {
			m.prefs = Prefs{Muted: true, ManualOnly: true}
		}
	}
	m.get = fetch
	m.locate()
	if !test {
		go func() {
			time.Sleep(15 * time.Second)
			for {
				m.mu.Lock()
				run := !m.prefs.ManualOnly && time.Now().Unix()-m.update.Checked >= int64(interval.Seconds())
				m.mu.Unlock()
				if run {
					m.check()
				}
				m.tryAutomatic()
				time.Sleep(time.Minute)
			}
		}()
	}
}
func (m *Manager) Allowed(guard bool) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	return !m.prefs.Muted && (!guard || !m.prefs.GuardMuted)
}
func (m *Manager) set(action string, on bool) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	p := m.prefs
	switch action {
	case "motion":
		p.Still = !on
	case "sound":
		p.Muted = !on
	case "guard":
		p.GuardMuted = !on
	case "automatic":
		p.ManualOnly = !on
		if !on {
			p.AutoInstall = false
		}
	case "autoInstall":
		p.AutoInstall = on
		if on {
			p.ManualOnly = false
		}
	case "dismiss":
		p.Dismissed = m.update.Latest
		m.update.Offered = false

	default:
		return errors.New("Неизвестный параметр")
	}
	failure := errors.New("Не удалось сохранить настройки Pulse")
	f, e := os.CreateTemp(m.dir, ".preferences-")
	if e != nil {
		return failure
	}
	defer os.Remove(f.Name())
	e = json.NewEncoder(f).Encode(p)
	ec := f.Close()
	if e != nil || ec != nil || os.Rename(f.Name(), filepath.Join(m.dir, "preferences.json")) != nil {
		return failure
	}
	m.prefs = p
	return nil
}

func (m *Manager) view(full bool) View {
	m.mu.Lock()
	v := View{Version: Version, Prefs: m.prefs, Update: m.update}
	m.mu.Unlock()
	if full {
		c := m.connection()
		v.Connection = &c
	}
	return v
}

var versionPattern = regexp.MustCompile(`^v(0|[1-9][0-9]{0,7})\.(0|[1-9][0-9]{0,7})\.(0|[1-9][0-9]{0,7})$`)

func newer(tag, current string) bool {
	a, b := versionPattern.FindStringSubmatch(tag), versionPattern.FindStringSubmatch("v"+current)
	if a == nil || b == nil {
		return false
	}
	for i := 1; i < 4; i++ {
		x, _ := strconv.Atoi(a[i])
		y, _ := strconv.Atoi(b[i])
		if x != y {
			return x > y
		}
	}
	return false
}
func assetName(platform, arch string) string {
	if platform == "windows" && arch == "amd64" {
		return "Pulse.exe"
	}
	if arch == "amd64" {
		arch = "x64"
	} else if arch != "arm64" {
		return ""
	}
	switch platform {
	case "darwin":
		return "Pulse-macOS-" + arch + ".zip"
	case "linux":
		return "Pulse-Linux-" + arch + ".tar.gz"
	}
	return ""
}

type Release struct {
	Tag               string `json:"tag_name"`
	Draft, Prerelease bool
	Assets            []releaseAsset
}
type releaseAsset struct {
	Name   string
	URL    string `json:"browser_download_url"`
	Size   int64
	Digest string
}

func selectRelease(r Release, platform, arch string) (string, string, error) {
	invalid := errors.New("Не удалось подтвердить опубликованную сборку")
	name := assetName(platform, arch)
	if r.Draft || r.Prerelease || name == "" || !versionPattern.MatchString(r.Tag) {
		return "", "", invalid
	}
	url := repo + "download/" + r.Tag + "/" + name
	for _, a := range r.Assets {
		if a.Name == name && a.Size > 0 && a.URL == url {
			return r.Tag, url, nil
		}
	}
	return "", "", invalid
}
func readRelease() (Release, error) {
	fail := errors.New("GitHub недоступен. Проверь интернет и повтори позже.")
	client := http.Client{Timeout: 12 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	req, _ := http.NewRequest("GET", latest, nil)
	req.Header.Set("Cache-Control", "no-cache")
	req.Header.Set("Accept", "application/vnd.github+json")
	req.Header.Set("User-Agent", "Pulse-Release-Check")
	res, e := client.Do(req)
	if e != nil {
		return Release{}, fail
	}
	defer res.Body.Close()
	if res.StatusCode == 403 || res.StatusCode == 429 {
		return publishedRelease()
	}
	if res.StatusCode != 200 {
		return Release{}, fail
	}
	var r Release
	if json.NewDecoder(io.LimitReader(res.Body, 1<<20)).Decode(&r) != nil {
		return Release{}, fail
	}
	return r, nil
}
func fetch() (string, string, error) {
	r, e := readRelease()
	if e != nil {
		return "", "", e
	}
	return selectRelease(r, runtime.GOOS, runtime.GOARCH)
}
func (m *Manager) check() {
	m.mu.Lock()
	if m.update.Checking || m.update.Phase != "" {
		m.mu.Unlock()
		return
	}
	m.update.Checking = true
	m.update.URL = ""
	m.update.Latest = ""
	m.update.Problem = ""
	m.mu.Unlock()
	t, u, e := m.get()
	m.mu.Lock()
	defer m.mu.Unlock()
	m.update.Checking = false
	m.update.Checked = time.Now().Unix()
	if e != nil {
		m.update.Problem = e.Error()
		return
	}
	m.update.Latest = strings.TrimPrefix(t, "v")
	m.update.URL = ""
	if newer(t, Version) && (m.target.Version == "" || newer(t, m.target.Version)) {
		m.update.URL = u
		m.update.Result = ""
	} else {
		m.update.Offered = false
	}
}

// Never auto-install from a temporary second copy or while a scan is in progress.
func (m *Manager) tryAutomatic() {
	m.mu.Lock()
	u, p := m.update, m.prefs
	eligible := p.AutoInstall && !p.ManualOnly && u.Installed == "" && u.URL != "" && u.Latest != p.Dismissed && u.Problem == "" && u.Phase == "" && !u.Checking && !m.closing
	m.mu.Unlock()
	if eligible && m.Idle != nil && m.Idle() {
		_ = m.beginInstall(true)
	}
}

// Handle is called only after the parent server checks the loopback host,
// browser origin and per-instance token. It is not exposed as an MCP tool.
func (m *Manager) Handle(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	full := r.URL.Query().Get("brief") != "1"
	notice := ""
	if r.Method == "POST" {
		var q struct {
			Action string
			On     *bool
		}
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024))
		dec.DisallowUnknownFields()
		if dec.Decode(&q) != nil || dec.Decode(&struct{}{}) != io.EOF {
			http.Error(w, "Некорректная команда", 400)
			return
		}
		var e error
		switch q.Action {
		case "install":
			e = m.install()
		case "seen":
			m.mu.Lock()
			m.update.Result = ""
			m.mu.Unlock()
		case "offer":
			m.mu.Lock()
			m.update.Offered = true
			m.mu.Unlock()
			go m.check()
		case "check":
			m.check()
		case "connect", "disconnect":
			on := q.Action == "connect"
			e = m.connect(on)
			if on {
				notice = "Подключено. Перезапусти Codex, чтобы он увидел Pulse."
			} else {
				notice = "Подключение снято. Перезапусти Codex."
			}
		case "test":
			if !m.connection().Connected {
				e = errors.New("Проверь настройки подключения Codex")
			} else {
				e = testMCP(m.exe)
				notice = "Запись найдена. Сервер MCP ответил, доступны 6 инструментов."
			}
		case "dismiss":
			e = m.set(q.Action, false)
		default:
			if q.On == nil {
				e = errors.New("Выбери значение")
			} else {
				e = m.set(q.Action, *q.On)
				if e == nil && (q.Action == "automatic" || q.Action == "autoInstall") && *q.On {
					go m.check()
				}
			}
		}
		if e != nil {
			http.Error(w, e.Error(), 400)
			return
		}
	} else if r.Method != "GET" {
		http.Error(w, "Method", 405)
		return
	}
	v := m.view(full)
	v.Notice = notice
	if e := json.NewEncoder(w).Encode(v); e != nil {
		return
	}
}
