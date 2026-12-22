package main

import (
	"bytes"
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"embed"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"io/fs"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"pulse/internal/desktop"
	"pulse/internal/shield"
	"strings"
	"syscall"
	"time"

	"github.com/energye/systray"
	"golang.org/x/sys/windows"
)

//go:embed licenses/*.txt
//go:embed web/index.html web/pulse.ico web/aurora.svg
//go:embed web/style.css web/glass.css web/review.css web/monitoring.css web/defense.css
//go:embed web/ui.js web/storage.js web/review.js web/monitoring.js web/defense.js
var assets embed.FS

type endpoint struct {
	Port int
	Key  string
}

func (ep endpoint) host() string { return fmt.Sprintf("127.0.0.1:%d", ep.Port) }
func (ep endpoint) url() string  { return "http://" + ep.host() }
func (ep endpoint) call(api string, payload []byte) ([]byte, error) {
	method := "GET"
	if payload != nil {
		method = "POST"
	}
	r, err := http.NewRequest(method, ep.url()+"/api/"+api, bytes.NewReader(payload))
	if err != nil {
		return nil, err
	}
	r.Header.Set("X-Pulse", ep.Key)
	client := http.Client{Timeout: 2 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	res, err := client.Do(r)
	if err != nil {
		return nil, err
	}
	defer res.Body.Close()
	if res.StatusCode != 200 {
		return nil, fmt.Errorf("Pulse недоступен")
	}
	return io.ReadAll(io.LimitReader(res.Body, 4<<20))
}
func endpointAt(dir string) (endpoint, bool) {
	var ep endpoint
	b, err := os.ReadFile(filepath.Join(dir, "instance.json"))
	if err != nil || json.Unmarshal(b, &ep) != nil || len(ep.Key) != 64 || ep.Port <= 0 || ep.Port > 65535 {
		return endpoint{}, false
	}
	v, err := ep.call("ping", nil)
	return ep, err == nil && string(v) == "ok"
}
func (ep endpoint) open() {
	_, _ = ep.call("open", []byte("{}"))
}
func (ep endpoint) handler(m *Monitor) http.Handler {
	web, _ := fs.Sub(assets, "web")
	files := http.FileServer(http.FS(web))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Security-Policy", "default-src 'self'; style-src 'self' 'unsafe-inline'; frame-ancestors 'none'; base-uri 'none'; object-src 'none'; form-action 'none'")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Referrer-Policy", "no-referrer")
		if r.Host != ep.host() || (r.Header.Get("Origin") != "" && r.Header.Get("Origin") != ep.url()) || r.Header.Get("Sec-Fetch-Site") == "cross-site" {
			http.Error(w, "Forbidden", 403)
			return
		}
		if r.URL.Path == "/settings.js" && r.Method == "GET" {
			desktop.Script(w)
			return
		}
		if !strings.HasPrefix(r.URL.Path, "/api/") {
			files.ServeHTTP(w, r)
			return
		}
		if len(ep.Key) != 64 || subtle.ConstantTimeCompare([]byte(ep.Key), []byte(r.Header.Get("X-Pulse"))) != 1 {
			http.Error(w, "Unauthorized", 401)
			return
		}
		if r.Method == "GET" && r.URL.Path == "/api/ping" {
			io.WriteString(w, "ok")
			return
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		var data any
		switch r.Method + " " + r.URL.Path {
		case "GET /api/shield", "POST /api/shield":
			shield.App.Handle(w, r)
			return
		case "GET /api/control", "POST /api/control":
			desktop.App.Handle(w, r)
			return
		case "POST /api/open":
			showWindow(ep.url()+"/#"+ep.Key, m.dir)
			data = true
		case "POST /api/browse", "POST /api/preview", "POST /api/recycle", "POST /api/reveal", "POST /api/bin":
			m.fileAction(w, r)
			return
		case "GET /api/licenses":
			var notices strings.Builder
			files, _ := assets.ReadDir("licenses")
			for _, f := range files {
				b, _ := assets.ReadFile("licenses/" + f.Name())
				notices.WriteString(f.Name() + "\n\n" + string(b) + "\n\n")
			}
			data = notices.String()
		case "GET /api/live":
			m.mu.RLock()
			s := m.live
			s.History = append([]Point(nil), s.History...)
			s.Events = append([]Event(nil), s.Events[max(0, len(s.Events)-120):]...)
			m.mu.RUnlock()
			s.Guard = m.guard.status()
			s.Defense = m.defense.summary()
			s.Monitoring = m.monitoring()
			data = s
		case "POST /api/startupSettings":
			if err := windows.ShellExecute(0, nil, windows.StringToUTF16Ptr("ms-settings:startupapps"), nil, nil, windows.SW_SHOWNORMAL); err != nil {
				http.Error(w, "Открой автозагрузку приложений в параметрах Windows.", 400)
				return
			}
			data = true
		case "POST /api/security":
			// The destination is fixed. Scan type and consent remain in Windows Security.
			if err := windows.ShellExecute(0, nil, windows.StringToUTF16Ptr("windowsdefender://threat/"), nil, nil, windows.SW_SHOWNORMAL); err != nil {
				http.Error(w, "Не удалось открыть «Безопасность Windows». Откройте раздел защиты от вирусов в Windows.", 400)
				return
			}
			data = true
		case "GET /api/coverage":
			data = m.coverage.snapshot()
		case "POST /api/coverage/details", "POST /api/coverage":
			dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
			dec.DisallowUnknownFields()
			if r.URL.Path == "/api/coverage/details" {
				var q coverageQuery
				if dec.Decode(&q) != nil || dec.Decode(&struct{}{}) != io.EOF || q.Offset < 0 || q.Offset > maxRows || len(q.Query) > 1024 {
					http.Error(w, "Проверьте фильтр", 400)
					return
				}
				data = m.coverage.details(q)
			} else {
				var in struct{ Action string }
				if dec.Decode(&in) != nil || dec.Decode(&struct{}{}) != io.EOF {
					http.Error(w, "Неизвестный режим", 400)
					return
				}
				if err := m.coverage.configure(in.Action); err != nil {
					http.Error(w, err.Error(), 400)
					return
				}
				data = m.coverage.snapshot()
			}
		case "GET /api/defense":
			data = m.defense.snapshot()
		case "POST /api/defense/read":
			var body struct{ Through uint64 }
			if json.NewDecoder(http.MaxBytesReader(w, r.Body, 128)).Decode(&body) != nil || !m.defense.ack(body.Through) {
				http.Error(w, "Обновите журнал и повторите", 400)
				return
			}
			data = m.defense.snapshot()
		case "POST /api/monitoring":
			m.settingsAPI(w, r)
			return
		case "GET /api/volumes":
			data = m.volumes.Snapshot()
		case "POST /api/compare", "GET /api/review", "POST /api/review", "POST /api/mark", "POST /api/mcp-mark":
			m.reviewAPI(w, r)
			return
		case "POST /api/guard", "POST /api/volumes":
			var in struct {
				Enabled *bool
				Path    string
			}
			decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 512))
			decoder.DisallowUnknownFields()
			if decoder.Decode(&in) != nil || decoder.Decode(&struct{}{}) != io.EOF {
				http.Error(w, "Некорректный запрос", 400)
				return
			}
			var err error
			if r.URL.Path == "/api/guard" {
				if in.Enabled == nil || in.Path != "" {
					http.Error(w, "Выберите режим наблюдения", 400)
					return
				}
				err = m.guard.setEnabled(*in.Enabled)
			} else {
				if in.Enabled != nil || len(in.Path) < 2 || len(in.Path) > 3 {
					http.Error(w, "Укажите диск", 400)
					return
				}
				err = m.volumes.Start(in.Path)
			}
			if err != nil {
				http.Error(w, err.Error(), 400)
				return
			}
			data = true
		case "GET /api/catalog":
			m.mu.RLock()
			data = m.index
			m.mu.RUnlock()
		case "GET /api/events":
			m.mu.RLock()
			data = append([]Event(nil), m.live.Events...)
			m.mu.RUnlock()
		case "POST /api/scan":
			m.mu.RLock()
			busy := m.live.Status.Scanning
			m.mu.RUnlock()
			if !busy {
				m.signal()
			}
			data = true
		case "POST /api/folder", "POST /api/tag", "POST /api/inspect":
			var in struct {
				Root, Label, ID, Name, Query string
				Remove                       bool
			}
			if json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192)).Decode(&in) != nil {
				http.Error(w, "Некорректный запрос", 400)
				return
			}
			var err error
			switch r.URL.Path {
			case "/api/folder":
				err = m.changeFolder(in.Root, in.Remove)
			case "/api/tag":
				err = m.tag(Tag{ID: in.ID, Root: in.Root, Label: strings.TrimSpace(in.Label)})
			case "/api/inspect":
				data, err = m.inspect(in.Name, in.Query)
			}
			if err != nil {
				http.Error(w, err.Error(), 400)
				return
			}
			if data == nil {
				data = true
			}
		default:
			http.NotFound(w, r)
			return
		}
		json.NewEncoder(w).Encode(data)
	})
}
func ensureBackground(dir string) (endpoint, bool) {
	if ep, ok := endpointAt(dir); ok {
		return ep, true
	}
	exe, err := os.Executable()
	if err != nil {
		return endpoint{}, false
	}
	cmd := exec.Command(exe, "--background")
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NEW_PROCESS_GROUP}
	if cmd.Start() != nil {
		return endpoint{}, false
	}
	cmd.Process.Release()
	for range 40 {
		time.Sleep(125 * time.Millisecond)
		if ep, ok := endpointAt(dir); ok {
			return ep, true
		}
	}
	return endpoint{}, false
}

