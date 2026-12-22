package main

import (
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/windows"
)

type Space struct {
	Name, Path, Kind                               string
	Owner                                          string
	Bytes, Cache, Data, Logs, Deps, Files, Updated int64
	Top                                            []BigFile
	Folders, Caches                                []BigFile
	cacheChecks                                    []string
	Similar                                        []similarPair `json:",omitempty"`
	Skipped                                        int
}

type BigFile struct {
	Blocked        string
	Path, Kind     string
	Bytes, Updated int64
	Links          uint32
}

func safeInventory(src []Space, storage string) []Space {
	rows := append([]Space(nil), src...)
	for i, s := range rows {
		rows[i].Top = append([]BigFile(nil), s.Top...)
		for j, t := range s.Top {
			rows[i].Top[j].Blocked = blocked(s, t.Path, storage)
		}
		rows[i].Caches = nil
		for _, t := range s.Caches {
			if blocked(s, t.Path, storage) == "" {
				rows[i].Caches = append(rows[i].Caches, t)
			}
		}
	}
	return rows
}

func diskReparse(info os.FileInfo) bool {
	a, ok := info.Sys().(*syscall.Win32FileAttributeData)
	return !ok || a.FileAttributes&windows.FILE_ATTRIBUTE_REPARSE_POINT != 0
}

// The catalog checks every ancestor and rejects network drives and junctions.
// Do not accept device aliases as distinct roots for disk totals or watchers.
func diskLocalDir(path string) bool {
	return len(path) > 3 && path == catalogPath(path) && catalogLocalDir(path)
}

