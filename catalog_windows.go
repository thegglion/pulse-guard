package main

import (
	"bufio"
	"encoding/json"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strconv"
	"strings"
	"time"
	"unsafe"

	"github.com/pelletier/go-toml/v2"
	"golang.org/x/sys/windows"
)

type Chat struct {
	ID, Name, Root string
	Updated, Bytes int64
	Agents         int
	Archived       bool
}

type Source struct {
	Name, Path, Kind string
	Bytes            int64
	Enabled          bool
}

type Catalog struct {
	Chats           []Chat
	Roots           []string
	Servers, Skills []Source
	Issues          []string
}

// Use the system SQLite library. The read-only handle sees committed WAL
// updates without copying Codex's live database or bundling another engine.
var (
	catalogDLL   = windows.NewLazySystemDLL("winsqlite3.dll")
	catalogOpen  = catalogDLL.NewProc("sqlite3_open_v2")
	catalogClose = catalogDLL.NewProc("sqlite3_close")
	catalogExec  = catalogDLL.NewProc("sqlite3_exec")
	catalogRow   = windows.NewCallbackCDecl(func(rows *[][]string, count int32, values **byte, _ **byte) uintptr {
		if count < 1 || count > 8 || values == nil {
			return 1
		}
		row := make([]string, count)
		for i, value := range unsafe.Slice(values, count) {
			if value != nil {
				row[i] = windows.BytePtrToString(value)
			}
		}
		*rows = append(*rows, row)
		return 0
	})
)

func catalogQuery(db uintptr, query string) ([][]string, bool) {
	sql, err := windows.BytePtrFromString(query)
	if err != nil {
		return nil, false
	}
	var rows [][]string
	code, _, _ := catalogExec.Call(db, uintptr(unsafe.Pointer(sql)), catalogRow, uintptr(unsafe.Pointer(&rows)), 0)
	runtime.KeepAlive(sql)
	runtime.KeepAlive(&rows)
	return rows, code == 0
}

func readCatalogDB(path string, read func(uintptr) bool) bool {
	if catalogOpen.Find() != nil || catalogClose.Find() != nil || catalogExec.Find() != nil {
		return false
	}
	name, err := windows.BytePtrFromString(path)
	if err != nil {
		return false
	}
	const readOnly = 1 // SQLITE_OPEN_READONLY
	var db uintptr
	rc, _, _ := catalogOpen.Call(uintptr(unsafe.Pointer(name)), uintptr(unsafe.Pointer(&db)), readOnly, 0)
	runtime.KeepAlive(name)
	if db != 0 {
		defer catalogClose.Call(db)
	}
	return rc == 0 && db != 0 && read(db)
}

