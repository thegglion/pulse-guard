//go:build darwin || linux

package main

import (
	"context"
	"crypto/sha256"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"
)

type Item struct {
	Path, Kind                 string
	Bytes, Allocated, Modified int64
}
type Candidate struct {
	Item
	Original string
	Verified bool
}
type Analysis struct {
	Root                                             string
	Started, At, Bytes, Allocated, Cache, Logs, Deps int64
	Files, Dirs, Skipped                             int
	Partial, Cancelled                               bool
	Reason                                           string
	Gaps, Large, Folders, Recent                     []Item
	Pairs                                            []Candidate
}
type fileID struct{ dev, ino uint64 }

func id(i os.FileInfo) fileID {
	v := i.Sys().(*syscall.Stat_t)
	return fileID{uint64(v.Dev), uint64(v.Ino)}
}
func allocation(i os.FileInfo) int64 { return i.Sys().(*syscall.Stat_t).Blocks * 512 }
func category(p string) string {
	p = strings.ToLower(p)
	for _, part := range strings.Split(p, "/") {
		switch part {
		case "__pycache__", ".pytest_cache", "caches", ".cache", "cache":
			return "Кэш"
		case "node_modules", "vendor", ".venv", "venv", "packages":
			return "Зависимости"
		case "logs", "log":
			return "Журналы"
		}
	}
	switch filepath.Ext(p) {
	case ".log", ".jsonl":
		return "Журналы"
	case ".db", ".sqlite", ".csv", ".parquet", ".sqlite3", ".json", ".arrow":
		return "Данные"
	case ".zip", ".tar", ".gz", ".7z", ".xz", ".dmg":
		return "Архив"
	case ".py", ".sh", ".js", ".ts", ".go", ".rs", ".swift":
		return "Код"
	}
	return "Файл"
}
func (a *Analysis) gap(p, kind string) {
	a.Partial = true
	a.Skipped++
	if len(a.Gaps) < 1000 {
		a.Gaps = append(a.Gaps, Item{Path: p, Kind: kind})
	}
}
func why(e error) string {
	if errors.Is(e, os.ErrPermission) {
		return "Нет доступа"
	}
	if errors.Is(e, os.ErrNotExist) {
		return "Объект исчез"
	}
	return "Ошибка чтения"
}
func largest(list []Item, it Item, limit int) []Item {
	if len(list) == limit && list[len(list)-1].Bytes >= it.Bytes {
		return list
	}
	n := sort.Search(len(list), func(i int) bool { return list[i].Bytes < it.Bytes })
	list = append(list, Item{})
	copy(list[n+1:], list[n:])
	list[n] = it
	return list[:min(len(list), limit)]
}
func mountList() map[string]bool {
	deny := map[string]bool{"/dev": true, "/proc": true, "/sys": true, "/run": true, "/net": true, "/Network": true, "/System/Volumes": true}
	if runtime.GOOS == "linux" {
		b, e := os.ReadFile("/proc/self/mountinfo")
		if e != nil {
			deny["/"] = true
			return deny
		}
		for _, line := range strings.Split(string(b), "\n") {
			a := strings.Fields(line)
			if len(a) < 5 {
				continue
			}
			path := strings.NewReplacer("\\040", " ", "\\011", "\t", "\\134", "\\").Replace(a[4])
			if path != "/" {
				deny[path] = true
			}
		}
	} else {
		for _, line := range strings.Split(cmd("/sbin/mount"), "\n") {
			_, s, ok := strings.Cut(line, " on ")
			p, _, _ := strings.Cut(s, " (")
			if ok && p != "/" {
				deny[p] = true
			}
		}
	}
	return deny
}
func localPath(p string) bool {
	if !filepath.IsAbs(p) || filepath.Clean(p) != p {
		return false
	}
	denied := mountList()
	if denied["/"] {
		return false
	}
	for _, d := range drives() {
		delete(denied, d.Path)
	}
	for part := p; part != "/"; part = filepath.Dir(part) {
		if denied[part] {
			return false
		}
	}
	return true
}
func drives() []Disk { state.Lock(); defer state.Unlock(); return state.r.Disks }
func validRoot(p string) bool {
	if !localPath(p) || !canonical(p) {
		return false
	}
	if p == homeDir {
		return true
	}
	for _, d := range drives() {
		if p == d.Path {
			return true
		}
	}
	return rootOK(p)
}

