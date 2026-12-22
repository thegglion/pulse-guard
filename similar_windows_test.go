package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSimilarIsReadOnly(t *testing.T) {
	home := t.TempDir()
	project := filepath.Join(home, "Project")
	var paths []string
	for _, sub := range []string{"inputs", "copy", "node_modules", "cache", ".ssh"} {
		dir := filepath.Join(project, sub)
		if err := os.MkdirAll(dir, 0700); err != nil {
			t.Fatal(err)
		}
		path := filepath.Join(dir, "sample.csv")
		paths = append(paths, path)
		if err := os.WriteFile(path, make([]byte, 300<<10), 0600); err != nil {
			t.Fatal(err)
		}
		ageTestFile(t, path)
	}
	spaces := scanDisk(home, []string{project}, nil)
	if len(spaces) != 1 || len(spaces[0].Similar) != 1 {
		t.Fatal("expected one matching pair", len(spaces))
	}
	m := newMonitor(t.TempDir(), home)
	m.index.Spaces = spaces
	pair := spaces[0].Similar[0]
	if r, err := m.compareFiles(t.Context(), pair); err != nil || !r.Equal || len(r.SHA) != 64 {
		t.Fatal("matching files", r, err)
	}
	if _, err := m.reviewPaths([]string{pair.First}); err == nil {
		t.Fatal("matching pair must never become a cleanup candidate")
	}
	if _, err := m.compareFiles(t.Context(), similarPair{pair.First, paths[2], pair.Bytes}); err == nil {
		t.Fatal("accepted out-of-scope file")
	}
	body := make([]byte, pair.Bytes)
	body[0] = 1
	if err := os.WriteFile(pair.First, body, 0600); err != nil {
		t.Fatal(err)
	}
	ageTestFile(t, pair.First)
	if r, err := m.compareFiles(t.Context(), pair); err != nil || r.Equal || r.SHA != "" {
		t.Fatal("distinct content", r, err)
	}
	m.live.Procs = []Proc{{Root: project, Kind: "project"}}
	if _, err := m.compareFiles(t.Context(), pair); err == nil {
		t.Fatal("active project")
	}
}
