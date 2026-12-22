package main

import (
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"testing"
	"time"
)

func TestProjectAndMCPAttribution(t *testing.T) {
	const root = "D:\\Source\\SampleApp"
	const other = "D:\\Source\\Tools"
	const nested = root + "\\Collector"
	procs := []RawProc{
		{PID: 1, Born: 1, Name: "codex.exe", RAM: 1},
		{PID: 2, Born: 2, Parent: 1, Name: "cmd.exe", Cwd: root, RAM: 2},
		{PID: 3, Born: 3, Parent: 2, Name: "node.exe", Hint: "@playwright/mcp", Cwd: root, RAM: 3},
		{PID: 4, Born: 4, Parent: 3, Name: "cmd.exe", Cwd: root, RAM: 4},
		{PID: 5, Born: 5, Parent: 4, Name: "node.exe", Hint: "@playwright/mcp", Cwd: root, RAM: 5},
		{PID: 6, Born: 6, Parent: 5, Name: "node.exe", Cwd: root, RAM: 6},
		{PID: 7, Born: 7, Parent: 6, Name: "python.exe", Hint: nested + "\\batch.py", Cwd: other, RAM: 7},
		{PID: 8, Born: 8, Parent: 7, Name: "helper.exe", RAM: 8},
		{PID: 9, Born: 9, Parent: 5, Name: "node.exe", Hint: "@playwright/mcp", Cwd: root, RAM: 9},
		{PID: 10, Born: 10, Parent: 1, Name: "pwsh.exe", Cwd: root, RAM: 10},
		{PID: 11, Born: 11, Parent: 10, Name: "node.exe", Hint: "@modelcontextprotocol/server-filesystem", Cwd: root, RAM: 11},
		{PID: 12, Born: 12, Parent: 10, Name: "python.exe", Cwd: other, RAM: 12},
		{PID: 13, Born: 13, Name: "node.exe", Hint: root + "\\mcp-examples\\memory.js", RAM: 13},
		{PID: 14, Born: 14, Name: "node.exe", Cwd: root + "-unrelated", RAM: 14},
		{PID: 15, Born: 2, Parent: 3, Name: "other.exe", RAM: 15},
	}
	tag := Tag{ID: identify(procs[8]), Root: other, Label: "Свой сборщик"}
	for range 2 {
		f := categorize(RawSystem{Procs: procs}, []string{root, other, nested}, map[string]Tag{tag.ID: tag}, nil, nil, time.Now(), 1)
		if f.Codex != 1 || f.MCP != 31 || f.Projects != 59 {
			t.Fatalf("unexpected totals: %+v", f.Point)
		}
		for _, p := range f.Procs {
			switch p.PID {
			case 2, 3, 4, 5, 6:
				if p.Kind != "mcp" || p.Group != "playwright" || p.Root != "" {
					t.Fatalf("MCP process attributed by cwd: %+v", p)
				}
			case 7, 8:
				if p.Root != nested {
					t.Fatalf("expected nested collector root: %+v", p)
				}
			case 9:
				if p.Root != other || p.Label != tag.Label || p.ID != tag.ID {
					t.Fatalf("manual assignment lost: %+v", p)
				}
			case 10, 13:
				if p.Root != root {
					t.Fatalf("incorrect parent or path match: %+v", p)
				}
			case 11:
				if p.Group != "filesystem" || p.Root != "" {
					t.Fatalf("unexpected filesystem MCP attribution: %+v", p)
				}
			case 12:
				if p.Root != other {
					t.Fatalf("MCP sibling absorbed: %+v", p)
				}
			case 14, 15:
				if p.Kind != "other" {
					t.Fatalf("spurious prefix match or PID reuse: %+v", p)
				}
			}
		}
		slices.Reverse(procs)
	}
}

func TestRecordDiffCatalogAndReuse(t *testing.T) {
	m := newMonitor(t.TempDir(), "")
	old := Proc{PID: 1, ID: "1-101", Kind: "other", Group: "python.exe", Hint: "feed.py", RAM: 10}
	project := old
	project.Kind, project.Group, project.Root, project.Peak = "project", "SampleApp", "D:\\SampleApp", 100
	commit := func(p Proc, initial bool) {
		f := Frame{Procs: []Proc{p}}
		m.recordDiff(f, initial)
		m.live.Frame = f
	}
	commit(old, true)
	m.live.Status.Revision++
	commit(project, false)
	commit(project, false)
	if len(m.live.Events) != 1 || m.live.Events[0].Kind != "link" {
		t.Fatalf("catalog attribution: %+v", m.live.Events)
	}
	m.tags[project.ID] = Tag{ID: project.ID, Root: project.Root}
	next := project
	next.ID = "1-202"
	m.live.Status.Revision++
	commit(next, false)
	if len(m.live.Events) != 3 || m.live.Events[1].Kind != "start" || m.live.Events[2].Kind != "exit" || m.live.Events[2].Bytes != 100 || len(m.tags) != 0 {
		t.Fatalf("PID reuse must retire the old tag and preserve peak: %+v", m.live.Events)
	}
	m.recordDiff(Frame{}, false)
	m.live.Frame = Frame{}
	commit(project, true)
	if m.live.Events[len(m.live.Events)-1].Kind != "link" {
		t.Fatal("pre-existing program reported as a fresh launch")
	}
}

func TestFileWatcherDuringCollection(t *testing.T) {
	dir := t.TempDir()
	out := make(chan change, 64)
	lost := make(chan string, 1)
	w := beginWatch(dir, out, lost)
	if w == nil {
		t.Fatal("unable to watch local temporary folder")
	}
	defer w.close()
	deadline := time.After(4 * time.Second)
	retry := time.NewTicker(60 * time.Millisecond)
	defer retry.Stop()
	for {
		select {
		case <-retry.C:
			runtime.GC()
			if err := os.WriteFile(filepath.Join(dir, "feed.csv"), []byte("sample"), 0600); err != nil {
				t.Fatal(err)
			}
		case c := <-out:
			if c.path == "feed.csv" && c.root == dir {
				return
			}
		case <-lost:
			t.Fatal("lost file notifications")
		case <-deadline:
			t.Fatal("file watcher did not observe a write")
		}
	}
}
