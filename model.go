package main

import (
	"fmt"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
	"time"
)

// Measurement fields are bytes and Unix seconds unless indicated otherwise.
type Proc struct {
	PID, Parent                                      int
	ID, Name, Label, Hint, Group, Kind, Root, Reason string
	RAM, WriteRate, ReadRate, Written, Peak          uint64
	CPU                                              float64
	Started                                          int64
	Launcher                                         bool
	activity                                         [3]string
	scriptName                                       string
}
type Group struct {
	Name, Kind, Root         string
	Count                    int
	RAM, WriteRate, ReadRate uint64
	CPU                      float64
}
type Point struct {
	At                               int64
	Used, Codex, MCP, Projects, Self uint64
}
type Frame struct {
	Point
	Total, Available uint64
	Groups           []Group
	Procs            []Proc
}
type Event struct {
	At                        int64
	Kind, Name, Group, Detail string
	PID                       int
	Bytes                     uint64
}
type Tag struct{ ID, Root, Label string }
type assignment struct{ kind, group, root, why string }

func lower(s string) string { return strings.ToLower(s) }
func base(p string) string {
	if p == "" {
		return ""
	}
	return filepath.Base(p)
}
func projectTitle(root string) string {
	n := base(root)
	parent := base(filepath.Dir(root))
	if _, err := time.Parse("2006-01-02", parent); err == nil {
		return n + " · " + parent
	}
	if strings.HasPrefix(lower(n), "new-chat") || strings.HasPrefix(lower(n), "new_chat") {
		return n + " · " + parent
	}
	return n
}
func inside(path, root string) bool {
	return path == root || strings.HasPrefix(path, root+string(filepath.Separator))
}
func identify(p RawProc) string                { return fmt.Sprintf("%d-%d", p.PID, p.Born) }
func groupKey(kind, root, group string) string { return kind + "\x00" + root + "\x00" + group }
func mcpName(p RawProc) string {
	h := lower(p.Hint)
	name := lower(p.Name)
	if name == "studiomcp.exe" || name == "robloxstudiomcp.exe" {
		return "Roblox_Studio"
	}
	if name == "node_repl.exe" {
		return "node_repl"
	}
	if name == "jcodemunch-mcp.exe" {
		return "jcodemunch"
	}
	if strings.Contains(name, "mcp") && strings.HasSuffix(name, ".exe") {
		return strings.TrimSuffix(p.Name, ".exe")
	}
	if h == "" {
		return ""
	}
	// A folder such as "mcp-examples" is not evidence that every script
	// in that folder runs a server. Recognized packages arrive as names.
	if filepath.IsAbs(h) {
		h = base(h)
	}
	for _, k := range []string{"playwright", "filesystem", "sequential-thinking", "brave-search", "puppeteer", "postgres", "jcodemunch", "github", "memory", "node_repl", "pdf", "context7", "firecrawl"} {
		if strings.Contains(h, k) && (strings.Contains(h, "mcp") || strings.Contains(h, "@modelcontextprotocol/") || k == "node_repl") {
			return k
		}
	}
	if strings.HasPrefix(h, "@modelcontextprotocol/server-") {
		return strings.TrimPrefix(h, "@modelcontextprotocol/server-")
	}
	if strings.Contains(h, "mcp") && !filepath.IsAbs(p.Hint) {
		return base(h)
	}
	return ""
}

type rootPair struct{ path, key string }

func matchProject(dirs []rootPair, path, reason string) (assignment, bool) {
	if !filepath.IsAbs(path) {
		return assignment{}, false
	}
	key := lower(filepath.Clean(strings.TrimPrefix(path, "\\\\?\\")))
	for _, r := range dirs {
		if inside(key, r.key) {
			return assignment{"project", projectTitle(r.path), r.path, reason}, true
		}
	}
	return assignment{}, false
}

// Private matching hints are never serialized to the live API.
func activityPaths(p RawProc, kind string) (out [3]string, name string) {
	if kind == "self" {
		return
	}
	if kind == "mcp" {
		p.Cwd = ""
	}
	for i, s := range []string{p.Hint, p.Exe, p.Cwd} {
		out[i] = lower(catalogPath(s))
	}
	if p.Hint != "" && base(p.Hint) == p.Hint {
		name = lower(p.Hint)
	}
	return
}

