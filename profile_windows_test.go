package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func useProfile(t *testing.T, p localProfile) {
	t.Helper()
	old, prev := personal, sharedRoot
	personal, sharedRoot = p, p.SharedFolder
	t.Cleanup(func() { personal, sharedRoot = old, prev })
}
func TestBlankInstallation(t *testing.T) {
	home, dir := t.TempDir(), t.TempDir()
	p, err := readProfile(dir, home)
	if err != nil || len(p.Locations) > 0 || p.SharedFolder != "" {
		t.Fatal("blank profile required")
	}
	useProfile(t, p)
	if inShare("R:\\Docs\\sample.bin") {
		t.Fatal("unconfigured share")
	}
	t.Setenv("CODEX_HOME", "")
	if got := scanDiskStreaming(home, nil, nil, nil); len(got) != 0 {
		t.Fatal("unexpected project on a fresh install")
	}
	override := filepath.Join(home, "custom-store")
	if err := os.Mkdir(override, 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CODEX_HOME", override)
	if codexHome(home) != override || diskProjectAllowed(override, home) || catalogProject(home, override) {
		t.Fatal("unsafe or ignored custom home")
	}
}
func TestWorkspaceDiscovery(t *testing.T) {
	p := "Y:\\Work\\Codex\\Chats\\example"
	plans, _ := diskPlansFor("X:\\User", []string{p}, func(path string) bool { return path == p || path == "Y:\\Work\\Codex" })
	if len(plans) != 2 || plans[0].Kind != "project" || plans[1].Kind != "external" {
		t.Fatal(plans)
	}
}
func TestInvalidRules(t *testing.T) {
	root := "Q:\\inputs"
	good := copyRule{"tmp\\copy", "original", strings.Repeat("a", 64), 90}
	valid := func(c ...copyRule) bool {
		return (localProfile{Locations: []dataLocation{{Path: root, Copies: c}}}).valid("Z:\\home", "Z:\\store")
	}
	if !valid(good) || valid(good, good) {
		t.Fatal("rule validation")
	}
	for _, bad := range []string{"..\\escape", "file:stream", "tmp\\..\\dup", "Q:\\foo", "original", "."} {
		c := good
		c.Copy = bad
		if valid(c) {
			t.Fatal("accepted unsafe path", bad)
		}
	}
	reversed := good
	reversed.Copy, reversed.Original = good.Original, good.Copy
	if valid(good, reversed) {
		t.Fatal("circular originals")
	}
}
func TestVolumeRotation(t *testing.T) {
	report := VolumeReport{At: 10000, Disks: []Volume{{Path: "X:\\", At: 9900}, {Path: "P:\\"}, {Path: "Z:\\", At: 1}}}
	if nextVolume(report) != "P:\\" {
		t.Fatal("unscanned drive should be first")
	}
	report.Disks[1].At = report.At
	if nextVolume(report) != "Z:\\" {
		t.Fatal("stale volume skipped")
	}
	report.Scanning = true
	if nextVolume(report) != "" {
		t.Fatal("parallel scans")
	}
	report = VolumeReport{At: 10000, Disks: []Volume{{Path: "C:\\"}}}
	if nextVolume(report) != "C:\\" {
		t.Fatal("single drive")
	}
}
func TestPerDriveReserves(t *testing.T) {
	var s HealthSettings
	if !decodeHealth([]byte(`{"Visible":true,"Auto":true,"DiskD":50,"DiskC":20,"RAM":2}`), &s) || !s.valid() || s.limit("D:", 10*gib) != 50 || s.limit("C:", 500*gib) != 20 || s.limit("R:", 100*gib) != 5 {
		t.Fatal("migration or defaults")
	}
	all, low := widgetDisks([]DiskReserve{{"Y:", 10, 50, 5, 0, 0}, {"P:", 4, 12, 4, 0, 0}, {"X:", 1, 10, .1, 0, 0}})
	if all.Free != 15 || all.Total != 72 || low.Drive != "P:" {
		t.Fatal("wrong total or priority")
	}
}

func TestVolumeFileIDs(t *testing.T) {
	var w volumeWalk
	for _, id := range []uint64{1, 2, 63, 64, 127, 4095, 4096, 1<<48 | 1, 1<<63 | 1} {
		if w.duplicate(id) || !w.duplicate(id) {
			t.Fatal("bitmap mismatch", id)
		}
	}
	for i := uint64(2); i < maxVolumePages+10; i++ {
		w.duplicate(i << 12)
	}
	id := uint64(1<<63 | 1<<42 | 123)
	if w.duplicate(id) || !w.duplicate(id) || len(w.seen) == 0 {
		t.Fatal("sparse mismatch")
	}
}
func TestCustomBrowserInventory(t *testing.T) {
	root := t.TempDir()
	ids := []string{strings.Repeat("a", 32), strings.Repeat("b", 32), strings.Repeat("c", 32)}
	p := localProfile{WalletExtensions: ids[:1], WatchExtensions: map[string]string{ids[1]: "Sample"}, BrowserRoots: []string{root}}
	useProfile(t, p)
	for i, id := range ids {
		folder := filepath.Join(root, "Context", "Extensions", id, "1.0_0")
		if err := os.MkdirAll(folder, 0700); err != nil {
			t.Fatal(err)
		}
		manifest := `{"name":"Sample"}`
		if i == 2 {
			manifest = `{"name":"Example Wallet"}`
		}
		if err := os.WriteFile(filepath.Join(folder, "manifest.json"), []byte(manifest), 0600); err != nil {
			t.Fatal(err)
		}
	}
	s := surface{items: map[string]string{}, wallets: map[string]string{}}
	s.browser("Chromium", root)
	if len(s.findings) != 1 || len(s.wallets) != 2 || s.extensions != 3 {
		t.Fatal("custom extension rules ignored")
	}
}
func TestOptionalProfileFile(t *testing.T) {
	dir, home := t.TempDir(), t.TempDir()
	loc := dataLocation{Path: "Y:\\SharedData", Owner: "R:\\Project"}
	p := localProfile{SharedFolder: "Q:\\Incoming", Locations: []dataLocation{loc}}
	path := filepath.Join(dir, "profile.json")
	if err := atomicFile(path, p); err != nil {
		t.Fatal(err)
	}
	actual, err := readProfile(dir, home)
	if err != nil || len(actual.Locations) != 1 || actual.Locations[0].Owner != loc.Owner || actual.SharedFolder != p.SharedFolder {
		t.Fatal("failed to restore local links", err)
	}
	for _, bad := range []string{`{"SharedFolder":"Q:\\"}`, `{"Locations":[{"Path":"..\\sub"}]}`, `{"WtachExtensions":{}}`, `{"WalletExtensions":["foo"]}`, `{}{}`} {
		if err = os.WriteFile(path, []byte(bad), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err = readProfile(dir, home); err == nil {
			t.Fatal("accepted invalid profile", bad)
		}
	}
}
