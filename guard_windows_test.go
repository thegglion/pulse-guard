package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

type fakeGuardOwner struct {
	gone   bool
	closed int
}

func (c *fakeGuardOwner) exited() bool { return c.gone }
func (c *fakeGuardOwner) release()     { c.closed++ }

type guardTest struct {
	g                                           *mcpGuard
	owner                                       *fakeGuardOwner
	client, server, wrapper, shell, interpreter RawProc
	now                                         time.Time
	stopped                                     []int
}

func guardFixture(t *testing.T) *guardTest {
	t.Helper()
	v := &guardTest{owner: &fakeGuardOwner{}, now: time.Unix(1_750_000_000, 0)}
	g := newMCPGuard(t.TempDir())
	if g.status().Available || guardProduction() {
		t.Fatal("native stop must be disabled in tests")
	}
	g.paths = guardPaths{node: "C:/programs/node.exe", cmd: "C:/windows/cmd.exe", codex: filepath.Clean("C:/codex/bin"), runtime: "C:/runtime", cache: "C:/cache", ids: map[string]string{guardPrefix + "github": "1234567890abcdef"}}
	g.inspect = func(p RawProc, _ guardMode) bool { return p.Exe == g.paths.node }
	g.attach = func(p RawProc) guardClient { return v.owner }
	g.stop = func(p RawProc, w *guardWatch) (uint64, error) {
		if !w.owner.exited() {
			t.Fatal("stop while original client is alive")
		}
		v.stopped = append(v.stopped, p.PID)
		return p.RAM, nil
	}
	g.state.Available = true
	g.state.Enabled = true
	v.g = g
	v.client = RawProc{PID: 4, Born: 100, Exe: filepath.Join(g.paths.codex, "abcdef1234567890", "codex.exe")}
	v.shell = RawProc{PID: 5, Parent: 4, Born: 105, Exe: g.paths.cmd}
	v.wrapper = RawProc{PID: 6, Parent: 5, Born: 110, Exe: g.paths.node, Hint: guardPrefix + "github", Launcher: true, RAM: 50}
	v.interpreter = RawProc{PID: 7, Parent: 6, Born: 120, Exe: g.paths.cmd}
	v.server = RawProc{PID: 8, Parent: 4, Born: 130, Exe: g.paths.node, Hint: guardPrefix + "github", RAM: 190}
	return v
}
func (v *guardTest) step(count int, procs ...RawProc) []Event {
	var events []Event
	for i := 0; i < count; i++ {
		events = append(events, v.g.step(RawSystem{Procs: procs}, v.now)...)
		v.now = v.now.Add(3 * time.Second)
	}
	return events
}

func TestGuardRejectsUnverifiedLaunches(t *testing.T) {
	v := guardFixture(t)
	p := v.server
	paths := v.g.paths
	folder := filepath.Join(paths.runtime, "1234567890abcdef")
	server := filepath.Join(folder, "node_modules", p.Hint, "dist", "index.js")
	if !paths.match(p, directServer, []string{server}) {
		t.Fatal("rejected exact stdio")
	}
	for _, args := range [][]string{{}, {"-e", server}, {server, "--port", "80"}, {server, "--host", "localhost"}, {server + "2"}, {filepath.Join("C:/other", base(server))}} {
		if paths.match(p, directServer, args) {
			t.Error("accepted a nonstandard launcher")
		}
	}
	p.Hint = "@playwright/mcp"
	if paths.match(p, directServer, []string{server}) {
		t.Fatal("browser MCP is never eligible")
	}
	p.Hint = guardPrefix + "memory"
	paths.ids[p.Hint] = "1234567890abcdef"
	memory := filepath.Join(folder, "node_modules", p.Hint, "dist", "index.js")
	if paths.match(p, directServer, []string{memory}) || !paths.match(p, directServer, []string{"--env-file=" + filepath.Join(folder, "memory-default.txt"), memory}) {
		t.Fatal("unsafe memory arguments")
	}
	p.Hint = guardPrefix + "filesystem"
	paths.ids[p.Hint] = "1234567890abcdef"
	fs := filepath.Join(folder, "node_modules", p.Hint, "dist", "index.js")
	if paths.match(p, directServer, []string{fs, "--bad"}) || !paths.match(p, directServer, []string{fs, "C:/sample"}) {
		t.Fatal("filesystem arguments")
	}
	npx := filepath.Join(filepath.Dir(paths.node), "node_modules", "npm", "bin", "npx-cli.js")
	if !paths.match(v.wrapper, legacyWrapper, []string{npx, "-y", v.wrapper.Hint}) || paths.match(v.wrapper, legacyWrapper, []string{npx, "-y", v.wrapper.Hint, "--flag"}) {
		t.Fatal("npx arguments")
	}
}