func catalogPath(s string) string {
	s = filepath.FromSlash(strings.TrimSpace(s))
	s = strings.TrimPrefix(s, `\\?\`)
	if !filepath.IsAbs(s) || len(filepath.VolumeName(s)) != 2 || strings.ContainsAny(s[2:], ":*?\"<>|\x00") {
		return ""
	}
	return filepath.Clean(s)
}

// Reject junctions and symlinks in every component, including an ancestor of
// a configured project. An ordinary-looking child can be a network directory.
func catalogLocalDir(dir string) bool {
	dir = catalogPath(dir)
	if dir == "" {
		return false
	}
	root, err := windows.UTF16PtrFromString(dir[:3])
	if err != nil {
		return false
	}
	switch windows.GetDriveType(root) {
	case windows.DRIVE_FIXED, windows.DRIVE_REMOVABLE, windows.DRIVE_RAMDISK:
	default:
		return false
	}
	current := dir[:3]
	for _, part := range strings.Split(dir[3:], `\`) {
		if strings.TrimRight(part, ". ") != part || !filepath.IsLocal(part) {
			return false
		}
		current = filepath.Join(current, part)
		p, err := windows.UTF16PtrFromString(current)
		if err != nil {
			return false
		}
		attr, err := windows.GetFileAttributes(p)
		if err != nil || attr&(windows.FILE_ATTRIBUTE_DIRECTORY|windows.FILE_ATTRIBUTE_REPARSE_POINT) != windows.FILE_ATTRIBUTE_DIRECTORY {
			return false
		}
	}
	return true
}

var catalogDateFolder = regexp.MustCompile(`^\d{4}-\d\d-\d\d$`)

func catalogProject(home, path string) bool {
	p := strings.ToLower(catalogPath(path))
	h := strings.ToLower(catalogPath(home))
	if len(p) <= 3 || h == "" || h == p || strings.HasPrefix(h, p+`\`) {
		return false
	}
	switch filepath.Base(p) {
	case "users", "desktop", "documents", "downloads", "pictures", "videos", "music", "onedrive",
		"projects", "chats", "codex", "chatgpt", "temp", "public", "worktrees":
		return false
	}
	if isCodexPrivate(home, p) || catalogDateFolder.MatchString(filepath.Base(p)) {
		return false
	}
	for _, part := range strings.Split(p[3:], `\`) {
		switch part {
		case ".codex", ".agents", "windows", "program files", "program files (x86)", "programdata", "$recycle.bin", "system volume information":
			return false
		}
	}
	if strings.HasPrefix(p+`\`, h+`\appdata\`) {
		return false
	}
	return catalogLocalDir(p)
}

type catalogConfig struct {
	MCP map[string]struct {
		Enabled *bool `toml:"enabled"`
	} `toml:"mcp_servers"`
	Projects map[string]struct {
		Trust string `toml:"trust_level"`
	} `toml:"projects"`
	Skills struct {
		Config []struct {
			Path    string `toml:"path"`
			Enabled *bool  `toml:"enabled"`
		} `toml:"config"`
	} `toml:"skills"`
}

// Do not return parse errors containing lines from a potentially private
// configuration. The typed decoder ignores server commands, args and env.
func (c *Catalog) config(base string, addRoot func(string)) map[string]bool {
	disabled := make(map[string]bool)
	path := filepath.Join(base, "config.toml")
	if !catalogSmallFile(path, 4<<20) {
		return disabled
	}
	data, err := os.ReadFile(path)
	var cfg catalogConfig
	if err != nil || toml.Unmarshal(data, &cfg) != nil {
		c.Issues = append(c.Issues, "Не удалось прочитать параметры MCP и навыков из config.toml.")
		return disabled
	}
	for name, server := range cfg.MCP {
		c.Servers = append(c.Servers, Source{Name: name, Kind: "MCP", Enabled: server.Enabled == nil || *server.Enabled})
	}
	for path, entry := range cfg.Projects {
		if entry.Trust == "trusted" {
			addRoot(path)
		}
	}
	for _, skill := range cfg.Skills.Config {
		if skill.Enabled != nil {
			disabled[strings.ToLower(catalogPath(skill.Path))] = !*skill.Enabled
		}
	}
	return disabled
}

func catalogSmallFile(path string, limit int64) bool {
	fi, err := os.Lstat(path)
	return err == nil && fi.Mode().IsRegular() && fi.Size() <= limit
}

func catalogJSONRoots(base string, addRoot func(string)) {
	path := filepath.Join(base, ".codex-global-state.json")
	if !catalogSmallFile(path, 16<<20) {
		return
	}
	var state struct {
		Projects map[string]struct {
			Paths []string `json:"rootPaths"`
		} `json:"local-projects"`
		WorkspaceRoots []string `json:"electron-saved-workspace-roots"`
	}
	data, err := os.ReadFile(path)
	if err != nil || json.Unmarshal(data, &state) != nil {
		return
	}
	for _, project := range state.Projects {
		for _, path := range project.Paths {
			addRoot(path)
		}
	}
	for _, path := range state.WorkspaceRoots {
		addRoot(path)
	}
}

// The state database version suffix can change independently of this app.
func catalogStateFile(base string) string {
	items, _ := os.ReadDir(base)
	best, path := -1, ""
	for _, item := range items {
		name := item.Name()
		if !item.Type().IsRegular() || !strings.HasPrefix(name, "state_") || !strings.HasSuffix(name, ".sqlite") {
			continue
		}
		version, err := strconv.Atoi(strings.TrimSuffix(strings.TrimPrefix(name, "state_"), ".sqlite"))
		if err == nil && version > best {
			best, path = version, filepath.Join(base, name)
		}
	}
	return path
}

func (c *Catalog) readThreads(base string, threads map[string]Chat, parents map[string]string, addRoot func(string)) bool {
	path := catalogStateFile(base)
	if path == "" {
		return false
	}
	return readCatalogDB(path, func(db uintptr) bool {
		// In this schema "title" commonly contains the entire user prompt.
		// Only read the distinct, explicitly named chat field.
		rows, ok := catalogQuery(db, "SELECT id, name, cwd, updated_at, archived FROM threads")
		if !ok {
			rows, ok = catalogQuery(db, "SELECT id, '', cwd, updated_at, archived FROM threads")
			if !ok {
				return false
			}
		}
		for _, row := range rows {
			id := strings.ToLower(row[0])
			updated, _ := strconv.ParseInt(row[3], 10, 64)
			root := catalogPath(row[2])
			threads[id] = Chat{ID: id, Name: strings.TrimSpace(row[1]), Root: root, Updated: updated, Archived: row[4] == "1"}
			addRoot(root)
		}
		edges, ok := catalogQuery(db, "SELECT parent_thread_id, child_thread_id FROM thread_spawn_edges")
		if !ok {
			c.Issues = append(c.Issues, "Связи с агентами недоступны. Их сессии могут отображаться отдельно.")
		}
		for _, row := range edges {
			parents[strings.ToLower(row[1])] = strings.ToLower(row[0])
		}
		roots, _ := catalogQuery(db, "SELECT path FROM project_roots")
		for _, row := range roots {
			addRoot(row[0])
		}
		return true
	})
}

func catalogSessionIndex(base string, threads map[string]Chat) {
	path := filepath.Join(base, "session_index.jsonl")
	if !catalogSmallFile(path, 16<<20) {
		return
	}
	f, err := os.Open(path)
	if err != nil {
		return
	}
	defer f.Close()
	s := bufio.NewScanner(f)
	for s.Scan() {
		var row struct {
			ID      string    `json:"id"`
			Name    string    `json:"thread_name"`
			Updated time.Time `json:"updated_at"`
		}
		if json.Unmarshal(s.Bytes(), &row) != nil || row.ID == "" {
			continue
		}
		id := strings.ToLower(row.ID)
		threads[id] = Chat{ID: id, Name: strings.TrimSpace(row.Name), Updated: row.Updated.Unix()}
	}
}

// Codex can split a rollout into multiple files. A suffix "_<guid>" denotes
// another segment. The first GUID is the stable chat identifier.
var catalogRollout = regexp.MustCompile(`(?i)^rollout-.*?-([0-9a-f]{8}(?:-[0-9a-f]{4}){3}-[0-9a-f]{12})(?:_[0-9a-f-]{36})?\.jsonl(?:\.zst)?$`)

func (c *Catalog) scanCatalogDir(dir string, visit func(string, fs.FileInfo)) {
	if !catalogLocalDir(dir) {
		return
	}
	incomplete := false
	_ = filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			incomplete = true
			return nil
		}
		if d.IsDir() {
			if d.Type()&os.ModeIrregular != 0 {
				return fs.SkipDir
			}
			return nil
		}
		if !d.Type().IsRegular() {
			return nil
		}
		if fi, err := d.Info(); err == nil {
			visit(path, fi)
		} else {
			incomplete = true
		}
		return nil
	})
	if incomplete {
		c.Issues = append(c.Issues, "Часть файлов в папке «"+filepath.Base(dir)+"» недоступна.")
	}
}

func (c *Catalog) rolloutSizes(base string, threads map[string]Chat) {
	for _, folder := range []string{"sessions", "archived_sessions"} {
		c.scanCatalogDir(filepath.Join(base, folder), func(_ string, fi fs.FileInfo) {
			parts := catalogRollout.FindStringSubmatch(fi.Name())
			if parts == nil {
				return
			}
			id := strings.ToLower(parts[1])
			t, ok := threads[id]
			if !ok {
				t = Chat{ID: id, Updated: fi.ModTime().Unix(), Archived: folder == "archived_sessions"}
			}
			t.Bytes += fi.Size()
			threads[id] = t
		})
	}
}

func catalogGroup(threads map[string]Chat, parents map[string]string) []Chat {
	groups := make(map[string]Chat)
	for id, thread := range threads {
		top := id
		seen := map[string]bool{}
		for parents[top] != "" {
			if _, found := threads[parents[top]]; !found {
				break
			}
			if seen[top] {
				// A damaged partnership must not hide data or loop forever.
				top = id
				break
			}
			seen[top] = true
			top = parents[top]
		}
		group, ok := groups[top]
		if !ok {
			group = threads[top]
			group.Bytes = 0
			if group.Name == "" {
				group.Name = "Чат " + top[:min(8, len(top))]
			}
		}
		group.Bytes += thread.Bytes
		group.Updated = max(group.Updated, thread.Updated)
		if top != id {
			group.Agents++
		}
		groups[top] = group
	}
	list := make([]Chat, 0, len(groups))
	for _, t := range groups {
		list = append(list, t)
	}
	sort.Slice(list, func(i, j int) bool {
		if list[i].Updated == list[j].Updated {
			return list[i].ID < list[j].ID
		}
		return list[i].Updated > list[j].Updated
	})
	return list
}

func loadCatalog(home string) Catalog {
	c := Catalog{Chats: []Chat{}, Roots: []string{}, Servers: []Source{}, Skills: []Source{}, Issues: []string{}}
	home = catalogPath(home)
	if home == "" {
		c.Issues = append(c.Issues, "Не удалось определить локальную папку пользователя.")
		return c
	}
	base := codexHome(home)
	seenRoots := make(map[string]bool)
	addRoot := func(path string) {
		path = catalogPath(path)
		key := strings.ToLower(path)
		if seenRoots[key] {
			return
		}
		seenRoots[key] = true
		if catalogProject(home, path) {
			c.Roots = append(c.Roots, path)
		}
	}
	var disabled map[string]bool
	if catalogLocalDir(base) {
		threads, parents := map[string]Chat{}, map[string]string{}
		if !c.readThreads(base, threads, parents, addRoot) {
			c.Issues = append(c.Issues, "База чатов недоступна. Использованы имена из индекса и размеры файлов без группировки агентов.")
			catalogSessionIndex(base, threads)
		}
		c.rolloutSizes(base, threads)
		c.Chats = catalogGroup(threads, parents)
		disabled = c.config(base, addRoot)
		catalogJSONRoots(base, addRoot)
	} else {
		if _, err := os.Stat(base); !os.IsNotExist(err) {
			c.Issues = append(c.Issues, "Локальная папка Codex недоступна.")
		}
	}
	sort.Strings(c.Roots)
	sort.Slice(c.Servers, func(i, j int) bool { return c.Servers[i].Name < c.Servers[j].Name })
	for _, src := range []struct{ dir, kind string }{
		{filepath.Join(base, "skills"), "Codex"},
		{filepath.Join(home, ".agents", "skills"), "Агент"},
		{filepath.Join(base, "plugins", "cache"), "Плагин"},
	} {
		c.scanCatalogDir(src.dir, func(path string, fi fs.FileInfo) {
			if !strings.EqualFold(fi.Name(), "SKILL.md") {
				return
			}
			folder := filepath.Dir(path)
			enabled := !disabled[strings.ToLower(path)] && !disabled[strings.ToLower(folder)]
			c.Skills = append(c.Skills, Source{Name: filepath.Base(folder), Path: folder, Kind: src.kind, Bytes: fi.Size(), Enabled: enabled})
		})
	}
	sort.Slice(c.Skills, func(i, j int) bool {
		a, b := c.Skills[i], c.Skills[j]
		if a.Name == b.Name {
			return a.Path < b.Path
		}
		return a.Name < b.Name
	})
	return c
}
