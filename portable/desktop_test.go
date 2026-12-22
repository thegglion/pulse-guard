//go:build darwin || linux

package main

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

func sandbox(t *testing.T) string {
	t.Helper()
	root, e := filepath.EvalSymlinks(t.TempDir())
	if e != nil {
		t.Fatal(e)
	}
	t.Setenv("HOME", root)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(root, "config"))
	t.Setenv("CODEX_HOME", filepath.Join(root, ".codex"))
	if e := initLocal(root); e != nil {
		t.Fatal(e)
	}
	project := filepath.Join(root, "demo")
	if e := os.MkdirAll(project, 0700); e != nil {
		t.Fatal(e)
	}
	if e := setOptions(Options{Roots: []string{project}}); e != nil {
		t.Fatal(e)
	}
	return project
}
func fixture(t *testing.T, p string, b []byte) {
	t.Helper()
	if e := os.MkdirAll(filepath.Dir(p), 0700); e != nil {
		t.Fatal(e)
	}
	if e := os.WriteFile(p, b, 0600); e != nil {
		t.Fatal(e)
	}
	old := time.Now().Add(-30 * time.Hour)
	if e := os.Chtimes(p, old, old); e != nil {
		t.Fatal(e)
	}
}
func TestCoverageAndCopy(t *testing.T) {
	p := sandbox(t)
	a, b := filepath.Join(p, "a", "data.csv"), filepath.Join(p, "b", "data.csv")
	data := []byte(strings.Repeat("a", 300000))
	fixture(t, a, data)
	fixture(t, b, data)
	fixture(t, filepath.Join(p, ".cache", ".hidden.sh"), []byte("echo sample"))
	if e := os.Symlink(a, filepath.Join(p, "link")); e != nil {
		t.Fatal(e)
	}
	s := analyze(context.Background(), p, true, false, nil)
	if s.Files != 3 || s.Cache == 0 || len(s.Recent) != 1 || len(s.Pairs) != 1 || s.Skipped != 1 || !s.Partial || s.Bytes != 600011 {
		t.Fatalf("analysis %+v", s)
	}
	c := s.Pairs[0]
	if e := checkPair(c); e != nil {
		t.Fatal(e)
	}
	scans.results[p] = s
	if pairAction(c.Path, false) != nil {
		t.Fatal("verify")
	}
	if setMark(Mark{Path: p, Level: "keep", Reason: "Unique"}, "Pulse") != nil {
		t.Fatal("mark")
	}
	if pairAction(c.Path, true) == nil {
		t.Fatal("protected file moved")
	}
	data[9999] = 'b'
	fixture(t, c.Original, data)
	if checkPair(c) == nil {
		t.Fatal("same-size mutation allowed")
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if !analyze(ctx, p, true, false, nil).Cancelled {
		t.Fatal("cancel")
	}
}
func TestMCPMark(t *testing.T) {
	p := sandbox(t)
	f := filepath.Join(p, "report.csv")
	fixture(t, f, []byte("1"))
	m := Mark{Path: f, Level: "keep", Reason: "Unique"}
	if setMark(m, "MCP") != nil {
		t.Fatal("initial")
	}
	m.Level = "temporary"
	if setMark(m, "MCP") == nil {
		t.Fatal("weakened")
	}
	for _, name := range []string{"auth.json", ".env", ".ssh/key", "config.toml"} {
		m.Path = filepath.Join(p, name)
		fixture(t, m.Path, []byte("private"))
		if setMark(m, "MCP") == nil {
			t.Fatal("secret", name)
		}
	}
	if e := os.Symlink(f, filepath.Join(p, "alias")); e != nil {
		t.Fatal(e)
	}
	m.Path = filepath.Join(p, "alias")
	if setMark(m, "MCP") == nil {
		t.Fatal("alias")
	}
	m.Path = f
	m.Level = "remove"
	if setMark(m, "MCP") == nil {
		t.Fatal("removed")
	}
	if _, e := inspect("trash", ""); e == nil {
		t.Fatal("allowed write")
	}
	if e := initLocal(homeDir); e != nil || store.labels[f].Level != "keep" {
		t.Fatal("lost metadata")
	}
}
func TestIdleJournalAndGuard(t *testing.T) {
	sandbox(t)
	state.Lock()
	state.r.Idle = 301
	state.r.CPU = 20
	state.r.GPU = -1
	state.r.At = time.Now().Unix()
	state.Unlock()
	guard.view.AC = true
	if !canWork() {
		t.Fatal("no idle scan")
	}
	compareInventory(map[string]string{"ext:/test/id/1": "old"}, map[string]string{"ext:/test/id/1": "new", "startup": "new"})
	guard.log = nil
	loadJournal()
	_, events := protection()
	if len(events) < 3 || events[len(events)-1].Kind != "system" {
		t.Fatal("missing journal")
	}
	found := false
	for _, e := range events {
		if e.Away && e.Level == 2 && e.Kind == "extension" {
			found = true
		}
	}
	if !found {
		t.Fatal("no extension event")
	}
	state.Lock()
	state.r.Idle = 0
	state.Unlock()
	if canWork() {
		t.Fatal("no pause on input")
	}
	if changeLogin(true) != nil || !atLogin() || changeLogin(false) != nil || atLogin() {
		t.Fatal("test login setting")
	}
}
func TestScriptSignals(t *testing.T) {
	if indicators("wallet.dat") != "" || indicators("fetch(url)") != "" || indicators("wallet.dat + fetch(url)") == "" {
		t.Fatal("expected combined signals only")
	}
}
func TestRealAV(t *testing.T) {
	if runtime.GOOS != "linux" || os.Getenv("PULSE_CI_AV") != "1" {
		t.Skip("requires ClamAV on Linux runner")
	}
	root := sandbox(t)
	exe := engine()
	if exe == "" {
		t.Fatal("missing engine")
	}
	db := filepath.Join(homeDir, "sample.ndb")
	marker := []byte("Pulse sample only 7491265")
	fixture(t, db, []byte(fmt.Sprintf("PulseSample:0:*:%x\n", marker)))
	fixture(t, filepath.Join(root, ".example.txt"), marker)
	guard.view = Defense{}
	scanAV(context.Background(), exe, root, "--database="+db)
	g, _ := protection()
	if g.Scanned < 1 || g.Infected != 1 || g.Failures != 0 {
		t.Fatal(g)
	}
}
