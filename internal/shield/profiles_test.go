package shield

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSavedState(t *testing.T) {
	for _, tc := range []struct{ input, want string }{
		{`{"disable_reasons":[]}`, "enabled"},
		{`{"disable_reasons":0}`, "enabled"},
		{`{"state":1}`, "enabled"},
		{`{"state":0,"disable_reasons":[]}`, "disabled"},
		{`{"state":1,"disable_reasons":4}`, "disabled"},
		{`{"disable_reasons":[16]}`, "disabled"},
		{`{"disable_reasons":[],"withholding_permissions":true}`, "limited"},
		{`{"disable_reasons":"not-a-number"}`, "unknown"},
		{`{}`, "unknown"},
	} {
		var p registration
		if e := json.Unmarshal([]byte(tc.input), &p); e != nil || p.state() != tc.want {
			t.Fatal(tc, p.state())
		}
	}
}

func TestConnectionAndFixes(t *testing.T) {
	dir := t.TempDir()
	browser := t.TempDir()
	profile := filepath.Join(browser, "Default")
	if err := os.MkdirAll(profile, 0700); err != nil {
		t.Fatal(err)
	}
	roots := []root{{"Chrome", browser, false}}
	check := func() Report {
		r := Report{Review: 2, Items: []Item{
			{Browser: "Chrome", Profile: "Default", Version: "2.0", ID: strings.Repeat("b", 32), Level: 1},
			{Browser: "Chrome", Profile: "Default", Version: "1.0", ID: strings.Repeat("b", 32), Level: 1}}}
		checkPackage(dir, &r)
		profileStatus(roots, dir, &r)
		return r
	}
	path, err := Export(filepath.Join(dir, extensionFolder))
	if err != nil {
		t.Fatal(err)
	}
	if r := check(); !r.PackageVerified || len(r.Connections) != 0 {
		t.Fatal("export counted as installed")
	}
	pref := filepath.Join(profile, "Secure Preferences")
	set := func(folder string, disabled []int, withheld bool) {
		b, err := json.Marshal(map[string]any{"unrelated": "private test value", "extensions": map[string]any{"settings": map[string]any{
			strings.Repeat("a", 32): map[string]any{"location": 4, "path": folder, "disable_reasons": disabled, "withholding_permissions": withheld, "dnr_static_ruleset": map[string]any{"1": map[string]any{"checksum": 12}}},
			strings.Repeat("b", 32): map[string]any{"location": 1, "path": strings.Repeat("b", 32) + "/2.0_0", "disable_reasons": disabled},
		}}})
		if err != nil {
			t.Fatal(err)
		}
		if err = os.WriteFile(pref, b, 0600); err != nil {
			t.Fatal(err)
		}
	}
	set(path, []int{}, false)
	r := check()
	if len(r.Connections) != 1 || r.Connections[0].State != "enabled" || r.Connections[0].Filter != "indexed" || r.Inactive != 1 || r.Review != 1 || r.Items[1].State != "older" {
		t.Fatal(r)
	}
	raw, _ := json.Marshal(r)
	if strings.Contains(string(raw), "private test value") || strings.Contains(string(raw), dir) {
		t.Fatal("leaked preference data")
	}
	set(path, []int{1}, false)
	if v := check(); v.Connections[0].State != "disabled" || v.Review != 0 || v.Inactive != 2 {
		t.Fatal(v)
	}
	set(path, []int{}, true)
	if v := check(); v.Connections[0].State != "limited" {
		t.Fatal(v)
	}
	set(filepath.Join(t.TempDir(), extensionFolder), []int{}, false)
	if v := check(); v.Connections[0].State != "other" {
		t.Fatal(v)
	}
	set(path, []int{}, false)
	before, _ := os.ReadFile(pref)
	altered := filepath.Join(path, "watch.js")
	if err = os.WriteFile(altered, []byte("altered"), 0600); err != nil {
		t.Fatal(err)
	}
	if v := check(); v.Connections[0].State != "damaged" || !v.PackageProblem || v.High != 1 {
		t.Fatal(v)
	}
	if err = repairFolder(dir); err != nil {
		t.Fatal(err)
	}
	if v := check(); v.Connections[0].State != "enabled" || v.PackageProblem || v.High != 0 {
		t.Fatal(v)
	}
	if err = repairFolder(dir); err != nil {
		t.Fatal(err)
	}
	backups, _ := filepath.Glob(filepath.Join(dir, "Pulse Browser Backup-*", "original", "watch.js"))
	if len(backups) != 1 {
		t.Fatal("wrong number of backups", len(backups))
	}
	b, err := os.ReadFile(backups[0])
	if err != nil || string(b) != "altered" {
		t.Fatal("original missing")
	}
	after, _ := os.ReadFile(pref)
	if string(before) != string(after) {
		t.Fatal("changed browser settings")
	}
	if err = os.Rename(path, filepath.Join(dir, "other")); err != nil {
		t.Fatal(err)
	}
	if v := check(); !v.PackageProblem || v.Connections[0].State != "damaged" {
		t.Fatal("missing files not reported")
	}
	if err = repairFolder(dir); err != nil {
		t.Fatal(err)
	}
	if err = os.WriteFile(pref, []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	if v := check(); v.StatusGaps != 1 || len(v.Connections) > 0 {
		t.Fatal(v)
	}
}