func TestGuardProtectsLiveDuplicateServers(t *testing.T) {
	v := guardFixture(t)
	other := v.server
	other.PID++
	v.step(100, v.client, v.server, other)
	if v.g.status().Watched != 2 {
		t.Fatal("failed admission")
	}
	// Missing from a snapshot alone is insufficient. The exact client handle must also signal.
	v.step(100, v.server, other)
	if len(v.stopped) != 0 || v.g.status().Pending != 0 {
		t.Fatal("lost a live session")
	}
	v.owner.gone = true
	v.step(40, v.server, other)
	if len(v.stopped) != 0 || v.g.status().Pending != 2 {
		t.Fatal("insufficient grace")
	}
	events := v.step(1, v.server, other)
	if len(v.stopped) != 2 || len(events) != 2 || v.g.status().Bytes != 380 || v.g.status().Stopped != 2 {
		t.Fatal("two confirmed abandoned sessions expected")
	}
	v.step(100, v.server, other)
	if len(v.stopped) != 2 {
		t.Fatal("repeated stop")
	}
	v.step(1)
	if v.owner.closed != 2 || v.g.status().Watched != 0 {
		t.Fatal("tracking handles leaked")
	}
}

func TestGuardRejectsUnknownOwnerOrPIDReuse(t *testing.T) {
	for _, what := range []string{"missing", "reused", "other exe", "late client", "wrong arguments", "no handle", "unexpected wrapper", "unrelated parent"} {
		t.Run(what, func(t *testing.T) {
			v := guardFixture(t)
			switch what {
			case "missing":
				v.client = RawProc{}
			case "other exe":
				v.client.Exe = "C:/unrelated/codex.exe"
			case "late client":
				v.client.Born = v.server.Born + 2
			case "wrong arguments":
				v.g.inspect = func(RawProc, guardMode) bool { return false }
			case "no handle":
				v.g.attach = func(RawProc) guardClient { return nil }
			case "unexpected wrapper":
				v.server.Launcher = true
			case "unrelated parent":
				v.server.Parent = 99
			}
			v.step(1, v.client, v.server)
			if what == "reused" {
				v.server.Born++
			}
			v.owner.gone = true
			v.step(100, v.server)
			if v.g.status().Watched != 0 || len(v.stopped) != 0 {
				t.Fatal("unsafe adoption")
			}
		})
	}
}

func TestGuardRequiresStableQuietLeaf(t *testing.T) {
	v := guardFixture(t)
	v.server.Parent = v.interpreter.PID
	v.step(1, v.client, v.shell, v.wrapper, v.interpreter, v.server)
	if v.g.status().Watched != 2 {
		t.Fatal("missing wrapper or server")
	}
	v.owner.gone = true
	child := RawProc{PID: 99, Parent: v.server.PID, Born: 150}
	v.step(100, v.wrapper, v.interpreter, v.server, child)
	v.step(35, v.wrapper, v.interpreter, v.server)
	v.now = v.now.Add(20 * time.Minute)
	v.step(35, v.wrapper, v.interpreter, v.server)
	v.server.Write++
	v.step(35, v.wrapper, v.interpreter, v.server)
	if len(v.stopped) != 0 {
		t.Fatal("closed busy server")
	}
	v.step(10, v.wrapper, v.interpreter, v.server)
	if len(v.stopped) != 1 || v.stopped[0] != v.server.PID {
		t.Fatal("wrapper must stay with live child")
	}
	v.step(41, v.wrapper)
	if len(v.stopped) != 2 || v.stopped[1] != v.wrapper.PID {
		t.Fatal("empty confirmed wrapper not reclaimed")
	}
}

func TestGuardFailureAndDisable(t *testing.T) {
	v := guardFixture(t)
	calls := 0
	v.g.stop = func(RawProc, *guardWatch) (uint64, error) { calls++; return 0, errGuardCheck }
	v.step(1, v.client, v.server)
	v.owner.gone = true
	events := v.step(100, v.server)
	if calls != 1 || len(events) != 1 || v.g.status().Failed != 1 || v.g.status().Bytes != 0 {
		t.Fatal("unconfirmed stop recorded, retried or missed")
	}
	if err := v.g.setEnabled(false); err != nil {
		t.Fatal(err)
	}
	if v.g.status().Watched != 0 || v.owner.closed != 1 || v.g.status().Enabled {
		t.Fatal("disable")
	}
	if err := v.g.setEnabled(true); err != nil {
		t.Fatal(err)
	}
	v.step(100, v.server)
	if calls != 1 {
		t.Fatal("stale orphan adopted after re-enable")
	}
}

// Optional metadata-only compatibility check. None of the discovery hooks in
// this test can request terminate access, even if a real client exits mid-test.
func TestGuardLiveDiscovery(t *testing.T) {
	dir := os.Getenv("PULSE_GUARD_INSPECT")
	if dir == "" {
		t.Skip("set PULSE_GUARD_INSPECT to PulseCodex directory for read-only check")
	}
	paths, ok := loadGuardPaths(dir)
	if !ok {
		t.Fatal("guard path setup")
	}
	g := newMCPGuard(dir)
	if g.state.Available {
		t.Fatal("native actions available in tests")
	}
	g.paths = paths
	g.inspect = paths.inspect
	g.attach = attachClient
	raw, err := sampleWindows()
	if err != nil {
		t.Fatal(err)
	}
	byPID := map[int]RawProc{}
	for _, p := range raw.Procs {
		byPID[p.PID] = p
	}
	for _, p := range byPID {
		g.discover(byPID, p)
	}
	counts := map[string]int{}
	for _, w := range g.watching {
		counts[strings.TrimPrefix(w.hint, guardPrefix)]++
		w.owner.release()
	}
	t.Logf("verified servers plus wrappers: %d (%v)", len(g.watching), counts)
}
