package main

import (
	"encoding/json"
	"errors"
	"flag"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

// GuardStatus is process-based, not a count of connections. Bytes adds each
// stopped process's last sample of private resident bytes, not net freed RAM.
type GuardStatus struct {
	Enabled, Available                       bool
	Watched, Pending, Stopped, Failed, Grace int
	Bytes                                    uint64
	Error                                    string
}

const guardGrace = 2 * time.Minute

type guardMode uint8

const (
	directServer guardMode = iota
	legacyServer
	legacyWrapper
)

type guardClient interface {
	exited() bool
	release()
}
type clientHandle windows.Handle

func (h clientHandle) exited() bool {
	wait, err := windows.WaitForSingleObject(windows.Handle(h), 0)
	return err == nil && wait == windows.WAIT_OBJECT_0
}
func (h clientHandle) release() { windows.CloseHandle(windows.Handle(h)) }

type guardWatch struct {
	owner            guardClient
	clientPID        int
	parent           int
	hint             string
	mode             guardMode
	since, last      time.Time
	read, write, cpu uint64
	attempted        bool
}

type mcpGuard struct {
	mu       sync.Mutex
	state    GuardStatus
	settings string
	paths    guardPaths
	watching map[procIdentity]*guardWatch
	inspect  func(RawProc, guardMode) bool
	attach   func(RawProc) guardClient
	stop     func(RawProc, *guardWatch) (uint64, error)
}

type guardPaths struct {
	node, cmd, codex, runtime, cache string
	ids                              map[string]string
}

const guardPrefix = "@modelcontextprotocol/server-"

var guardHash = regexp.MustCompile("^[0-9a-f]{16}$")

func guardProduction() bool {
	exe, err := os.Executable()
	return err == nil && strings.EqualFold(base(exe), "Pulse.exe") && os.Getenv("PULSE_TEST_DIR") == "" && flag.Lookup("test.v") == nil
}

// Use the four stdio-only package paths registered by Pulse's local setup.
// Playwright can also run as an HTTP server or own a browser, so skip it.
func loadGuardPaths(dir string) (guardPaths, bool) {
	local, err := os.UserCacheDir()
	system, sysErr := windows.GetSystemDirectory()
	program := os.Getenv("ProgramFiles")
	if err != nil || sysErr != nil || !filepath.IsAbs(local) || !filepath.IsAbs(program) {
		return guardPaths{}, false
	}
	p := guardPaths{
		node:    filepath.Join(program, "nodejs", "node.exe"),
		cmd:     filepath.Join(system, "cmd.exe"),
		codex:   filepath.Join(local, "OpenAI", "Codex", "bin"),
		runtime: filepath.Join(filepath.Dir(dir), "PulseMcpRuntime", "v1"),
		cache:   filepath.Join(local, "npm-cache", "_npx"), ids: map[string]string{},
	}
	var registry map[string]struct{ Cache string }
	b, e := os.ReadFile(filepath.Join(p.runtime, "restore-launchers.json"))
	if e != nil || json.Unmarshal(b, &registry) != nil {
		return guardPaths{}, false
	}
	for _, name := range []string{"filesystem", "github", "memory", "sequential-thinking"} {
		if id := registry[name].Cache; guardHash.MatchString(id) {
			p.ids[guardPrefix+name] = id
		}
	}
	return p, len(p.ids) > 0
}

func newMCPGuard(dir string) *mcpGuard {
	g := &mcpGuard{
		settings: filepath.Join(dir, "mcp-guard.json"),
		state:    GuardStatus{Grace: int(guardGrace / time.Second)},
		watching: map[procIdentity]*guardWatch{},
	}
	if !guardProduction() {
		return g
	}
	g.paths, g.state.Available = loadGuardPaths(dir)
	if !g.state.Available {
		// Monitoring works independently of the optional local termination rules.
		return g
	}
	g.state.Enabled = true
	var enabled bool
	if data, err := os.ReadFile(g.settings); !os.IsNotExist(err) {
		if err != nil || json.Unmarshal(data, &enabled) != nil {
			g.state.Error = "Проверьте настройку автоочистки MCP"
		}
		g.state.Enabled = enabled
	}
	g.inspect = g.paths.inspect
	g.attach = attachClient
	g.stop = g.paths.stop
	return g
}

func (g *mcpGuard) status() GuardStatus {
	if g == nil {
		return GuardStatus{}
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.state
}

func (g *mcpGuard) setEnabled(enable bool) error {
	g.mu.Lock()
	defer g.mu.Unlock()
	if !g.state.Available {
		return errors.New("Автоочистка MCP здесь недоступна")
	}
	if atomicFile(g.settings, enable) != nil {
		return errors.New("Не удалось сохранить настройку MCP")
	}
	g.state.Enabled = enable
	g.state.Error = ""
	if !enable {
		for id, w := range g.watching {
			w.owner.release()
			delete(g.watching, id)
		}
		g.state.Watched = 0
		g.state.Pending = 0
	}
	return nil
}

// Validate a fresh kernel handle before reading a restricted command line or
// acting. The same handle is retained throughout a final check and stop.
func guardOpen(p RawProc, rights uint32) windows.Handle {
	if p.PID <= 0 || p.Born <= 0 || p.PID == os.Getpid() {
		return 0
	}
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION|windows.SYNCHRONIZE|rights, false, uint32(p.PID))
	if err != nil {
		return 0
	}
	valid := false
	defer func() {
		if !valid {
			windows.CloseHandle(h)
		}
	}()
	if !sameProcessBirth(h, p.Born) {
		return 0
	}
	var cur, target uint32
	if windows.ProcessIdToSessionId(uint32(os.Getpid()), &cur) != nil || windows.ProcessIdToSessionId(uint32(p.PID), &target) != nil || cur != target {
		return 0
	}
	current, err := windows.GetCurrentProcessToken().GetTokenUser()
	var token windows.Token
	if err != nil || windows.OpenProcessToken(h, windows.TOKEN_QUERY, &token) != nil {
		return 0
	}
	defer token.Close()
	user, err := token.GetTokenUser()
	if err != nil || !current.User.Sid.Equals(user.User.Sid) {
		return 0
	}
	var image [1024]uint16
	n := uint32(len(image))
	if windows.QueryFullProcessImageName(h, 0, &image[0], &n) != nil || !strings.EqualFold(windows.UTF16ToString(image[:n]), p.Exe) {
		return 0
	}
	if wait, e := windows.WaitForSingleObject(h, 0); e != nil || wait != uint32(windows.WAIT_TIMEOUT) {
		return 0
	}
	valid = true
	return h
}

func attachClient(c RawProc) guardClient {
	h := guardOpen(c, 0)
	if h == 0 {
		return nil
	}
	return clientHandle(h)
}

// Match the complete launch shape, including which runtime directory it
// belongs to. No arbitrary flags, eval, port, shell or additional scripts.
func (paths guardPaths) match(p RawProc, mode guardMode, args []string) bool {
	id, ok := paths.ids[p.Hint]
	if !ok || p.Launcher != (mode == legacyWrapper) || !strings.EqualFold(p.Exe, paths.node) {
		return false
	}
	if mode == legacyWrapper {
		npx := filepath.Join(filepath.Dir(paths.node), "node_modules", "npm", "bin", "npx-cli.js")
		if len(args) < 3 || !strings.EqualFold(filepath.Clean(args[0]), npx) || (args[1] != "-y" && args[1] != "--yes") || args[2] != p.Hint {
			return false
		}
		args = args[3:]
	} else {
		root := paths.runtime
		if mode == legacyServer {
			root = paths.cache
		} else if mode != directServer {
			return false
		}
		if mode == directServer && p.Hint == guardPrefix+"memory" {
			if len(args) == 0 || !strings.EqualFold(args[0], "--env-file="+filepath.Join(root, id, "memory-default.txt")) {
				return false
			}
			args = args[1:]
		}
		script := filepath.Join(root, id, "node_modules", p.Hint, "dist", "index.js")
		if len(args) == 0 || !strings.EqualFold(filepath.Clean(args[0]), script) {
			return false
		}
		args = args[1:]
	}
	if p.Hint != guardPrefix+"filesystem" {
		return len(args) == 0
	}
	for _, dir := range args {
		if !filepath.IsAbs(dir) || len(filepath.VolumeName(dir)) != 2 {
			return false
		}
	}
	return len(args) > 0
}

func (paths guardPaths) verify(h windows.Handle, p RawProc, mode guardMode) bool {
	// NtQueryInformationProcess requires pointer-aligned storage.
	var buf [1024]uint64
	defer clear(buf[:])
	var n uint32
	if windows.NtQueryInformationProcess(h, windows.ProcessCommandLineInformation, unsafe.Pointer(&buf[0]), uint32(unsafe.Sizeof(buf)), &n) != nil || n < uint32(unsafe.Sizeof(windows.NTUnicodeString{})) || n > uint32(unsafe.Sizeof(buf)) {
		return false
	}
	cmd := (*windows.NTUnicodeString)(unsafe.Pointer(&buf[0]))
	args, err := windows.DecomposeCommandLine(cmd.String())
	return err == nil && len(args) >= 2 && paths.match(p, mode, args[1:])
}
func (paths guardPaths) inspect(p RawProc, mode guardMode) bool {
	h := guardOpen(p, 0)
	if h == 0 {
		return false
	}
	defer windows.CloseHandle(h)
	return paths.verify(h, p, mode)
}

func (paths guardPaths) isClient(p RawProc) bool {
	dir := filepath.Dir(p.Exe)
	return strings.EqualFold(base(p.Exe), "codex.exe") && guardHash.MatchString(base(dir)) && strings.EqualFold(filepath.Dir(dir), paths.codex)
}

func guardID(p RawProc) procIdentity { return procIdentity{p.PID, p.Born} }

func (g *mcpGuard) arm(p, client RawProc, mode guardMode) {
	key := guardID(p)
	if _, ok := g.watching[key]; ok {
		return
	}
	if owner := g.attach(client); owner != nil {
		g.watching[key] = &guardWatch{owner: owner, clientPID: client.PID, parent: p.Parent, hint: p.Hint, mode: mode}
	}
}

// Admission is only possible while the original client is alive. Never infer
// ownership from a name, a count of duplicates or a missing parent alone.
func (g *mcpGuard) discover(byPID map[int]RawProc, p RawProc) {
	if p.Launcher || p.Born <= 0 || g.paths.ids[p.Hint] == "" || !strings.EqualFold(p.Exe, g.paths.node) {
		return
	}
	if _, ok := g.watching[guardID(p)]; ok {
		return
	}
	parent := func(child RawProc) RawProc {
		v := byPID[child.Parent]
		if v.PID <= 0 || v.Born <= 0 || v.Born >= child.Born {
			return RawProc{}
		}
		return v
	}
	direct := parent(p)
	if g.paths.isClient(direct) {
		if g.inspect(p, directServer) {
			g.arm(p, direct, directServer)
		}
		return
	}
	if !strings.EqualFold(direct.Exe, g.paths.cmd) {
		return
	}
	wrapper := parent(direct)
	shell := parent(wrapper)
	client := parent(shell)
	if !wrapper.Launcher || wrapper.Hint != p.Hint || !strings.EqualFold(shell.Exe, g.paths.cmd) || !g.paths.isClient(client) {
		return
	}
	if !g.inspect(p, legacyServer) || !g.inspect(wrapper, legacyWrapper) {
		return
	}
	g.arm(p, client, legacyServer)
	g.arm(wrapper, client, legacyWrapper)
}

func (w *guardWatch) same(p RawProc) bool {
	return w.parent == p.Parent && w.hint == p.Hint && (w.mode == legacyWrapper) == p.Launcher
}
func (w *guardWatch) quiet(p RawProc) bool {
	return p.Read == w.read && p.Write == w.write && p.CPU >= w.cpu && p.CPU-w.cpu <= 500000 // at most 50 ms CPU per sample
}

func (g *mcpGuard) step(raw RawSystem, now time.Time) []Event {
	if g == nil {
		return nil
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if !g.state.Enabled || !g.state.Available {
		return nil
	}
	byPID := make(map[int]RawProc, len(raw.Procs))
	children := make(map[int]bool, len(raw.Procs))
	for _, p := range raw.Procs {
		byPID[p.PID] = p
		children[p.Parent] = true
	}
	for _, p := range raw.Procs {
		g.discover(byPID, p)
	}
	g.state.Pending = 0
	var events []Event
	for key, w := range g.watching {
		p, present := byPID[key.pid]
		if !present || key != guardID(p) || !w.same(p) || !strings.EqualFold(p.Exe, g.paths.node) {
			w.owner.release()
			delete(g.watching, key)
			continue
		}
		if w.attempted {
			continue
		}
		gap := now.Sub(w.last)
		quiet := w.quiet(p)
		w.read, w.write, w.cpu, w.last = p.Read, p.Write, p.CPU, now
		_, clientPresent := byPID[w.clientPID]
		if clientPresent || children[p.PID] || !quiet || gap <= 0 || gap > 10*time.Second || !w.owner.exited() {
			w.since = time.Time{}
			continue
		}
		if w.since.IsZero() {
			w.since = now
		}
		if now.Sub(w.since) < guardGrace || len(events) >= 2 {
			g.state.Pending++
			continue
		}
		w.attempted = true
		e := Event{Kind: "guard", At: now.Unix(), Name: base(p.Hint), PID: p.PID, Group: "MCP"}
		if p.Launcher {
			e.Name = "npx · " + e.Name
		}
		bytes, err := g.stop(p, w)
		if err == nil {
			g.state.Stopped++
			g.state.Bytes += bytes
			e.Bytes = bytes
			e.Detail = "Завершён после выхода Codex и двух минут бездействия"
		} else {
			g.state.Failed++
			e.Detail = "Не удалось подтвердить безопасное завершение. Повторных попыток не будет"
		}
		events = append(events, e)
	}
	g.state.Watched = len(g.watching)
	return events
}

var errGuardCheck = errors.New("Условия безопасного завершения MCP не подтверждены")

// Revalidate using a new process snapshot, a signaled original client handle
// and a handle bound to the exact target. Neither shells nor descendants are
// terminated. Failure of any check abandons this target permanently.
func (paths guardPaths) stop(p RawProc, w *guardWatch) (uint64, error) {
	if !guardProduction() || !w.owner.exited() {
		return 0, errGuardCheck
	}
	h := guardOpen(p, windows.PROCESS_TERMINATE)
	if h == 0 {
		return 0, errGuardCheck
	}
	defer windows.CloseHandle(h)
	if !paths.verify(h, p, w.mode) {
		return 0, errGuardCheck
	}
	fresh, err := sampleWindows()
	if err != nil {
		return 0, errGuardCheck
	}
	var target RawProc
	for _, q := range fresh.Procs {
		if q.PID == w.clientPID || q.Parent == p.PID {
			return 0, errGuardCheck
		}
		if guardID(q) == guardID(p) {
			target = q
		}
	}
	if target.PID == 0 || !w.same(target) || !w.quiet(target) || !w.owner.exited() {
		return 0, errGuardCheck
	}
	if windows.TerminateProcess(h, 1) != nil {
		return 0, errGuardCheck
	}
	if wait, e := windows.WaitForSingleObject(h, 150); e != nil || wait != windows.WAIT_OBJECT_0 {
		return 0, errGuardCheck
	}
	return target.RAM, nil
}