// A child launched by the packaged Codex app writes AppData through Windows
// redirection. Choose the same physical directory on an Explorer launch.
func storageDirectory(cache string) string {
	packages := filepath.Join(cache, "Packages")
	if diskLocalDir(packages) {
		entries, _ := os.ReadDir(packages)
		for _, entry := range entries {
			if !strings.HasPrefix(lower(entry.Name()), "openai.codex_") {
				continue
			}
			local := filepath.Join(packages, entry.Name(), "LocalCache", "Local")
			if diskLocalDir(local) {
				return filepath.Join(local, "PulseCodex")
			}
		}
	}
	return filepath.Join(cache, "PulseCodex")
}

// Expand aliases in trusted OS roots only. User-selected file operations
// must still pass their own canonical path and reparse-point checks.
func longSystemRoot(path string) string {
	if !strings.Contains(path, "~") || len(filepath.VolumeName(path)) != 2 || !filepath.IsAbs(path) {
		return path
	}
	p, e := windows.UTF16PtrFromString(path)
	if e != nil {
		return path
	}
	b := make([]uint16, 32768)
	if n, e := windows.GetLongPathName(p, &b[0], uint32(len(b))); e == nil && n > 0 && n < uint32(len(b)) {
		return windows.UTF16ToString(b[:n])
	}
	return path
}
func main() {
	if desktop.VersionCommand() {
		return
	}
	defer desktop.App.Finish()
	dir, err := os.UserCacheDir()
	if err != nil {
		return
	}
	dir = storageDirectory(longSystemRoot(dir))
	if os.Getenv("PULSE_TEST_DIR") != "" {
		dir = os.Getenv("PULSE_TEST_DIR")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return
	}
	home = longSystemRoot(home)
	flag := ""
	if len(os.Args) > 1 {
		flag = os.Args[1]
	}
	if flag == "--mcp" {
		serveStdio(dir)
		return
	}
	if err = launch(dir, home, flag); err != nil {
		windows.MessageBox(0, windows.StringToUTF16Ptr(err.Error()), windows.StringToUTF16Ptr("Pulse"), windows.MB_OK|windows.MB_ICONERROR)
	}
}
func launch(dir, home, flag string) error {
	if err := os.MkdirAll(dir, 0700); err != nil {
		return err
	}
	hash := sha256.Sum256([]byte(lower(dir)))
	mutex, err := windows.CreateMutex(nil, false, windows.StringToUTF16Ptr(fmt.Sprintf("Local\\PulseCodex-%x", hash[:10])))
	if mutex != 0 {
		defer windows.CloseHandle(mutex)
	}
	if err == windows.ERROR_ALREADY_EXISTS {
		if flag == "--background" {
			return nil
		}
		for range 25 {
			if ep, ok := endpointAt(dir); ok {
				if b, e := ep.call("control?brief=1", nil); e == nil && desktop.ShouldOffer(b) {
					if _, e = ep.call("control", []byte(`{"Action":"offer"}`)); e != nil {
						windows.MessageBox(0, windows.StringToUTF16Ptr("Работает предыдущая версия Pulse без автоустановки. Заверши мониторинг через трей, затем снова запусти скачанную версию."), windows.StringToUTF16Ptr("Обновление Pulse"), windows.MB_OK|windows.MB_ICONINFORMATION)
						return nil
					}
				}
				ep.open()
				return nil
			}
			time.Sleep(100 * time.Millisecond)
		}
		return fmt.Errorf("Не удалось связаться с запущенным Pulse")
	}
	if err != nil {
		return err
	}
	ln, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		return err
	}
	defer ln.Close()
	var key [32]byte
	if _, err = rand.Read(key[:]); err != nil {
		return err
	}
	ep := endpoint{ln.Addr().(*net.TCPAddr).Port, hex.EncodeToString(key[:])}
	personal, err = readProfile(dir, home)
	if err != nil {
		profileWarning = invalidProfile.Error()
	}
	sharedRoot = personal.SharedFolder
	m := newMonitor(dir, home)
	desktop.App.Idle = func() bool {
		if inputIdle() < 300 || m.volumes.Snapshot().Scanning {
			return false
		}
		m.mu.RLock()
		scanning := m.live.Status.Scanning
		m.mu.RUnlock()
		m.review.mu.RLock()
		defer m.review.mu.RUnlock()
		return !scanning && !m.review.running
	}
	desktop.App.Start(dir, flag, systray.Quit)
	m.defense.start(dir)
	shield.App.Start(dir, home, personal.BrowserRoots, func() bool { return false }, func(i shield.Item) {
		d := &m.defense
		d.mu.Lock()
		defer d.mu.Unlock()
		level := 0
		title := "Проверь права расширения"
		if i.Level == 2 {
			level = 2
			title = "Опасное совпадение в расширении"
		}
		d.add(time.Now().Unix(), level, "extension", title, i.Browser+" · "+i.Profile+" · "+i.ID+" · "+i.Version+". "+i.Reason, nil)
	})
	m.coverage.init(dir, &m.defense)
	m.volumes.coverage = &m.coverage
	go m.coverage.launchLoop()
	go m.coverage.contentLoop()
	go m.coverage.scanLoop()
	defer m.defense.flush()
	m.health.startup()
	server := http.Server{Handler: ep.handler(m), ReadHeaderTimeout: 4 * time.Second, ReadTimeout: 8 * time.Second, WriteTimeout: 3 * time.Minute, IdleTimeout: 30 * time.Second, MaxHeaderBytes: 8192}
	go server.Serve(ln)
	defer server.Close()
	file := filepath.Join(dir, "instance.json")
	if err = atomicFile(file, ep); err != nil {
		return err
	}
	defer os.Remove(file)
	go m.indexLoop()
	go m.volumeLoop()
	go m.watchLoop()
	go m.autoLoop()
	if sharedRoot != "" && os.Getenv("PULSE_TEST_DIR") == "" {
		go m.shareLoop()
	}
	go m.loop()
	systray.Run(func() {
		icon, _ := assets.ReadFile("web/pulse.ico")
		systray.SetIcon(icon)
		systray.SetTooltip("Pulse · компьютер, Codex и защита")
		systray.SetOnClick(func(systray.IMenu) { ep.open() })
		systray.SetOnRClick(func(menu systray.IMenu) {
			if menu != nil {
				menu.ShowMenu()
			}
		})
		systray.CreateMenu()
		systray.AddMenuItem("Открыть Pulse", "").Click(ep.open)
		systray.AddMenuItem("Показать или скрыть виджет", "").Click(func() { m.health.visible(!m.health.current().Settings.Visible) })
		systray.AddMenuItem("Обновить учёт папок Pulse", "").Click(m.signal)
		systray.AddSeparator()
		systray.AddMenuItem("Завершить мониторинг", "").Click(systray.Quit)
		go m.capacityLoop()
		desktop.Ready(flag)
		if os.Getenv("PULSE_TEST_DIR") == "" || os.Getenv("PULSE_TEST_WIDGET") == "1" {
			go runWidget(m.dir, func() WidgetData { return m.health.current().Data }, ep.open, func() { m.health.visible(false) }, &m.defense)
		}
		if flag != "--background" && !desktop.IsHeadless(flag) {
			ep.open()
		}
	}, func() {})
	return nil
}
