package main

import (
	"container/heap"
	"encoding/json"
	"fmt"
	"golang.org/x/sys/windows"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const maxRows = 24000
const maxDriveQueue = 32768
const maxFileQueue = 65536

type boundedJobs []fileJob

func (h boundedJobs) Len() int           { return len(h) }
func (h boundedJobs) Less(i, j int) bool { return jobOrder(h[i], h[j]) > 0 }
func (h boundedJobs) Swap(i, j int)      { h[i], h[j] = h[j], h[i] }
func (h *boundedJobs) Push(v any)        { *h = append(*h, v.(fileJob)) }
func (h *boundedJobs) Pop() any          { n := len(*h) - 1; j := (*h)[n]; *h = (*h)[:n]; return j }

type coverageRow struct{ Path, Target, Kind, Detail, Change string }
type coverageDisk struct {
	Path              string
	At                int64
	Files, Skipped    uint64
	Counts            map[string]int
	Changes, Deferred int
	Error             string
	rows              []coverageRow
	denied            map[string]bool
}
type fileJob struct {
	drive     fixedVolume
	path, key string
	at        uint64
	priority  bool
}
type driveAudit struct {
	coverageDisk
	drive      fixedVolume
	mounts     map[string]fixedVolume
	targets    map[string]bool
	reduced    map[windows.Handle]bool
	old, links map[string]string
	started    int64
	cutoff     uint64
	bytes      int
	slow       bool
	busy       func() bool
	known      map[string]bool
	jobs       boundedJobs
}
type driveBaseline struct {
	At    int64
	Links map[string]string
}
type coveragePrefs struct {
	Asked, Enabled, NextIdle bool
	LastRequest              int64
}
type coverageReport struct {
	Disks                                       []coverageDisk
	Prefs                                       coveragePrefs
	AV                                          scanState
	Queued, Analyzed, Failed, Detected, Dropped int
	Checking, Busy, Paused                      bool
	Message, Stage, LastFile                    string
	LastAt                                      int64
}
type coverageGuard struct {
	mu        sync.Mutex
	guard     *defense
	dir       string
	disks     map[string]coverageDisk
	jobs      []fileJob
	done      map[string]bool
	view      coverageReport
	busy      atomic.Bool
	avRefresh chan bool
	launches  chan behavior
	initial   []behavior
	urgent    []fileJob
	recent    []coverageRow
}

func (g *coverageGuard) init(dir string, d *defense) {
	g.guard = d
	g.disks = map[string]coverageDisk{}
	g.done = map[string]bool{}
	g.dir = filepath.Join(dir, "Guard")
	g.avRefresh = make(chan bool, 1)
	g.launches = make(chan behavior, 1024)
	g.view.Stage = "Ожидание замера нагрузки"
	g.busy.Store(true)
	if !g.load("options.json", &g.view.Prefs, 4096) {
		g.view.Prefs = coveragePrefs{}
	}
	g.view.Checking = true
	d.coverage = g
}
func (g *coverageGuard) load(file string, dest any, limit int64) bool {
	name := filepath.Join(g.dir, file)
	if !diskLocalDir(g.dir) {
		return false
	}
	info, e := os.Lstat(name)
	if e != nil || !info.Mode().IsRegular() || diskReparse(info) || info.Size() > limit {
		return false
	}
	b, e := os.ReadFile(name)
	return e == nil && int64(len(b)) <= limit && json.Unmarshal(b, dest) == nil
}
func (g *coverageGuard) save(file string, data any) bool {
	if !diskLocalDir(g.dir) {
		return false
	}
	tmp, e := os.CreateTemp(g.dir, ".guard-*")
	if e != nil {
		return false
	}
	err := json.NewEncoder(tmp).Encode(data)
	closeErr := tmp.Close()
	if err != nil || closeErr != nil || os.Rename(tmp.Name(), filepath.Join(g.dir, file)) != nil {
		os.Remove(tmp.Name())
		return false
	}
	return true
}
func baselineName(d fixedVolume) string {
	return "links-" + fingerprint([]byte(d.key()))[:20] + ".json"
}
func (g *coverageGuard) begin(d fixedVolume) *driveAudit {
	if g == nil {
		return nil
	}
	now := time.Now()
	a := &driveAudit{drive: d, started: now.Unix(), mounts: map[string]fixedVolume{}, targets: map[string]bool{}, links: map[string]string{}, reduced: map[windows.Handle]bool{}, known: map[string]bool{}, busy: g.busy.Load}
	a.Path = d.path
	a.Counts = map[string]int{}
	a.denied = map[string]bool{}
	drives, _ := localVolumes()
	for _, v := range drives {
		a.mounts[v.path] = v
	}
	var prev driveBaseline
	cutoff := now.Add(-48 * time.Hour)
	if g.load(baselineName(d), &prev, 6<<20) && prev.At > 0 && prev.At <= now.Unix() && len(prev.Links) <= maxRows {
		a.old = prev.Links
		if time.Unix(prev.At, 0).Before(cutoff) {
			cutoff = time.Unix(prev.At, 0)
		}
	}
	a.cutoff = uint64(cutoff.Unix()+11644473600) * 10000000
	g.mu.Lock()
	for key := range g.done {
		a.known[key] = true
	}
	for _, job := range g.jobs {
		a.known[job.key] = true
	}
	g.mu.Unlock()
	return a
}
func (a *driveAudit) room(n int) bool { return len(a.rows) < maxRows && a.bytes+n < 12<<20 }
func (a *driveAudit) omit()           { a.Counts["omitted"]++ }
func (a *driveAudit) add(row coverageRow) {
	n := len(row.Path) + len(row.Target) + len(row.Detail)
	if !a.room(n) {
		a.omit()
		return
	}
	a.bytes += n
	a.rows = append(a.rows, row)
	a.Counts[row.Kind]++
	if row.Kind == "denied" {
		a.denied[lower(row.Path)] = true
	}
}
func (a *driveAudit) linkChange(row *coverageRow, target string) {
	path := fingerprint([]byte(row.Path))
	value := fingerprint([]byte(target))
	a.links[path] = value
	if a.old == nil {
		return
	}
	previous, ok := a.old[path]
	if ok && previous == value {
		return
	}
	if ok {
		row.Change = "Изменена цель"
	} else {
		row.Change = "Новая ссылка"
	}
	a.Changes++
}
func (g *coverageGuard) event(level int, kind, title, detail string, b *behavior) {
	d := g.guard
	d.mu.Lock()
	defer d.mu.Unlock()
	d.add(time.Now().Unix(), level, kind, title, detail, b)
}

func (g *coverageGuard) finish(a *driveAudit, v Volume) {
	a.At = v.At
	a.Files = v.Files
	a.Skipped = v.Skipped
	a.Error = v.Error
	if v.Error == "" && a.Counts["omitted"] == 0 {
		// Preserve old fingerprints below newly inaccessible directories.
		if a.Counts["denied"]+a.Counts["other"] > 0 {
			for k, x := range a.old {
				if len(a.links) >= maxRows {
					break
				}
				if _, ok := a.links[k]; !ok {
					a.links[k] = x
				}
			}
		}
		if !g.save(baselineName(a.drive), driveBaseline{a.started, a.links}) {
			a.Error = "Не удалось сохранить образец ссылок"
		}
	}
	slices.SortStableFunc(a.rows, func(l, r coverageRow) int { return rowOrder(l) - rowOrder(r) })
	if a.Changes > 0 {
		first := a.rows[0]
		level := 0
		if rowOrder(first) == 0 {
			level = 1
		}
		g.event(level, "redirect", "Изменения ссылок на "+a.Path, fmt.Sprintf("Новых и изменённых · %d. Подробнее в покрытии защиты.", a.Changes), &behavior{name: filepath.Base(first.Path), path: first.Path})
	}
	g.mu.Lock()
	// Merge the queues without allowing a busy volume to crowd out new high priority items.
	g.jobs = append(g.jobs, a.jobs...)
	slices.SortStableFunc(g.jobs, jobOrder)
	if room := maxFileQueue - len(g.urgent); len(g.jobs) > room {
		g.view.Dropped += len(g.jobs) - room
		clear(g.jobs[room:])
		g.jobs = slices.Clip(g.jobs[:room])
	}
	g.disks[a.drive.key()] = a.coverageDisk
	// Replay processes seen while this disk was still being enumerated.
	g.initial = slices.DeleteFunc(g.initial, func(b behavior) bool {
		if !strings.EqualFold(b.path[:3], a.Path) {
			return false
		}
		if beneathDenied(b.path, a.denied) {
			select {
			case g.launches <- b:
			default:
				g.view.Dropped++
			}
		}
		return true
	})
	for key, x := range g.disks {
		if x.Path == a.Path && key != a.drive.key() {
			delete(g.disks, key)
		}
	}
	g.mu.Unlock()
	g.event(0, "coverage", "Учёт диска "+a.Path, fmt.Sprintf("Файлов %d · нет доступа %d · целей без подтверждения %d · повторно открыто %d", a.Files, a.Counts["denied"], a.Counts["unknown"], a.Counts["retry"]), nil)
}

func rowOrder(r coverageRow) int {
	if r.Change != "" {
		if r.Kind == "unknown" || r.Change == "Изменена цель" || unusualLocation(r.Target) {
			return 0
		}
		return 1
	}
	switch r.Kind {
	case "unknown", "other":
		return 2
	case "denied":
		return 3
	case "retry":
		return 4
	case "special":
		return 5
	}
	return 6
}
func (g *coverageGuard) snapshot() coverageReport {
	drives, _ := localVolumes()
	g.mu.Lock()
	defer g.mu.Unlock()
	v := g.view
	v.Queued = len(g.jobs) + len(g.urgent)
	for _, d := range drives {
		x := g.disks[d.key()]
		x.Path = d.path
		v.Disks = append(v.Disks, x)
	}
	return v
}

type coverageQuery struct {
	Drive, Kind, Query string
	Offset             int
}
type coveragePage struct {
	Rows  []coverageRow
	Total int
	At    int64
}

func (g *coverageGuard) details(q coverageQuery) coveragePage {
	var result coveragePage
	volumes, _ := localVolumes()
	for _, d := range volumes {
		if d.path != q.Drive {
			continue
		}
		g.mu.Lock()
		v := g.disks[d.key()]
		g.mu.Unlock()
		result.At = v.At
		if q.Kind == "content" || q.Kind == "failed" {
			g.mu.Lock()
			v.rows = slices.Clone(g.recent)
			g.mu.Unlock()
			slices.Reverse(v.rows)
		}
		query := lower(q.Query)
		for _, row := range v.rows {
			if len(row.Path) < 3 || !strings.EqualFold(row.Path[:3], q.Drive) {
				continue
			}
			if q.Kind != "" && q.Kind != row.Kind && !(q.Kind == "changes" && row.Change != "") {
				continue
			}
			if query != "" && !strings.Contains(lower(row.Path+" "+row.Target+" "+row.Detail), query) {
				continue
			}
			if result.Total >= q.Offset && len(result.Rows) < 40 {
				result.Rows = append(result.Rows, row)
			}
			result.Total++
		}
	}
	return result
}
func jobOrder(x, y fileJob) int {
	if x.priority != y.priority {
		if x.priority {
			return -1
		}
		return 1
	}
	if x.at > y.at {
		return -1
	}
	if x.at < y.at {
		return 1
	}
	return 0
}
func (a *driveAudit) candidate(dir string, r volumeRecord) {
	if r.changed < a.cutoff {
		return
	}
	name := r.name()
	switch lower(filepath.Ext(name)) {
	case ".exe", ".dll", ".com", ".scr", ".ps1", ".psm1", ".cmd", ".bat", ".vbs", ".vbe", ".wsf", ".js", ".jse", ".hta", ".lnk", ".msi", ".xll", ".cpl", ".sys", ".jar", ".mjs", ".reg", ".url", ".chm", ".docm", ".xlsm", ".pptm", ".py", ".pyd":
	default:
		return
	}
	path := filepath.Join(dir, name)
	id := fingerprint([]byte(fmt.Sprintf("%s:%s:%d:%d:%d", a.drive.mount, path, r.id, r.changed, r.size)))
	if a.known[id] {
		return
	}
	job := fileJob{a.drive, path, id, r.changed, unusualLocation(path) || strings.Contains(lower(path), "\\startup\\") || r.attr&windows.FILE_ATTRIBUTE_HIDDEN != 0}
	if len(path) > 2048 {
		a.Deferred++
		return
	}
	if len(a.jobs) < maxDriveQueue {
		a.jobs = append(a.jobs, job)
		if len(a.jobs) == maxDriveQueue {
			heap.Init(&a.jobs)
		}
		return
	}
	if jobOrder(job, a.jobs[0]) < 0 {
		a.jobs[0] = job
		heap.Fix(&a.jobs, 0)
	}
	a.Deferred++
}