type walkState struct {
	ctx      context.Context
	a        Analysis
	mounts   map[string]bool
	links    map[fileID]bool
	seen     map[string]Item
	deadline time.Time
	startDev uint64
	project  bool
	idle     bool
	publish  func(Analysis)
}

func (s *walkState) limit() bool {
	if s.a.Reason != "" {
		return true
	}
	if s.ctx.Err() != nil || s.idle && !canWork() {
		s.a.Reason = "Остановлено"
		s.a.Cancelled = true
	} else if time.Now().After(s.deadline) || s.a.Files+s.a.Dirs >= 8000000 {
		s.a.Reason = "Лимит времени или записей"
	}
	if s.a.Reason != "" {
		s.a.Partial = true
		return true
	}
	return false
}
func (s *walkState) walk(dir *os.File, p string, depth int) {
	defer dir.Close()
	if depth > 96 {
		s.a.gap(p, "Глубина")
		return
	}
	s.a.Dirs++
	for {
		entries, e := dir.ReadDir(256)
		for _, d := range entries {
			path := filepath.Join(p, d.Name())
			if s.mounts[path] || path == baseDir {
				s.a.gap(path, "Отдельный том или служебная папка")
				continue
			}
			if d.Type()&os.ModeSymlink != 0 {
				s.a.gap(path, "Ссылка")
				continue
			}
			i, err := d.Info()
			if err != nil {
				s.a.gap(path, why(err))
				continue
			}
			if s.startDev != id(i).dev && runtime.GOOS != "darwin" {
				s.a.gap(path, "Другой том")
				continue
			}
			if i.IsDir() {
				if s.limit() {
					return
				}
				before, alloc := s.a.Bytes, s.a.Allocated
				sub, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_DIRECTORY, 0)
				if err != nil {
					s.a.gap(path, why(err))
					continue
				}
				st, err := sub.Stat()
				if err != nil || !os.SameFile(i, st) {
					sub.Close()
					s.a.gap(path, "Изменено")
					continue
				}
				s.walk(sub, path, depth+1)
				if depth < 3 {
					s.a.Folders = largest(s.a.Folders, Item{path, "Папка", s.a.Bytes - before, s.a.Allocated - alloc, i.ModTime().Unix()}, 100)
				}
				if s.a.Reason != "" {
					return
				}
				continue
			}
			if !i.Mode().IsRegular() {
				s.a.gap(path, "Специальный объект")
				continue
			}
			if i.Sys().(*syscall.Stat_t).Nlink > 1 {
				if s.links[id(i)] {
					s.a.gap(path, "Учтена жёсткая ссылка")
					continue
				}
				if len(s.links) >= 100000 {
					s.a.gap(path, "Лимит идентификаторов")
					continue
				}
				s.links[id(i)] = true
			}
			s.a.Files++
			kind := category(path)
			it := Item{path, kind, i.Size(), allocation(i), i.ModTime().Unix()}
			s.a.Bytes += it.Bytes
			s.a.Allocated += it.Allocated
			switch kind {
			case "Кэш":
				s.a.Cache += it.Bytes
			case "Зависимости":
				s.a.Deps += it.Bytes
			case "Журналы":
				s.a.Logs += it.Bytes
			}
			s.a.Large = largest(s.a.Large, it, 100)
			if !private(path) {
				if risky(path, i) && time.Since(i.ModTime()) < 72*time.Hour && len(s.a.Recent) < 500 {
					s.a.Recent = append(s.a.Recent, it)
				}
				if s.project && time.Since(i.ModTime()) > 24*time.Hour && it.Bytes > 0 && it.Bytes <= 32<<20 && len(s.a.Pairs) < 64 && i.Sys().(*syscall.Stat_t).Nlink == 1 {
					if src := sourceFor(path); src != "" {
						if j, e := os.Lstat(src); e == nil && j.Mode().IsRegular() {
							s.a.Pairs = append(s.a.Pairs, Candidate{it, src, false})
						}
					} else if it.Bytes >= 256<<10 {
						key := fmt.Sprintf("%d:%s", it.Bytes, d.Name())
						if first, ok := s.seen[key]; ok {
							s.a.Pairs = append(s.a.Pairs, Candidate{it, first.Path, false})
						} else if len(s.seen) < 4096 {
							s.seen[key] = it
						}
					}
				}
			}
			if s.a.Files%256 == 0 {
				if s.limit() {
					return
				}
				time.Sleep(3 * time.Millisecond)
			}
			if s.a.Files%4096 == 0 && s.publish != nil {
				s.publish(s.a)
			}
		}
		if e != nil {
			if e != io.EOF {
				s.a.gap(p, why(e))
			}
			return
		}
	}
}
func sourceFor(p string) string {
	name := filepath.Base(p)
	prefix, rest, ok := strings.Cut(name, ".cpython-")
	if !ok || prefix == "" || filepath.Base(filepath.Dir(p)) != "__pycache__" || !strings.HasSuffix(rest, ".pyc") {
		return ""
	}
	v := strings.TrimSuffix(rest, ".pyc")
	if len(v) < 2 || len(v) > 3 || strings.Trim(v, "0123456789") != "" {
		return ""
	}
	return filepath.Join(filepath.Dir(filepath.Dir(p)), prefix+".py")
}
func analyze(ctx context.Context, p string, project, idle bool, publish func(Analysis)) Analysis {
	now := time.Now()
	s := walkState{ctx: ctx, a: Analysis{Root: p, Started: now.Unix()}, mounts: mountList(), links: map[fileID]bool{}, seen: map[string]Item{}, deadline: now.Add(30 * time.Minute), project: project, idle: idle, publish: publish}
	if !validRoot(p) || project && !rootOK(p) {
		s.a.gap(p, "Путь недоступен")
		return s.a
	}
	f, e := os.OpenFile(p, os.O_RDONLY|syscall.O_DIRECTORY|syscall.O_NOFOLLOW, 0)
	if e != nil {
		s.a.gap(p, why(e))
		return s.a
	}
	i, e := f.Stat()
	if e != nil {
		f.Close()
		s.a.gap(p, why(e))
		return s.a
	}
	s.startDev = id(i).dev
	s.walk(f, p, 0)
	s.a.At = time.Now().Unix()
	return s.a
}

