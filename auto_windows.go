package main

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

func inShare(p string) bool {
	return sharedRoot != "" && strings.HasPrefix(lower(p), lower(sharedRoot)+"\\")
}

func validMarkSource(m Mark) bool {
	switch m.Source {
	case "MCP", "Pulse":
		return true
	case "Авто":
		return m.Level == "review"
	case "Обмен":
		return true // Imported marks must survive disconnecting or moving a share.
	}
	return false
}
func markCount(marks []Mark, source string) int {
	n := 0
	for _, m := range marks {
		if m.Source == source {
			n++
		}
	}
	return n
}

// A cold inventory may not have reached the project yet. These extra scopes
// exist only for metadata, never for browsing or recycling.
func (m *Monitor) markSpaces(path string) ([]Space, bool) {
	m.mu.RLock()
	spaces, roots := m.index.Spaces, m.index.Roots
	warming := m.live.Status.Scanned == 0 && m.live.Status.Scanning
	m.mu.RUnlock()
	if sharedRoot != "" && (inShare(path) || strings.EqualFold(path, sharedRoot)) {
		return []Space{{Kind: "external", Name: "Общая папка", Path: sharedRoot}}, warming
	}
	if _, ok := enclosingSpace(spaces, path); ok {
		return spaces, warming
	}
	for _, root := range roots {
		if inside(lower(path), lower(root)) && safeFolder(root, m.home) {
			return []Space{{Kind: "project", Name: projectTitle(root), Path: root}}, warming
		}
	}
	for _, root := range watchParents(m.home, roots...) {
		if inside(lower(path), lower(root)) && diskLocalDir(root) {
			return []Space{{Kind: "external", Name: "Codex · новые проекты", Path: root}}, warming
		}
	}
	return spaces, warming
}

func watchParents(home string, roots ...string) []string {
	parents := []string{filepath.Join(home, "Documents", "Codex")}
	for _, root := range roots {
		if dir := workspaceBase(root); dir != "" {
			for _, name := range []string{"Chats", "Projects"} {
				p := filepath.Join(dir, name)
				if !includes(parents, p) {
					parents = append(parents, p)
				}
			}
		}
	}
	return parents
}
func watchRoots(home string, pins, roots []string) []string {
	var watch []string
	parents := watchParents(home, append(append([]string{}, pins...), roots...)...)
	add := func(path string) {
		if sharedRoot != "" && inside(lower(path), lower(sharedRoot)) {
			return
		}
		for _, root := range parents {
			if inside(lower(path), lower(root)) {
				path = root
				break
			}
		}
		for _, prior := range watch {
			if inside(lower(path), lower(prior)) {
				return
			}
		}
		watch = append(watch, path)
	}
	for _, r := range pins {
		add(r)
	}
	for _, r := range roots {
		add(r)
	}
	return watch
}

type autoTracker struct {
	pending chan string
	touch   chan string
	mu      sync.Mutex
	problem string
}

func (a *autoTracker) report(s string) {
	a.mu.Lock()
	a.problem = s
	a.mu.Unlock()
}
func (a *autoTracker) errorText() string {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.problem
}
func (m *Monitor) queueAuto(path string) {
	if m.auto.pending == nil || !m.health.automatic.Load() {
		return
	}
	select {
	case m.auto.pending <- path:
	default:
		m.auto.report("Много изменений сразу. Часть файлов могла остаться без меток")
	}
}
func (m *Monitor) touchAuto(path string) {
	if !m.health.automatic.Load() {
		return
	}
	select {
	case m.auto.touch <- path:
	default:
	}
}

// No content inspection or positive claim that Codex was the writer.
// The producer can later replace these provisional notes with explicit ones.
func autoReason(path string, size int64) string {
	p := lower(path)
	name := base(p)
	if strings.HasSuffix(name, ".pulse.json") || strings.HasPrefix(name, ".") || strings.HasPrefix(name, "~") || name == "agents.md" || name == "agents.override.md" || name == "package-lock.json" || name == "tsconfig.json" || name == "settings.json" || name == "package.json" || name == "config.json" {
		return ""
	}
	switch filepath.Ext(name) {
	case ".tmp", ".part", ".crdownload", ".partial", ".download", ".key", ".pem", ".pfx", ".lnk", ".url", ".swp", ".lock", ".new", ".exe", ".dll", ".syso", ".pyc", ".js", ".css", ".tsx", ".jsx", ".go", ".ps1", ".cmd", ".bat", ".cpp", ".cs", ".py", ".rs", ".sh", ".java", ".map", ".ts":
		return ""
	}
	for _, part := range strings.Split(filepath.Dir(p), "\\") {
		if part == ".git" || part == ".codex" || part == ".agents" || part == ".playwright-cli" || part == "target" || part == "dist" || part == "build" || part == "assembly" || diskFolder(part) == "deps" || diskFolder(part) == "cache" {
			return ""
		}
	}
	if inShare(path) {
		return "Новые данные в общей папке. Назначение и отправитель пока не подтверждены."
	}
	switch filepath.Ext(name) {
	case ".db", ".db3", ".sqlite", ".sqlite3", ".duckdb", ".mdb":
		return "База данных проекта. Проверьте, где хранится резервная копия и кто использует базу."
	case ".csv", ".tsv", ".parquet", ".feather", ".jsonl", ".ndjson", ".arrow", ".npy", ".npz", ".h5", ".hdf5", ".safetensors", ".pt", ".onnx", ".pkl", ".xlsx", ".xls", ".bin":
		return "Новый набор данных или результат расчёта. Возможность повторного получения не подтверждена."
	case ".tar", ".gz", ".zip", ".zst", ".7z", ".bak", ".dump", ".rar", ".bz2", ".xz":
		return "Архив или резервная копия. Наличие других экземпляров не проверено."
	}
	if size >= 64<<20 {
		return "Новый крупный файл проекта. Назначение требуется уточнить."
	}
	if filepath.Base(filepath.Dir(p)) == "outputs" || strings.Contains(p, "\\results\\") || strings.Contains(p, "\\datasets\\") || strings.Contains(p, "\\data\\") {
		return "Файл в каталоге данных или результатов. Проверьте, нужен ли он для повторения работы."
	}
	return ""
}

