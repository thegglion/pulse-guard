package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

type Candidate struct {
	root, owner                                string
	Path, Project, Kind, Reason, Original, SHA string
	Bytes, Allocated, Updated, Files           int64
	id                                         recycleIdentity
	proof                                      pairFingerprint
}
type reviewStore struct {
	mu                      sync.RWMutex
	items                   []Candidate
	at                      int64
	running, again, partial bool
	generation              uint64
}
type reviewResponse struct {
	At                      int64
	MarkRevision            uint64
	Scanning, Partial       bool
	Candidates              []Candidate
	Marks                   []Mark
	Error                   string
	Eligible, Copies, Cache int64
	Held                    int
}

func (m *Monitor) analyzeAsync(full bool) {
	r := &m.review
	r.mu.Lock()
	if r.running {
		r.again = true
		r.mu.Unlock()
		return
	}
	r.running = true
	r.mu.Unlock()
	go func() {
		for {
			r.mu.RLock()
			generation := r.generation
			previous := r.items
			r.mu.RUnlock()
			if full {
				previous = nil
			}
			m.mu.RLock()
			spaces := m.index.Spaces
			procs := m.live.Procs
			m.mu.RUnlock()
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
			items, partial := scanAvailable(ctx, spaces, m.dir, procs, previous)
			cancel()
			r.mu.Lock()
			if generation == r.generation {
				r.items, r.at, r.partial = items, time.Now().Unix(), partial
			}
			r.running = r.again
			r.again = false
			retry := r.running
			r.mu.Unlock()
			full = true
			if !retry {
				return
			}
		}
	}()
}
func checkCandidate(ctx context.Context, s Space, path, storage string, now time.Time, prior pairFingerprint) (Candidate, func(), error) {
	v := Candidate{Path: path, Project: s.Name, root: s.Path, owner: s.Owner}
	if s.Owner != "" {
		v.Project = base(s.Owner)
	}
	if !markable(s, path, storage) || !canonicalMark(path) {
		return v, nil, badPath
	}
	if !reviewable(s) || profileWarning != "" {
		return v, nil, badPath
	}
	if disposableName(base(path)) {
		c, err := checkDisposable(ctx, s, path, now)
		if err != nil {
			return v, nil, err
		}
		v.Kind = "cache"
		v.Bytes, v.Allocated, v.Files, v.Updated, v.Reason = c.Bytes, c.Allocated, c.Files, c.Updated, c.Reason
		return v, func() {}, nil
	}

	c, err := checkKnownCopy(ctx, s.Path, path, prior)
	if err != nil {
		return v, nil, err
	}
	v.Bytes, v.Allocated, v.Files, v.Updated = c.Bytes, c.Allocated, 1, c.Updated
	v.proof = c.proof
	v.SHA, v.Original, v.id = c.SHA, c.Original, c.id
	v.Kind, v.Reason = "copy", "Временная копия. Содержимое совпало с оригиналом по SHA-256."
	return v, func() { c.Close() }, nil
}
func scanRecommendations(ctx context.Context, spaces []Space, storage string) ([]Candidate, bool) {
	return scanAvailable(ctx, spaces, storage, nil, nil)
}
func scanAvailable(ctx context.Context, spaces []Space, storage string, procs []Proc, previous []Candidate) ([]Candidate, bool) {
	var out []Candidate
	seen := map[string]bool{}
	now := time.Now()
	partial := false
	attempts := 0
	proofs := make(map[string]pairFingerprint)
	for _, c := range previous {
		if c.Kind == "copy" {
			proofs[c.Path] = c.proof
		}
	}
	// Process the same rule set for every project. Keep the global time and count ceilings.
	for _, s := range spaces {
		if !reviewable(s) {
			continue
		}
		if len(s.cacheChecks) >= 128 || s.Skipped > 0 {
			partial = true
		}
		var paths []string
		for p, original := range probeCopies(s.Path) {
			owner, ok := enclosingSpace(spaces, original)
			if ok && strings.EqualFold(s.Path, owner.Path) && markable(s, original, storage) {
				paths = append(paths, p)
			}
		}
		paths = append(paths, s.cacheChecks...)
		for _, p := range paths {
			if ctx.Err() != nil || attempts >= 600 {
				partial = true
				break
			}
			if seen[lower(p)] {
				continue
			}
			seen[lower(p)] = true
			if activeReview(Candidate{Path: p, Project: s.Name, root: s.Path, owner: s.Owner}, procs) {
				partial = true
				continue
			}
			attempts++
			owner, ok := enclosingSpace(spaces, p)
			if !ok || !strings.EqualFold(owner.Path, s.Path) {
				continue
			}
			if _, _, err := verifiedPath(spaces, p); err != nil {
				continue
			}
			c, closeCheck, err := checkCandidate(ctx, s, p, storage, now, proofs[p])
			if err != nil {
				continue
			}
			closeCheck()
			if c.Allocated <= 0 || c.Files <= 0 {
				continue
			}
			out = append(out, c)
		}
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Allocated == out[j].Allocated {
			return out[i].Path < out[j].Path
		}
		return out[i].Allocated > out[j].Allocated
	})
	return out, partial || ctx.Err() != nil
}
func activeReview(c Candidate, procs []Proc) bool {
	path := lower(c.Path)
	loc := location(c.root)
	for _, p := range procs {
		if p.Kind == "self" {
			continue
		}
		if p.scriptName != "" && includes(loc.ScriptNames, p.scriptName) {
			return true
		}
		if p.Kind != "mcp" && p.Root != "" && inside(path, lower(p.Root)) {
			return true
		}
		for _, root := range []string{c.root, c.owner} {
			if root == "" {
				continue
			}
			key := lower(root)
			if p.Kind != "mcp" && p.Root != "" && inside(lower(p.Root), key) {
				return true
			}
			for _, actual := range p.activity {
				if actual != "" && inside(actual, key) {
					return true
				}
			}
		}
	}
	return false
}
func (m *Monitor) reviewSnapshot(query string) reviewResponse {
	r := &m.review
	r.mu.RLock()
	v := reviewResponse{At: r.at, Scanning: r.running, Partial: r.partial}
	items := r.items
	r.mu.RUnlock()
	v.Marks, v.Error, v.MarkRevision = m.marks.snapshot()
	m.mu.RLock()
	procs := m.live.Procs
	if m.live.Status.Scanned == 0 {
		v.Partial = true
		v.Scanning = v.Scanning || m.live.Status.Scanning
	}
	v.Partial = v.Partial || v.At == 0
	liveOK := m.live.At != 0 && time.Now().Unix()-m.live.At < 20 && m.live.Status.LiveError == ""
	m.mu.RUnlock()
	if !liveOK && v.Error == "" {
		v.Error = "Ожидание свежего снимка процессов"
	}
	q := lower(strings.TrimSpace(query))
	for _, c := range items {
		if !strings.Contains(lower(c.Project+" "+base(c.Path)+" "+c.Kind+" "+filepath.VolumeName(c.Path)), q) {
			continue
		}
		if v.Error != "" || activeReview(c, procs) || markBlocks(v.Marks, c.Path, true) {
			v.Held++
			continue
		}
		v.Candidates = append(v.Candidates, c)
		v.Eligible += c.Allocated
		if c.Kind == "copy" {
			v.Copies += c.Allocated
		} else {
			v.Cache += c.Allocated
		}
	}
	return v
}
func (m *Monitor) cleanupSummary(query string) obj {
	v := m.reviewSnapshot(query)
	rows := []obj{}
	for _, c := range v.Candidates {
		if len(rows) >= 40 {
			break
		}
		rows = append(rows, obj{"name": base(c.Path), "project": c.Project, "kind": c.Kind, "allocatedBytes": c.Allocated, "files": c.Files, "verifiedCopy": c.Kind == "copy"})
	}
	labels := []obj{}
	for i := len(v.Marks) - 1; i >= 0 && len(labels) < 40; i-- {
		a := v.Marks[i]
		if strings.Contains(lower(a.Project+" "+base(a.Path)+" "+a.Level), lower(strings.TrimSpace(query))) {
			labels = append(labels, obj{"project": a.Project, "name": base(a.Path), "level": a.Level, "source": a.Source, "updated": a.At})
		}
	}
	return obj{"sampleUnix": time.Now().Unix(), "scannedUnix": v.At, "scanning": v.Scanning, "partial": v.Partial, "error": v.Error, "eligibleAllocatedBytes": v.Eligible, "copiesBytes": v.Copies, "cacheBytes": v.Cache, "eligibleCount": len(v.Candidates), "rows": rows, "markCount": len(v.Marks), "marks": labels, "held": v.Held}
}
func (m *Monitor) reviewAPI(w http.ResponseWriter, r *http.Request) {
	var out any
	switch r.Method + " " + r.URL.Path {
	case "POST /api/compare":
		var req similarPair
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192))
		dec.DisallowUnknownFields()
		if dec.Decode(&req) != nil || dec.Decode(&struct{}{}) != io.EOF {
			http.Error(w, "Нужна пара из текущего списка", 400)
			return
		}
		ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
		defer cancel()
		result, err := m.compareFiles(ctx, req)
		if err != nil {
			http.Error(w, "Сравнение недоступно. Проверьте, что файлы старше суток, не заняты и не изменились.", 400)
			return
		}
		out = result
	case "GET /api/review":
		out = m.reviewSnapshot("")
	case "POST /api/review":
		m.analyzeAsync(true)
		out = true
	case "POST /api/mark", "POST /api/mcp-mark":
		var req MarkRequest
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8192))
		dec.DisallowUnknownFields()
		if dec.Decode(&req) != nil || dec.Decode(&struct{}{}) != io.EOF {
			http.Error(w, "Некорректная метка", 400)
			return
		}
		var err error
		out, err = m.setMark(req, r.URL.Path == "/api/mcp-mark")
		if err != nil {
			http.Error(w, err.Error(), 400)
			return
		}
	default:
		http.Error(w, "Не найдено", 404)
		return
	}
	json.NewEncoder(w).Encode(out)
}