var scans = struct {
	sync.Mutex
	results map[string]Analysis
	cancel  context.CancelFunc
	current Analysis
}{results: map[string]Analysis{}}

func snapshot() ([]Analysis, Analysis) {
	scans.Lock()
	defer scans.Unlock()
	list := make([]Analysis, 0, len(scans.results))
	for _, a := range scans.results {
		list = append(list, a)
	}
	sort.Slice(list, func(i, j int) bool { return list[i].At > list[j].At })
	return list, scans.current
}
func cancelScan() {
	scans.Lock()
	defer scans.Unlock()
	if scans.cancel != nil {
		scans.cancel()
	}
}
func startScan(roots []string, idle bool) error {
	if len(roots) == 0 {
		return denied
	}
	scans.Lock()
	defer scans.Unlock()
	if scans.cancel != nil {
		return errors.New("Уже идёт анализ")
	}
	ctx, cancel := context.WithCancel(context.Background())
	scans.cancel = cancel
	go func() {
		defer func() { cancel(); scans.Lock(); scans.current = Analysis{}; scans.cancel = nil; scans.Unlock() }()
		for _, p := range roots {
			if ctx.Err() != nil || idle && !canWork() {
				break
			}
			publish := func(a Analysis) {
				scans.Lock()
				scans.current = Analysis{Root: p, Files: a.Files, Bytes: a.Bytes, Skipped: a.Skipped}
				scans.Unlock()
			}
			publish(Analysis{})
			project := false
			for _, r := range projects() {
				if p == r {
					project = true
					break
				}
			}
			a := analyze(ctx, p, project, idle, publish)
			if a.Cancelled {
				record("files", "Анализ остановлен · "+filepath.Base(p), 0)
				break
			}
			if project && options().AutoMark {
				autoMark(a)
			}
			scans.Lock()
			if len(scans.results) >= 64 {
				var oldest string
				for k, d := range scans.results {
					if oldest == "" || d.At < scans.results[oldest].At {
						oldest = k
					}
				}
				delete(scans.results, oldest)
			}
			scans.results[p] = a
			scans.Unlock()
			record("files", fmt.Sprintf("%s · файлов %d · пропусков %d", filepath.Base(p), a.Files, a.Skipped), 0)
		}
	}()
	return nil
}
func autoMark(a Analysis) {
	n := 0
	for _, i := range a.Large {
		if n >= 8 {
			return
		}
		if i.Kind != "Данные" && i.Kind != "Архив" || i.Bytes < 1<<20 || time.Now().Unix()-i.Modified > 86400 {
			continue
		}
		if setMark(Mark{Path: i.Path, Level: "review", Reason: "Недавние данные проекта"}, "Auto") == nil {
			n++
		}
	}
}
func safeHash(p string) (string, os.FileInfo, error) {
	if !tracked(p) {
		return "", nil, denied
	}
	f, e := os.OpenFile(p, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if e != nil {
		return "", nil, denied
	}
	defer f.Close()
	i, e := f.Stat()
	if e != nil || !i.Mode().IsRegular() || i.Size() > 32<<20 || i.Sys().(*syscall.Stat_t).Nlink != 1 {
		return "", nil, denied
	}
	h := sha256.New()
	n, e := io.Copy(h, io.LimitReader(f, 32<<20+1))
	j, err := os.Lstat(p)
	if e != nil || err != nil || n != i.Size() || !os.SameFile(i, j) || !i.ModTime().Equal(j.ModTime()) {
		return "", nil, denied
	}
	return hex.EncodeToString(h.Sum(nil)), i, nil
}
func checkPair(c Candidate) error {
	h, i, e := safeHash(c.Path)
	if e != nil || i.ModTime().Unix() != c.Modified || i.Size() != c.Bytes || time.Since(i.ModTime()) < 24*time.Hour {
		return denied
	}
	other, j, e := safeHash(c.Original)
	if e != nil || os.SameFile(i, j) {
		return denied
	}
	if src := sourceFor(c.Path); src != "" {
		if src != c.Original || !validBytecode(c.Path, j) {
			return denied
		}
	} else if h != other || time.Since(j.ModTime()) < 24*time.Hour {
		return denied
	}
	return nil
}
func pairAction(p string, trash bool) error {
	all, _ := snapshot()
	for _, a := range all {
		for index, c := range a.Pairs {
			if c.Path != p {
				continue
			}
			if e := checkPair(c); e != nil {
				return errors.New("Совпадение или исходный файл не подтверждены")
			}
			if !trash {
				scans.Lock()
				defer scans.Unlock()
				b := scans.results[a.Root]
				if b.Started != a.Started || index >= len(b.Pairs) || b.Pairs[index] != c {
					return denied
				}
				b.Pairs = append([]Candidate(nil), b.Pairs...)
				b.Pairs[index].Verified = true
				scans.results[a.Root] = b
				return nil
			}
			if !c.Verified || !under(p, homeDir) || activeFile(p) {
				return denied
			}
			store.Lock()
			defer store.Unlock()
			if protected(p) {
				return denied
			}
			if sourceFor(p) == "" && store.labels[p].Level != "temporary" {
				return errors.New("Для копии нужна метка «Временная» и подтверждение")
			}
			var e error
			if runtime.GOOS == "darwin" {
				e = exec.Command("/usr/bin/osascript", "-e", "on run argv", "-e", "tell application \"Finder\" to delete (POSIX file (item 1 of argv) as alias)", "-e", "end run", p).Run()
			} else {
				e = exec.Command("/usr/bin/gio", "trash", "--", p).Run()
			}
			if e != nil {
				return errors.New("Системная Корзина недоступна")
			}
			scans.Lock()
			delete(scans.results, a.Root)
			scans.Unlock()
			return nil
		}
	}
	return denied
}

func validBytecode(p string, src os.FileInfo) bool {
	f, e := os.OpenFile(p, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0)
	if e != nil {
		return false
	}
	defer f.Close()
	var b [16]byte
	if _, e = io.ReadFull(f, b[:]); e != nil {
		return false
	}
	return b[2] == 13 && b[3] == 10 && binary.LittleEndian.Uint32(b[4:]) == 0 && binary.LittleEndian.Uint32(b[8:]) == uint32(src.ModTime().Unix()) && binary.LittleEndian.Uint32(b[12:]) == uint32(src.Size())
}
func activeFile(p string) bool {
	if runtime.GOOS == "darwin" {
		b, e := exec.Command("/usr/sbin/lsof", "-t", p).Output()
		code, ok := e.(*exec.ExitError)
		return len(b) > 0 || !ok || code.ExitCode() != 1
	}
	list, e := filepath.Glob("/proc/[0-9]*/fd")
	if e != nil || len(list) == 0 {
		return true
	}
	for _, d := range list {
		files, _ := os.ReadDir(d)
		for _, f := range files {
			if target, _ := os.Readlink(filepath.Join(d, f.Name())); target == p {
				return true
			}
		}
	}
	return false
}
