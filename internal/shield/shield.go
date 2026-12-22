package shield

import (
	_ "embed"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

//go:embed solutions.js
var Solutions []byte

//go:embed shield.js
var Script []byte
var App Service

type Service struct {
	mu        sync.Mutex
	dir       string
	roots     []root
	browsers  []string
	cache     map[string]cachedXPI
	report    Report
	announced map[string]bool
	paused    func() bool
	notify    func(Item)
}

func (s *Service) Start(dir, home string, extra []string, paused func() bool, notify func(Item)) {
	if test := os.Getenv("PULSE_TEST_DIR"); test != "" {
		home = test
		extra = nil
	}
	s.dir = dir
	s.roots = locations(home, extra)
	s.browsers = supportedBrowsers()
	s.paused = paused
	s.notify = notify
	go func() {
		s.begin(false)
		for range time.Tick(5 * time.Minute) {
			s.begin(false)
		}
	}()
}
func (s *Service) begin(full bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.paused == nil || s.paused() || s.report.Running {
		return
	}
	s.report.Running = true
	go func() {
		cache := s.cache
		if full {
			cache = nil
		}
		r, next := scan(s.roots, cache)
		checkPackage(s.dir, &r)
		profileStatus(s.roots, s.dir, &r)
		current := map[string]bool{}
		for _, i := range r.Items {
			if i.Level == 0 || (i.Level == 1 && i.inactive()) {
				continue
			}
			key := strings.Join([]string{i.ID, i.Version, i.Browser, i.Profile, i.Reason}, "\n")
			if !s.announced[key] && !current[key] && !s.paused() {
				s.notify(i)
			}
			current[key] = true
		}
		s.mu.Lock()
		r.Revision = s.report.Revision + 1
		s.report = r
		s.cache = next
		s.announced = current
		s.mu.Unlock()
	}()
}
func (s *Service) View() Report {
	s.mu.Lock()
	defer s.mu.Unlock()
	v := s.report
	v.Paused = s.paused == nil || s.paused()
	v.IDs = len(ids)
	v.Hashes = len(hashes)
	v.Domains = domainCount
	v.Browsers = s.browsers
	return v
}

// Parent handlers authenticate the local UI token and check Origin first.
// Connection can open only a verified local folder and the packaged setup guide.
func (s *Service) Handle(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	out := json.NewEncoder(w)
	if r.Method == "GET" {
		out.Encode(s.View())
		return
	}
	var input struct{ Action, Host, Browser string }
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024))
	dec.DisallowUnknownFields()
	if r.Method != "POST" || dec.Decode(&input) != nil {
		http.Error(w, "Некорректный запрос", 400)
		return
	}
	switch input.Action {
	case "sync":
		if v := s.View(); !v.Running && time.Now().Unix()-v.At >= 3 {
			s.begin(false)
		}
		out.Encode(s.View())
	case "repair":
		if v := s.View(); !v.PackageProblem || v.Running || v.Paused || repairFolder(s.dir) != nil {
			http.Error(w, "Восстановление недоступно. Запусти повторную проверку и проверь доступ к папке Pulse.", 400)
			return
		}
		s.begin(true)
		out.Encode(s.View())
	case "scan":
		s.begin(true)
		out.Encode(s.View())
	case "domain":
		if !validHost(input.Host) {
			http.Error(w, "Проверь имя сайта", 400)
			return
		}
		out.Encode(map[string]string{"Matched": match(input.Host)})
	case "connect", "export":
		path, e := Export(filepath.Join(s.dir, extensionFolder))
		if e != nil {
			http.Error(w, "Не удалось проверить папку расширения. Проверь права и целостность файлов. Изменённые файлы оставлены без изменений.", 400)
			return
		}
		interactive := input.Action == "connect" && os.Getenv("PULSE_TEST_DIR") == ""
		guided := interactive && showGuide(s.dir, input.Browser)
		opened := interactive && !guided && openFolder(path) == nil
		out.Encode(map[string]any{"Path": path, "Opened": opened, "Guided": guided})
	default:
		http.Error(w, "Неизвестный запрос", 400)
	}
}
