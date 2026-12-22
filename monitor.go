package main

import (
	"bufio"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
)

type Status struct {
	Done, Total, Watch                 int
	Name, Problem, LogError, LiveError string
	Scanning, ProjectsReady            bool
	Revision, Scanned                  int64
}
type Inventory struct {
	Catalog
	Spaces []Space
	Custom []string
}
type Live struct {
	Frame
	Defense    defenseSummary
	Monitoring Monitoring
	Guard      GuardStatus
	Storage    string
	History    []Point
	Events     []Event
	Status     Status
}
type Monitor struct {
	lastCPU      systemSample
	coverage     coverageGuard
	defense      defense
	share        shareTracker
	health       healthTracker
	auto         autoTracker
	marks        importanceStore
	review       reviewStore
	guard        *mcpGuard
	volumes      VolumeMeter
	files        fileManager
	mu           sync.RWMutex
	dir, home    string
	live         Live
	index        Inventory
	custom       []string
	autoRoots    []string
	catalogReady bool
	tags         map[string]Tag
	request      chan bool
	watches      chan []string
}

func atomicFile(path string, value any) error {
	data, err := json.Marshal(value)
	if err != nil {
		return err
	}
	tmp := path + ".new"
	if err = os.WriteFile(tmp, data, 0600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}
func readLog[T any](path string, limit int) []T {
	var list []T
	for _, p := range []string{path + ".prev", path} {
		f, err := os.Open(p)
		if err != nil {
			continue
		}
		s := bufio.NewScanner(f)
		for s.Scan() {
			var v T
			if json.Unmarshal(s.Bytes(), &v) == nil {
				list = append(list, v)
			}
			if len(list) > limit*2 {
				list = slices.Clone(list[len(list)-limit:])
			}
		}
		f.Close()
	}
	return list[max(0, len(list)-limit):]
}
func newMonitor(dir, home string) *Monitor {
	m := &Monitor{dir: dir, home: home, tags: map[string]Tag{}, request: make(chan bool, 1), watches: make(chan []string, 1)}
	m.guard = newMCPGuard(dir)
	m.health.load(dir)
	m.auto.pending = make(chan string, 1024)
	m.auto.touch = make(chan string, 256)
	m.marks.load(dir)
	if data, err := os.ReadFile(filepath.Join(dir, "folders.json")); err == nil {
		var saved []string
		if json.Unmarshal(data, &saved) == nil {
			for _, root := range saved {
				if len(m.custom) >= 24 {
					break
				}
				if safeFolder(root, home) && !includes(m.custom, root) {
					m.custom = append(m.custom, root)
				}
			}
		}
	}
	m.index.Custom = slices.Clone(m.custom)
	m.index.Roots = slices.Clone(m.custom)
	m.live.Storage = dir
	m.live.Events = readLog[Event](filepath.Join(dir, "events.jsonl"), 500)
	m.live.History = readLog[Point](filepath.Join(dir, "samples.jsonl"), 1440)
	cutoff := time.Now().Unix() - 86400
	m.live.History = slices.DeleteFunc(m.live.History, func(p Point) bool { return p.At < cutoff })
	return m
}
func (m *Monitor) persist(file string, v any) {
	path := filepath.Join(m.dir, file+".jsonl")
	if st, err := os.Stat(path); err == nil && st.Size() >= 4<<20 {
		if err = os.Rename(path, path+".prev"); err != nil {
			m.live.Status.LogError = "Ошибка ротации журнала"
			return
		}
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0600)
	if err == nil {
		err = json.NewEncoder(f).Encode(v)
		if e := f.Close(); err == nil {
			err = e
		}
	}
	if err != nil {
		m.live.Status.LogError = "Не удаётся записать журнал"
	}
}

// Caller owns m.mu. Events are ordered oldest first.
func (m *Monitor) event(e Event) {
	if e.At == 0 {
		e.At = time.Now().Unix()
	}
	m.live.Events = append(m.live.Events, e)
	if len(m.live.Events) > 500 {
		m.live.Events = m.live.Events[len(m.live.Events)-500:]
	}
	m.persist("events", e)
}
func (m *Monitor) signal() {
	select {
	case m.request <- true:
	default:
	}
}

// Published catalog slices remain immutable while HTTP responses encode them.
// The automatic roots and pins are independent, so unpinning a Codex project
// does not remove it from the project list.
func (m *Monitor) mergedRootsLocked() []string {
	roots := slices.Clone(m.autoRoots)
	for _, root := range m.custom {
		if !includes(roots, root) {
			roots = append(roots, root)
		}
	}
	return roots
}

// Discover new working directories without walking rollouts, skills or project
// files. Retain the last known roots on a transient database failure.
func (m *Monitor) refreshRoots() {
	base := codexHome(m.home)
	if !catalogLocalDir(base) {
		return
	}
	seen := map[string]bool{}
	m.mu.RLock()
	for _, root := range m.autoRoots {
		seen[lower(root)] = true
	}
	m.mu.RUnlock()
	var additions []string
	add := func(path string) {
		path = catalogPath(path)
		key := lower(path)
		if seen[key] {
			return
		}
		seen[key] = true
		if catalogProject(m.home, path) {
			additions = append(additions, path)
		}
	}
	if path := catalogStateFile(base); path != "" {
		readCatalogDB(path, func(db uintptr) bool {
			for _, q := range []string{"SELECT DISTINCT cwd FROM threads", "SELECT path FROM project_roots"} {
				rows, ok := catalogQuery(db, q)
				if ok {
					for _, row := range rows {
						add(row[0])
					}
				}
			}
			return true
		})
	}
	var cfg Catalog
	cfg.config(base, add)
	catalogJSONRoots(base, add)
	if len(additions) == 0 {
		return
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	for _, root := range additions {
		if !includes(m.autoRoots, root) {
			m.autoRoots = append(m.autoRoots, root)
		}
	}
	slices.Sort(m.autoRoots)
	roots := m.mergedRootsLocked()
	if !slices.Equal(m.index.Roots, roots) {
		m.index.Roots = roots
		m.live.Status.ProjectsReady = false
		m.live.Status.Revision++
	}
}

func (m *Monitor) rootLoop() {
	tick := time.NewTicker(time.Minute)
	defer tick.Stop()
	for range tick.C {
		m.refreshRoots()
	}
}

// Windows totals are fresh on each request. Folder allocation is sampled
// separately and much less often than process memory on large data disks.
func nextVolume(report VolumeReport) string {
	if report.Scanning {
		return ""
	}
	var next string
	oldest := report.At - int64((2*time.Hour)/time.Second)
	for _, d := range report.Disks {
		if d.At == 0 {
			return d.Path
		}
		if d.At <= oldest {
			oldest, next = d.At, d.Path
		}
	}
	return next
}
func (m *Monitor) volumeLoop() {
	for {
		report := m.volumes.Snapshot()
		wait := 30 * time.Second
		if report.Scanning {
			wait = 5 * time.Second
		}
		path := nextVolume(report)
		if path != "" {
			for _, disk := range report.Disks {
				if disk.Path == path && disk.At > 0 && (inputIdle() < awayAfter || !onAC() || m.coverage.busy.Load()) {
					path = ""
					break
				}
			}
		}
		if path != "" && m.volumes.Start(path) == nil {
			wait = 5 * time.Second
		}
		time.Sleep(wait)
	}
}

func (m *Monitor) indexLoop() {
	go m.rootLoop()
	tick := time.NewTicker(30 * time.Minute)
	defer tick.Stop()
	for {
		m.mu.Lock()
		m.live.Status.Scanning = true
		m.live.Status.Total = 0
		m.live.Status.Done = 0
		m.live.Status.Name = "Каталог Codex"
		m.mu.Unlock()
		catalog := loadCatalog(m.home)
		m.mu.Lock()
		m.autoRoots = catalog.Roots
		m.catalogReady = true
		catalog.Roots = m.mergedRootsLocked()
		if !slices.Equal(m.index.Roots, catalog.Roots) {
			m.live.Status.ProjectsReady = false
		}
		idx := Inventory{Catalog: catalog, Custom: slices.Clone(m.custom), Spaces: m.index.Spaces}
		m.index = idx
		m.live.Status.Revision++
		m.mu.Unlock()
		var publish func([]Space)
		if len(idx.Spaces) == 0 {
			// During a cold scan expose completed rows as they arrive. Later
			// scans retain the last complete inventory until its replacement.
			publish = func(rows []Space) {
				rows = safeInventory(rows, m.dir)
				m.mu.Lock()
				m.index.Spaces = rows
				m.live.Status.Revision++
				m.mu.Unlock()
			}
		}
		diskRoots := idx.Roots

		spaces := scanDiskStreaming(m.home, diskRoots, func(done, total int, name string) {
			m.mu.Lock()
			m.live.Status.Done = done
			m.live.Status.Total = total
			m.live.Status.Name = name
			m.mu.Unlock()
		}, publish)
		m.mu.Lock()
		old := map[string]int64{}
		for _, s := range idx.Spaces {
			if s.Skipped == 0 {
				old[lower(s.Path)] = s.Bytes
			}
		}
		for _, s := range spaces {
			if n, ok := old[lower(s.Path)]; ok && s.Skipped == 0 && s.Bytes-n >= 10<<20 {
				m.event(Event{Kind: "growth", Name: s.Name, Group: s.Name, Detail: "Прирост с предыдущего замера", Bytes: uint64(s.Bytes - n)})
			}
		}
		m.index.Spaces = safeInventory(spaces, m.dir)
		m.live.Status.Scanning = false
		m.live.Status.Scanned = time.Now().Unix()
		m.live.Status.Revision++
		m.mu.Unlock()
		m.analyzeAsync(false)
		select {
		case <-m.request:
		case <-tick.C:
		}
	}
}
func includes(paths []string, root string) bool {
	for _, r := range paths {
		if strings.EqualFold(r, root) {
			return true
		}
	}
	return false
}
func (m *Monitor) changeFolder(root string, remove bool) error {
	root = filepath.Clean(strings.TrimSpace(root))
	if !remove && !safeFolder(root, m.home) {
		return fmt.Errorf("Укажите отдельную папку проекта на локальном диске")
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	next := slices.Clone(m.custom)
	if remove {
		next = slices.DeleteFunc(next, func(r string) bool { return strings.EqualFold(r, root) })
	} else if !includes(next, root) {
		if len(next) >= 24 {
			return fmt.Errorf("Можно закрепить до 24 папок")
		}
		next = append(next, root)
	}
	if slices.Equal(next, m.custom) {
		return nil
	}
	if err := atomicFile(filepath.Join(m.dir, "folders.json"), next); err != nil {
		return fmt.Errorf("Не удалось сохранить список")
	}
	m.custom = next
	m.index.Custom = slices.Clone(next)
	m.live.Status.Revision++
	roots := m.mergedRootsLocked()
	if !slices.Equal(m.index.Roots, roots) {
		m.index.Roots = roots
		m.live.Status.ProjectsReady = false
		// If initial discovery is still running, it will include the current
		// pins. Otherwise coalesce changes into at most one queued scan.
		if m.catalogReady {
			m.signal()
		}
	}
	m.notifyWatchesLocked()
	return nil
}
func (m *Monitor) tag(t Tag) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if len([]rune(t.Label)) > 72 {
		return fmt.Errorf("Слишком длинное название")
	}
	for _, p := range m.live.Procs {
		if p.ID != t.ID {
			continue
		}
		if t.Root == "" {
			delete(m.tags, t.ID)
			return nil
		}
		if !includes(m.index.Roots, t.Root) {
			break
		}
		m.tags[t.ID] = t
		m.event(Event{Kind: "tag", Name: t.Label, PID: p.PID, Group: projectTitle(t.Root), Bytes: p.RAM, Detail: p.Name})
		return nil
	}
	return fmt.Errorf("Обновите список проектов и процессов")
}
func (m *Monitor) recordDiff(f Frame, initial bool) {
	old := map[string]Proc{}
	for _, p := range m.live.Procs {
		old[p.ID] = p
	}
	for _, p := range f.Procs {
		was, exists := old[p.ID]
		delete(old, p.ID)
		if p.Kind == "other" || p.Kind == "self" {
			continue
		}
		name := p.Label
		if name == "" {
			name = p.Hint
		}
		_, manuallyTagged := m.tags[p.ID]
		if initial {
			// A collector that predates monitoring was observed, not started.
			if p.Kind == "project" {
				m.event(Event{Kind: "link", Name: name, Group: p.Group, PID: p.PID, Bytes: p.RAM, Detail: p.Reason})
			}
		} else if !exists {
			m.event(Event{Kind: "start", Name: name, Group: p.Group, PID: p.PID, Bytes: p.RAM, Detail: p.Reason})
		} else if p.Kind == "project" && was.Root != p.Root && !manuallyTagged {
			m.event(Event{Kind: "link", Name: name, Group: p.Group, PID: p.PID, Bytes: p.RAM, Detail: p.Reason})
		} else if p.RAM > was.RAM+(128<<20) {
			m.event(Event{Kind: "ram", Name: name, Group: p.Group, PID: p.PID, Bytes: p.RAM - was.RAM, Detail: "Рост частной памяти"})
		}
	}
	for id, p := range old {
		delete(m.tags, id)
		if p.Kind == "other" || p.Kind == "self" {
			continue
		}
		name := p.Label
		if name == "" {
			name = p.Hint
		}
		m.event(Event{Kind: "exit", Name: name, Group: p.Group, PID: p.PID, Bytes: p.Peak, Detail: "Пиковая RAM за наблюдение"})
	}
}
func (m *Monitor) notifyWatchesLocked() {
	roots := slices.Clone(m.custom)
	for _, g := range m.live.Groups {
		if g.Kind == "project" && includes(m.index.Roots, g.Root) && !includes(roots, g.Root) {
			roots = append(roots, g.Root)
		}
	}
	if m.health.automatic.Load() {
		roots = watchRoots(m.home, roots, m.index.Roots)
	}
	// Producers hold m.mu. Replace an outdated queued list after a pin change.
	select {
	case <-m.watches:
	default:
	}
	select {
	case m.watches <- roots:
	default:
	}
}

func (m *Monitor) loop() {
	var last time.Time
	var minute int64
	var previous map[int]RawProc
	var peaks map[int]uint64
	timer := time.NewTicker(3 * time.Second)
	defer timer.Stop()
	for {
		raw, err := sampleWindows()
		now := time.Now()
		var actions []Event
		var observed []Proc
		if err == nil {
			actions = m.guard.step(raw, now)
		}
		m.mu.Lock()
		if err == nil {
			for _, action := range actions {
				m.event(action)
			}
			m.live.Status.LiveError = ""
			f := categorize(raw, m.index.Roots, m.tags, previous, peaks, now, now.Sub(last).Seconds())
			previous = make(map[int]RawProc, len(raw.Procs))
			peaks = make(map[int]uint64, len(raw.Procs))
			for _, p := range raw.Procs {
				previous[p.PID] = p
			}
			for _, p := range f.Procs {
				peaks[p.PID] = p.Peak
			}
			m.recordDiff(f, last.IsZero())
			if last.IsZero() {
				m.event(Event{Kind: "system", Name: "Монитор запущен", Detail: fmt.Sprintf("%d процессов Windows", len(f.Procs))})
			}
			last = now
			m.live.Frame = f
			observed = f.Procs
			m.live.Status.ProjectsReady = m.catalogReady
			// Keep one sample per minute for the day, plus detailed recent readings.
			h := m.live.History
			if len(h) > 0 && h[len(h)-1].At >= f.At {
				h = nil
			}
			h = append(h, f.Point)
			if minute != f.At/60 {
				minute = f.At / 60
				m.persist("samples", f.Point)
				var tracked []Group
				for _, g := range f.Groups {
					if g.Kind != "other" {
						tracked = append(tracked, g)
					}
				}
				m.persist("groups", struct {
					At     int64
					Groups []Group
				}{f.At, tracked})
				compact := make([]Point, 0, 1800)
				for _, pt := range h {
					if pt.At < f.At-86400 {
						continue
					}
					if pt.At < f.At-900 && len(compact) > 0 && compact[len(compact)-1].At/60 == pt.At/60 {
						continue
					}
					compact = append(compact, pt)
				}
				h = compact
			}
			m.live.History = h
			m.notifyWatchesLocked()
		} else {
			m.live.Status.LiveError = "Windows не вернула метрики процессов"
		}
		m.mu.Unlock()
		if observed != nil {
			m.defense.sample(observed, previous, now.Unix())
		}
		<-timer.C
	}
}
