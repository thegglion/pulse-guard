package main

import (
	"errors"
	"fmt"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestCapacityProjectionAndSilence(t *testing.T) {
	var tr diskTrend
	var r float64
	var sec int64
	for i := int64(0); i <= 60; i += 3 {
		r, sec = tr.update(100+i, uint64(120-i)*gib, 200*gib, 50)
		if i < 60 && sec != 0 {
			t.Fatal("premature forecast")
		}
	}
	if r != gib || sec != 10 {
		t.Fatalf("forecast %v %d", r, sec)
	}
	for i := int64(63); i <= 90; i += 3 {
		_, sec = tr.update(100+i, 60*gib, 200*gib, 50)
	}
	if sec != 0 {
		t.Fatal("forecast after stream stopped")
	}
	if r, sec := tr.update(500, 10*gib, 200*gib, 50); r != 0 || sec != 0 {
		t.Fatal("mixed observations across suspend")
	}
	var gate warningGate
	if gate.warn(100, 1) || !gate.warn(103, 1) || gate.warn(106, 1) || !gate.warn(109, 2) || gate.warn(110, 2) || !gate.warn(1010, 2) {
		t.Fatal("warning cadence")
	}
}
func TestCapacityLevels(t *testing.T) {
	s := HealthSettings{RAM: 2, Limits: map[string]float64{"D:": 50, "C:": 20}}
	d := WidgetData{Disks: []DiskReserve{{Drive: "D:", Free: 250 * gib, Total: 930 * gib, Limit: 50}, {Drive: "C:", Free: 46 * gib, Total: 450 * gib, Limit: 20}}, RAMTotal: 24 * gib, RAMFree: 6 * gib}
	for _, tc := range []struct {
		secs int64
		want int
	}{{0, 0}, {3600, 1}, {900, 2}} {
		d.Disks[0].Seconds = tc.secs
		if level, _, _ := assess(d, s); level != tc.want {
			t.Fatal("forecast severity", level)
		}
	}
	d.Disks[0].Seconds = 0
	d.Disks[0].Total = 0
	level, _, alarms := assess(d, s)
	if level != 1 || alarms[0].key != "missingD:" {
		t.Fatal("missing data treated as free space")
	}
	d.Disks[0].Total = 930 * gib
	d.Disks[0].Free = 20 * gib
	d.RAMFree = 2 * gib
	level, _, alarms = assess(d, s)
	if level != 2 || alarms[0].key != "D:" || len(alarms) != 2 {
		t.Fatal("simultaneous events")
	}
}
func TestCapacitySettings(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PULSE_TEST_DIR", dir)
	m := newMonitor(dir, t.TempDir())
	initial := m.health.current().Settings
	if !initial.Auto || !initial.Visible || !initial.Alerts || initial.limit("P:", 1200*gib) != 50 {
		t.Fatal("defaults")
	}
	next := initial
	next.Limits = map[string]float64{"P:": 0}
	if m.health.settings(next, false) == nil {
		t.Fatal("accepted 0")
	}
	next.Limits["P:"] = 80.5
	next.Visible = false
	next.Auto = false
	if err := m.health.settings(next, false); err != nil {
		t.Fatal(err)
	}
	if m.health.settings(initial, true) == nil {
		t.Fatal("unexpected startup in test")
	}
	reopened := newMonitor(dir, t.TempDir())
	if !reflect.DeepEqual(reopened.health.current().Settings, next) || reopened.health.automatic.Load() {
		t.Fatal("persistence or rollback")
	}
	rec := httptest.NewRecorder()
	reopened.settingsAPI(rec, httptest.NewRequest("POST", "/api/monitoring", strings.NewReader("{\"Visible\":true}")))
	if rec.Code != 400 {
		t.Fatal("incomplete settings")
	}
}
func TestAutoSourceMergesAndProtects(t *testing.T) {
	m, _ := importanceFixture(t)
	m.health.load(m.dir)
	dir := filepath.Join(m.index.Spaces[0].Path, "samples")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 15; i++ {
		p := filepath.Join(dir, fmt.Sprintf("part%d.parquet", i))
		if err := os.WriteFile(p, []byte("sample"), 0600); err != nil {
			t.Fatal(err)
		}
		if err := m.autoNote(p); err != nil {
			t.Fatal(err)
		}
	}
	list, _, _ := m.marks.snapshot()
	if len(list) != 1 || list[0].Path != dir || list[0].Level != "review" || list[0].Source != "Авто" {
		t.Fatalf("grouping %+v", list)
	}
	if m.setShareMark(MarkRequest{Path: dir, Level: "temporary", Reason: "bad"}) == nil {
		t.Fatal("cross-share mutation")
	}
	if _, err := m.setMark(MarkRequest{Path: dir, Level: "keep", Reason: "original"}, true); err != nil {
		t.Fatal(err)
	}
	if err := m.autoNote(filepath.Join(dir, "part1.parquet")); err != nil {
		t.Fatal(err)
	}
	var store importanceStore
	store.load(m.dir)
	list, problem, _ := store.snapshot()
	if len(list) != 1 || problem != "" || list[0].Level != "keep" || list[0].Source != "MCP" {
		t.Fatal("auto replaced explicit")
	}
}
func TestAutoDeferredAndCompaction(t *testing.T) {
	m, _ := importanceFixture(t)
	m.health.load(m.dir)
	path := filepath.Join(m.index.Spaces[0].Path, "empty.csv")
	if err := os.WriteFile(path, nil, 0600); err != nil {
		t.Fatal(err)
	}
	if err := m.autoNote(path); !errors.Is(err, autoWaiting) {
		t.Fatal("not deferred")
	}
	if err := os.WriteFile(path, []byte("ok"), 0600); err != nil {
		t.Fatal(err)
	}
	if err := m.autoNote(path); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	m.compactAutomatic()
	if list, _, _ := m.marks.snapshot(); len(list) != 0 {
		t.Fatal("missing provisional note retained")
	}
	useProfile(t, localProfile{SharedFolder: "D:\\Shared"})
	if autoReason("D:\\Shared\\batch.pulse.json", 35) != "" || autoReason("D:\\Shared\\incoming.xlsx", 35) == "" {
		t.Fatal("share handling")
	}
}
func TestAutoRoots(t *testing.T) {
	useProfile(t, localProfile{SharedFolder: "D:\\Shared"})
	roots := watchRoots("C:\\Test", nil, []string{"Q:\\Sandbox\\Codex\\Chats\\day\\a", "Q:\\Sandbox\\Codex\\Chats\\day\\b", "D:\\Shared\\Codex", "C:\\Test\\Documents\\Codex\\my-chat"})
	if len(roots) != 2 || roots[0] != "Q:\\Sandbox\\Codex\\Chats" {
		t.Fatalf("watched %v", roots)
	}
}
