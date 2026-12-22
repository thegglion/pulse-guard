package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestRootFolderBoundary(t *testing.T) {
	dir := t.TempDir()
	root := filepath.VolumeName(dir) + "\\"
	top := filepath.Join(root, firstDirectory(dir[len(root):]))
	if !diskLocalDir(top) {
		t.Skip("temporary volume not a local fixed drive")
	}
	list := []Space{{Path: top, Kind: "external"}}
	if _, fi, err := verifiedPath(list, top); err != nil || !fi.IsDir() {
		t.Fatalf("cannot inspect top-level folder: %v", err)
	}
	if _, _, err := verifiedPath(list, root); err == nil {
		t.Error("allowed volume root")
	}
	if blocked(list[0], top, dir+"-outside") == "" {
		t.Error("external root writable")
	}
	if blocked(list[0], filepath.Join(top, "prices.gz"), filepath.Join(root, "unrelated")) == "" {
		t.Error("implicit external files writable")
	}
}
func firstDirectory(p string) string {
	for i, c := range p {
		if c == os.PathSeparator {
			return p[:i]
		}
	}
	return p
}
func TestLinkedDataAndDriveFilters(t *testing.T) {
	m := newMonitor(t.TempDir(), t.TempDir())
	project := "C:\\Users\\demo\\Desktop\\Example"
	useProfile(t, localProfile{Locations: []dataLocation{{Path: "D:\\Shared", Owner: project}}})
	if !externalLocation("D:\\Shared") || externalLocation("D:\\Shared-new") {
		t.Fatal("incorrect project storage root")
	}
	m.index.Spaces = []Space{
		{Path: project, Kind: "project", Name: "Example", Bytes: 11, Owner: project},
		{Path: "D:\\Shared", Kind: "external", Name: "Shared", Bytes: 30, Owner: project},
		{Path: "C:\\test", Kind: "codex", Name: "other D:", Bytes: 17},
	}
	for name, want := range map[string]int64{"D:": 30, "c:": 28, "Example": 41, "": 58} {
		r, err := m.inspect("disk_usage", name)
		if err != nil || r.(obj)["matchedLogicalBytes"] != want || r.(obj)["trackedBytes"] != int64(58) {
			t.Errorf("filter %s failed: %v", name, r)
		}
	}
}