var staleCandidate = errors.New("Не удалось повторно подтвердить копию или кэш. Обновите разбор данных")

func (m *Monitor) reviewPaths(paths []string) ([]Candidate, error) {
	v := m.reviewSnapshot("")
	if len(paths) == 0 || len(paths) > 50 {
		return nil, staleCandidate
	}
	var out []Candidate
	for _, p := range paths {
		for _, c := range v.Candidates {
			if p == c.Path {
				out = append(out, c)
				break
			}
		}
	}
	if len(out) != len(paths) {
		return nil, staleCandidate
	}
	return out, nil
}

// The general file browser stays read-only for all external data.
// For a reviewed selection, grant a scoped exception only to each verified
// path and keep every original locked through Shell confirmation.
func (m *Monitor) checkedSpaces(ctx context.Context, spaces []Space, paths []string, checked []Candidate) ([]Space, func(), error) {
	var closers []func()
	release := func() {
		for _, f := range closers {
			f()
		}
	}
	marks, problem, _ := m.marks.snapshot()
	if problem != "" {
		return nil, release, errors.New(problem)
	}
	out := append([]Space(nil), spaces...)
	for i, p := range paths {
		if markBlocks(marks, p, len(checked) > 0) {
			return nil, release, errors.New("Объект или вложенная папка защищены меткой важности")
		}
		if len(checked) == 0 {
			continue
		}
		if len(paths) != len(checked) || checked[i].Path != p {
			return nil, release, staleCandidate
		}
		s, _, e := verifiedPath(spaces, p)
		if e != nil {
			return nil, release, e
		}
		c, done, e := checkCandidate(ctx, s, p, m.dir, time.Now(), pairFingerprint{})
		if e != nil {
			return nil, release, staleCandidate
		}
		closers = append(closers, done)
		old := checked[i]
		if c != old {
			return nil, release, staleCandidate
		}
		if s.Kind == "external" && reviewable(s) {
			for j := range out {
				if out[j].Path == s.Path {
					out[j].Kind = "project"
				}
			}
		}
	}
	if len(checked) > 0 {
		m.mu.RLock()
		defer m.mu.RUnlock()
		if m.live.At == 0 || time.Now().Unix()-m.live.At > 20 || m.live.Status.LiveError != "" {
			return nil, release, staleCandidate
		}
		for _, c := range checked {
			if activeReview(c, m.live.Procs) {
				return nil, release, errors.New("Проект активен. Завершите его работу и обновите проверку")
			}
		}
	}
	return out, release, nil
}
func bindChecked(items []selection, checked []Candidate) error {
	if len(checked) == 0 {
		return nil
	}
	if len(items) != len(checked) {
		return staleCandidate
	}
	for i, s := range items {
		c := checked[i]
		if s.Path != c.Path || s.Bytes != c.Bytes || s.Files != c.Files || c.Kind == "copy" && (c.id != s.id || s.Dir) || c.Kind == "cache" && !s.Dir {
			return staleCandidate
		}
	}
	return nil
}