var autoWaiting = errors.New("Не удалось проверить часть новых файлов. Возможна длительная запись")

func (m *Monitor) autoNote(path string) error {
	if !m.health.automatic.Load() || catalogPath(path) != path || len(path) > 1000 || !validNote(path, 1000) {
		return nil
	}
	marks, problem, _ := m.marks.snapshot()
	if problem != "" {
		return errors.New(problem)
	}
	parent := filepath.Dir(path)
	near := 0
	for _, note := range marks {
		if inside(lower(path), lower(note.Path)) {
			return nil
		}
		if note.Source == "Авто" && strings.EqualFold(filepath.Dir(note.Path), parent) {
			near++
		}
	}
	spaces, _ := m.markSpaces(path)
	s, fi, err := verifiedPath(spaces, path)
	if err != nil {
		if s.Path == "" || !diskLocalDir(parent) {
			return nil
		}
		if f, e := os.Lstat(path); os.IsNotExist(e) || e == nil && diskReparse(f) {
			return nil
		}
		return autoWaiting
	}
	if !fi.Mode().IsRegular() || !markable(s, path, m.dir) {
		return nil
	}
	reason := autoReason(path, fi.Size())
	if reason == "" {
		return nil
	}
	if fi.Size() <= 0 || !canonicalMark(path) {
		return autoWaiting
	}
	links := linkCount(path)
	if links == 0 {
		return autoWaiting
	}
	if links != 1 {
		return nil
	}
	if near >= 12 {
		if strings.EqualFold(s.Path, parent) || strings.EqualFold(parent, sharedRoot) {
			if near >= 32 {
				m.auto.report("Много файлов в корне. Отметьте однородные папки по назначению")
				return nil
			}
		} else {
			path = parent
			reason = "В папке появилось много файлов данных. Метки объединены. Уточните назначение набора."
		}
	}
	_, err = m.storeMark(MarkRequest{Path: path, Level: "review", Reason: reason}, "Авто")
	return err
}
func (m *Monitor) autoLoop() {
	// Only newly created files enter the queue. An active stream of writes
	// can expedite a pending retry but cannot create new labels by itself.
	type notice struct {
		at    time.Time
		tries int
	}
	pending := make(map[string]notice)
	ticker := time.NewTicker(time.Second)
	prune := time.NewTicker(30 * time.Minute)
	defer prune.Stop()
	defer ticker.Stop()
	for {
		select {
		case p := <-m.auto.pending:
			if _, already := pending[p]; already {
				continue
			}
			if len(pending) < 1024 {
				pending[p] = notice{at: time.Now()}
			} else {
				m.auto.report("Очередь меток заполнена. Возможны пропуски")
			}
		case p := <-m.auto.touch:
			if entry, ok := pending[p]; ok && entry.tries > 0 && entry.at.After(time.Now()) {
				entry.at = time.Now()
				pending[p] = entry
			}
		case <-prune.C:
			if m.health.automatic.Load() {
				m.compactAutomatic()
			}
		case now := <-ticker.C:
			if !m.health.automatic.Load() {
				clear(pending)
				continue
			}
			n := 0
			for p, item := range pending {
				if now.Sub(item.at) < 1500*time.Millisecond {
					continue
				}
				n++
				if n > 32 {
					break
				}
				delete(pending, p)
				err := m.autoNote(p)
				if err != nil {
					if item.tries < 14 {
						backoff := time.Second << min(item.tries, 5)
						pending[p] = notice{now.Add(backoff), item.tries + 1}
					} else if err != nil {
						m.auto.report(err.Error())
					}
				}
			}
		}
	}
}

// Remove only provisional notes confirmed absent under an accessible
// parent. A missing drive or blocked folder must not erase a user's notes.
func (m *Monitor) compactAutomatic() {
	marks, problem, rev := m.marks.snapshot()
	if problem != "" || len(marks) == 0 {
		return
	}
	kept := make([]Mark, 0, len(marks))
	for _, note := range marks {
		if note.Source == "Авто" && diskLocalDir(filepath.Dir(note.Path)) {
			if _, err := os.Lstat(note.Path); os.IsNotExist(err) {
				continue
			}
		}
		kept = append(kept, note)
	}
	if len(kept) == len(marks) || !m.files.mu.TryLock() {
		return
	}
	defer m.files.mu.Unlock()
	m.marks.mu.Lock()
	defer m.marks.mu.Unlock()
	if rev != m.marks.rev {
		return
	}
	if atomicFile(m.marks.file, kept) != nil {
		m.auto.report("Не удалось обновить автоматические метки")
		return
	}
	m.marks.marks = kept
	m.marks.rev++
}