func categorize(raw RawSystem, roots []string, tags map[string]Tag, previous map[int]RawProc, peaks map[int]uint64, now time.Time, elapsed float64) Frame {
	f := Frame{Point: Point{At: now.Unix(), Used: raw.Total - raw.Available}, Total: raw.Total, Available: raw.Available}
	known := map[int]assignment{}
	byID := map[int]RawProc{}
	label := map[int]string{}
	dirs := make([]rootPair, 0, len(roots))
	for _, r := range roots {
		dirs = append(dirs, rootPair{r, lower(filepath.Clean(r))})
	}
	sort.Slice(dirs, func(i, j int) bool { return len(dirs[i].path) > len(dirs[j].path) })
	for _, p := range raw.Procs {
		byID[p.PID] = p
		name := lower(p.Name)
		if tag, ok := tags[identify(p)]; ok {
			label[p.PID] = tag.Label
			known[p.PID] = assignment{"project", projectTitle(tag.Root), tag.Root, "Метка пользователя"}
		} else if name == "pulse.exe" || name == "pulse-test.exe" || name == "pulse-next.exe" {
			known[p.PID] = assignment{"self", "Pulse", "", "Монитор"}
		} else if m := mcpName(p); m != "" {
			known[p.PID] = assignment{"mcp", m, "", "Пакет MCP"}
		} else if name == "codex.exe" || name == "codex-app-server.exe" || name == "codex-windows-sandbox.exe" || name == "codex-command-runner.exe" || name == "chatgpt.exe" {
			known[p.PID] = assignment{"codex", "Codex", "", "Приложение"}
		} else if a, ok := matchProject(dirs, p.Hint, "Путь скрипта"); ok {
			known[p.PID] = a
		} else if a, ok := matchProject(dirs, p.Exe, "Исполняемый файл"); ok {
			known[p.PID] = a
		}
	}
	parent := func(p RawProc) (RawProc, bool) {
		v, ok := byID[p.Parent]
		return v, ok && v.PID != p.PID && v.PID > 0 && v.Born > 0 && v.Born <= p.Born
	}
	// Attribute only dedicated launchers to MCP. A general shell, Python
	// runner or Node service can also start independent project processes.
	children := make(map[int]int)
	for _, p := range raw.Procs {
		if pp, ok := parent(p); ok && !strings.EqualFold(p.Name, "conhost.exe") {
			children[pp.PID]++
		}
	}
	for _, p := range raw.Procs {
		a := known[p.PID]
		if a.kind != "mcp" {
			continue
		}
		pp, ok := parent(p)
		if !ok || known[pp.PID].kind != "" || children[pp.PID] != 1 {
			continue
		}
		switch lower(pp.Name) {
		case "cmd.exe":
			// A standalone interactive cmd must not inherit its child's role.
			owner, valid := parent(pp)
			if !valid || (known[owner.PID].kind != "codex" && known[owner.PID].kind != "mcp") {
				continue
			}
		case "npx.exe", "npm.exe", "uvx.exe", "uv.exe":
		default:
			continue
		}
		known[pp.PID] = assignment{"mcp", a.group, "", "Обёртка MCP"}
	}
	// The MCP ancestry takes precedence over an inherited working directory.
	// Explicit script, executable and user assignments are already fixed.
	for _, p := range raw.Procs {
		if _, ok := known[p.PID]; ok {
			continue
		}
		cur := p
		for i := 0; i < 10; i++ {
			pp, ok := parent(cur)
			if !ok {
				break
			}
			if a, ok := known[pp.PID]; ok {
				if a.kind == "mcp" {
					known[p.PID] = assignment{"mcp", a.group, "", "Дочерний процесс MCP"}
				}
				break
			}
			cur = pp
		}
		if _, ok := known[p.PID]; ok {
			continue
		}
		if a, ok := matchProject(dirs, p.Cwd, "Рабочая папка"); ok {
			known[p.PID] = a
		}
	}
	buckets := map[string]*Group{}
	for _, p := range raw.Procs {
		if p.PID <= 0 {
			continue
		}
		a, ok := known[p.PID]
		if !ok {
			cur := p
			for i := 0; i < 12; i++ {
				pp, ok := parent(cur)
				if !ok {
					break
				}
				if origin, found := known[pp.PID]; found {
					if origin.kind != "self" || lower(p.Name) == "msedgewebview2.exe" {
						a = origin
						a.why = fmt.Sprint("По родителю PID ", pp.PID)
					}
					break
				}
				cur = pp
			}
		}
		if a.kind == "" {
			a = assignment{"other", p.Name, "", "Приложение Windows"}
		}
		hint := base(p.Hint)
		if strings.HasPrefix(p.Hint, "@") {
			hint = p.Hint
		}
		if hint == "" {
			hint = p.Name
		}
		item := Proc{PID: p.PID, Parent: p.Parent, ID: identify(p), Name: p.Name, Hint: hint, Label: label[p.PID], RAM: p.RAM, Peak: p.RAM, Written: p.Write, Group: a.group, Kind: a.kind, Root: a.root, Reason: a.why}
		item.Launcher = p.Launcher
		item.activity, item.scriptName = activityPaths(p, a.kind)
		if p.Born > 116444736000000000 {
			item.Started = p.Born/10000000 - 11644473600
		}
		if prev, ok := previous[p.PID]; ok && prev.Born == p.Born && elapsed > 0 {
			if p.Read >= prev.Read {
				item.ReadRate = uint64(float64(p.Read-prev.Read) / elapsed)
			}
			if p.Write >= prev.Write {
				item.WriteRate = uint64(float64(p.Write-prev.Write) / elapsed)
			}
			if p.CPU >= prev.CPU {
				item.CPU = min(100, float64(p.CPU-prev.CPU)/100000/elapsed/float64(runtime.NumCPU()))
			}
			item.Peak = max(item.RAM, peaks[p.PID])
		}
		f.Procs = append(f.Procs, item)
		key := groupKey(a.kind, a.root, a.group)
		g := buckets[key]
		if g == nil {
			g = &Group{Name: a.group, Kind: a.kind, Root: a.root}
			buckets[key] = g
		}
		g.RAM += p.RAM
		g.Count++
		g.WriteRate += item.WriteRate
		g.ReadRate += item.ReadRate
		g.CPU += item.CPU
		switch a.kind {
		case "mcp":
			f.MCP += p.RAM
		case "project":
			f.Projects += p.RAM
		case "codex":
			f.Codex += p.RAM
		case "self":
			f.Self += p.RAM
		}
	}
	for _, g := range buckets {
		f.Groups = append(f.Groups, *g)
	}
	sort.Slice(f.Groups, func(i, j int) bool { return f.Groups[i].RAM > f.Groups[j].RAM })
	sort.Slice(f.Procs, func(i, j int) bool { return f.Procs[i].RAM > f.Procs[j].RAM })
	return f
}