func diskProjectAllowed(path, home string) bool {
	p, h := lower(path), lower(home)
	if len(p) <= 3 || inside(h, p) || catalogPath(path) != path {
		return false
	}
	switch strings.SplitN(p[3:], `\`, 2)[0] {
	case "windows", "program files", "program files (x86)", "programdata", "system volume information", "$recycle.bin":
		return false
	case "users":
		if !inside(p, h) {
			return false
		}
	}
	switch filepath.Base(p) {
	case "codex", "chats", "projects", "documents", "desktop", "downloads", "users", "public", "worktrees", "onedrive":
		return false
	}
	for _, root := range []string{"Music", "Videos", "Pictures",
		"AppData", `AppData\Local`, `AppData\LocalLow`, `AppData\Roaming`, `AppData\Local\Packages`, `AppData\Local\Temp`,
		".cache"} {
		if p == h+`\`+lower(root) {
			return false
		}
	}
	if isCodexPrivate(home, p) {
		return false
	}
	return !inside(p, h+`\.cache\codex-runtimes`)
}

type diskPlan struct {
	Space
	class string
}

func diskPlans(home string, roots []string) ([]diskPlan, map[string]bool) {
	return diskPlansFor(home, roots, diskLocalDir)
}

func diskPlansFor(home string, roots []string, localDir func(string) bool) ([]diskPlan, map[string]bool) {
	var plans []diskPlan
	seen := map[string]bool{}
	add := func(path, name, kind, class string) {
		key := lower(path)
		if !seen[key] && localDir(path) {
			plans = append(plans, diskPlan{Space{Name: name, Path: path, Kind: kind}, class})
			seen[key] = true
		}
	}
	// Only enumerate directories under known data locations, never the drive
	// or the user's home. An unusually large directory still has a finite cost.
	subdirs := func(path string, visit func(string)) {
		if !localDir(path) {
			return
		}
		f, err := os.Open(path)
		if err != nil {
			return
		}
		defer f.Close()
		infos, _ := f.Readdir(2048)
		for _, fi := range infos {
			if fi.IsDir() && !diskReparse(fi) {
				visit(fi.Name())
			}
		}
	}
	codex := codexHome(home)
	add(codex, "Codex · базы и прочие файлы", "codex", "")
	subdirs(codex, func(name string) {
		switch lower(name) {
		case "sessions", "archived_sessions", "attachments", "backups", "browser", "cache", "generated_images",
			"memories", "memories_v2", "plugins", "skills", "sqlite", "tmp", "vendor_imports", "visualizations", "worktrees":
			class := diskFolder(name)
			if name == "plugins" {
				class = "deps"
			} // plugins/cache contains installed code.
			add(filepath.Join(codex, name), name, "codex", class)
		}
	})
	add(filepath.Join(home, `.cache\codex-runtimes`), "codex-runtimes", "codex", "deps")

	// Packaged Codex virtualizes AppData. Count the package's LocalCache
	// once, never both the redirected path and its ordinary AppData alias.
	packages := filepath.Join(home, `AppData\Local\Packages`)
	var aliases []string
	subdirs(packages, func(pkg string) {
		if !strings.HasPrefix(lower(pkg), "openai.codex_") {
			return
		}
		cache := filepath.Join(packages, pkg, "LocalCache")
		add(cache, "Codex Desktop · прочее", "desktop", "")
		for _, region := range []string{"Local", "LocalLow", "Roaming"} {
			arr := filepath.Join(cache, region)
			subdirs(arr, func(app string) {
				add(filepath.Join(arr, app), region+" · "+app, "desktop", diskFolder(app))
				aliases = append(aliases, lower(filepath.Join(home, "AppData", region, app)))
			})
		}
		profile := filepath.Join(cache, `Roaming\Codex\web\Codex\Default`)
		for _, part := range []string{"Cache", "Code Cache", "GPUCache", "IndexedDB", "Local Storage", "Service Worker", "Partitions"} {
			add(filepath.Join(profile, part), "Codex Desktop · "+part, "desktop", diskFolder(part))
		}
	})
	for _, loc := range personal.Locations {
		add(loc.Path, base(loc.Path), "external", "")
	}
	if sharedRoot != "" {
		add(sharedRoot, "Общая папка", "external", "")
	}
	for _, raw := range roots {
		path := filepath.Clean(raw)
		if inShare(path) || strings.EqualFold(path, sharedRoot) || externalLocation(path) || !diskProjectAllowed(path, home) {
			continue
		}
		// A short DOS alias could otherwise bypass the path comparison.
		if strings.Contains(path, "~") && !canonicalMark(path) {
			continue
		}
		key := lower(path)
		duplicate := false
		for _, alias := range aliases {
			if inside(key, alias) {
				duplicate = true
				break
			}
		}
		if !duplicate {
			add(path, projectTitle(path), "project", "")
		}
	}
	for _, root := range roots {
		if dir := workspaceBase(root); dir != "" && !inside(lower(home), lower(dir)) && !externalLocation(dir) && !inShare(dir) {
			add(dir, "Codex · остальные файлы на "+filepath.VolumeName(dir), "external", "")
		}
	}
	for i := range plans {
		s := &plans[i].Space
		if loc := location(s.Path); loc.Path != "" {
			s.Owner = loc.Owner
			s.Kind = "external"
		}
	}
	return plans, seen
}

// Each file has one category. A dependency's package.json, for instance,
// belongs to dependencies and is not included in the data subtotal.
func diskFolder(name string) string {
	switch lower(name) {
	case "node_modules", ".venv", "venv", "site-packages", ".pnpm", "vendor", ".yarn":
		return "deps"
	case "cache", ".cache", "__pycache__", "code cache", "gpucache", "cachestorage", "shadercache",
		"grshadercache", "gpupersistentcache", "dawngraphitecache", "dawnwebgpucache", "component_crx_cache",
		"extensions_crx_cache", "storage-cache", ".pytest_cache", ".ruff_cache", ".mypy_cache", "npm-cache":
		return "cache"
	case "log", "logs":
		return "logs"
	case "indexeddb", "local storage", "session storage", "leveldb":
		return "data"
	}
	return ""
}

func diskFile(name string) string {
	n := lower(name)
	if strings.HasPrefix(n, "models_cache.") && strings.HasSuffix(n, ".json") {
		return "cache"
	}
	rollout := strings.HasPrefix(n, "rollout-") && (strings.HasSuffix(n, ".jsonl") || strings.HasSuffix(n, ".jsonl.zst"))
	if rollout || strings.Contains(n, ".log.") {
		return "logs"
	}
	for _, suffix := range []string{"-shm", "-wal", "-journal"} {
		n = strings.TrimSuffix(n, suffix)
	}
	switch filepath.Ext(n) {
	case ".log", ".etl":
		return "logs"
	case ".sqlite", ".sqlite3", ".db", ".db3", ".duckdb", ".wal", ".ldb", ".json", ".jsonl", ".ndjson",
		".csv", ".tsv", ".parquet", ".feather", ".arrow", ".pkl", ".h5", ".npy", ".npz":
		return "data"
	case ".cache", ".pyc":
		return "cache"
	}
	return "other"
}

func (s *Space) account(dir, class string, fi os.FileInfo) {
	if class == "" {
		class = diskFile(fi.Name())
	}
	n, updated := fi.Size(), fi.ModTime().Unix()
	s.Bytes += n
	s.Files++
	s.Updated = max(s.Updated, updated)
	switch class {
	case "cache":
		s.Cache += n
	case "data":
		s.Data += n
	case "deps":
		s.Deps += n
	case "logs":
		s.Logs += n
	}
	const limit = 10
	if len(s.Top) == limit && s.Top[limit-1].Bytes >= n {
		return
	}
	if len(s.Top) < limit {
		s.Top = append(s.Top, BigFile{})
	}
	i := len(s.Top) - 1
	for i > 0 && s.Top[i-1].Bytes < n {
		s.Top[i] = s.Top[i-1]
		i--
	}
	s.Top[i] = BigFile{Path: filepath.Join(dir, fi.Name()), Kind: class, Bytes: n, Updated: updated}
}

// Readdir supplies size, attributes and modification time on Windows.
// No file contents, per-file opens, or full directory listings are needed.
type diskWalk struct {
	roots     map[string]bool
	matches   map[fileSignature]string
	remaining int
	deadline  time.Time
}

func (w *diskWalk) visit(s *Space, dir, class string, depth int) {
	if depth > 64 || w.remaining <= 0 || time.Now().After(w.deadline) {
		s.Skipped++
		return
	}
	f, err := os.Open(dir)
	if err != nil {
		s.Skipped++
		return
	}
	defer f.Close()
	for {
		infos, err := f.Readdir(256)
		for _, fi := range infos {
			if w.remaining <= 0 {
				s.Skipped++
				return
			}
			w.remaining--
			if diskReparse(fi) {
				s.Skipped++
				continue
			}
			if fi.IsDir() {
				child := filepath.Join(dir, fi.Name())
				if w.roots[lower(child)] {
					continue
				}
				next := class
				if next == "" {
					next = diskFolder(fi.Name())
				}
				if next == "cache" && strings.EqualFold(fi.Name(), "cache") && location(s.Path).CacheAsData {
					next = "data"
				}
				if class == "" && disposableName(fi.Name()) && len(s.cacheChecks) < 128 &&
					reviewable(*s) {
					s.cacheChecks = append(s.cacheChecks, child)
				}
				start, missed := s.Bytes, s.Skipped
				w.visit(s, child, next, depth+1)
				if depth == 0 || (next == "cache" && class != "cache" && s.Skipped == missed) {
					entry := BigFile{Path: child, Kind: next, Bytes: s.Bytes - start, Updated: fi.ModTime().Unix()}
					if depth == 0 {
						s.Folders = largestDirs(s.Folders, entry)
					}
					if next == "cache" && class != "cache" && s.Skipped == missed {
						s.Caches = largestDirs(s.Caches, entry)
					}
				}
			} else if fi.Mode().IsRegular() {
				s.account(dir, class, fi)
				if class == "" && s.Kind == "project" {
					w.matchFiles(s, dir, fi)
				}
			}
		}
		if err != nil {
			if err != io.EOF {
				s.Skipped++
			}
			return
		}
		if time.Now().After(w.deadline) {
			s.Skipped++
			return
		}
	}
}

func scanDisk(home string, roots []string, progress func(int, int, string)) []Space {
	return scanDiskStreaming(home, roots, progress, nil)
}

func sortSpaces(out []Space) {
	sort.Slice(out, func(i, j int) bool {
		if out[i].Bytes == out[j].Bytes {
			return out[i].Path < out[j].Path
		}
		return out[i].Bytes > out[j].Bytes
	})
}

// Publish completed rows independently of the final result. A cold scan of
// project dependencies on a mechanical drive can take several minutes.
func scanDiskStreaming(home string, roots []string, progress func(int, int, string), publish func([]Space)) []Space {
	home = filepath.Clean(home)
	if !diskLocalDir(home) {
		return nil
	}
	plans, all := diskPlans(home, roots)
	w := diskWalk{roots: all, deadline: time.Now().Add(12 * time.Minute)}
	budget := 4_000_000
	out := make([]Space, 0, len(plans))
	nextUpdate := time.Now().Add(3 * time.Second)
	for i, plan := range plans {
		if progress != nil {
			progress(i, len(plans), plan.Name)
		}
		allow := min(budget, 500_000)
		if plan.Kind == "external" {
			allow = min(budget, 2_000_000)
		}
		w.remaining = allow
		w.matches = nil
		if diskLocalDir(plan.Path) {
			w.visit(&plan.Space, plan.Path, plan.class, 0)
		} else {
			plan.Skipped++
		}
		budget -= allow - w.remaining
		for k, item := range plan.Top {
			if item.Bytes >= 32<<20 {
				plan.Top[k].Links = linkCount(item.Path)
			}
		}
		if plan.class == "cache" && plan.Bytes > 0 && plan.Skipped == 0 {
			plan.Caches = []BigFile{{Path: plan.Path, Bytes: plan.Bytes, Kind: "cache", Updated: plan.Updated}}
		}
		if plan.Files > 0 || plan.Skipped > 0 || plan.Kind == "project" {
			out = append(out, plan.Space)
		}
		if publish != nil && len(out) > 0 && (time.Now().After(nextUpdate) ||
			plan.Kind == "external" || i+1 < len(plans) && plans[i+1].Kind != plan.Kind) {
			snapshot := append([]Space(nil), out...)
			sortSpaces(snapshot)
			publish(snapshot)
			nextUpdate = time.Now().Add(3 * time.Second)
		}
	}
	if progress != nil {
		progress(len(plans), len(plans), "")
	}
	sortSpaces(out)
	return out
}
