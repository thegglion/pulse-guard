package main

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func freshGuard(t *testing.T) *defense {
	t.Helper()
	t.Setenv("PULSE_TEST_DIR", t.TempDir())
	d := new(defense)
	d.init(filepath.Join(t.TempDir(), "Guard", "history.json"))
	return d
}
func observeFake(d *defense, at, idle int64, cpu float64, born int64) {
	p := Proc{PID: 116, Name: "test.exe", Parent: 50, CPU: cpu}
	raw := RawProc{PID: p.PID, Parent: p.Parent, Name: p.Name, Exe: `C:\test\test.exe`, Born: born}
	d.observe([]Proc{p}, map[int]RawProc{p.PID: raw}, at, idle)
}
func countKind(d *defense, kind string) int {
	count := 0
	for _, e := range d.record.Events {
		if e.Kind == kind {
			count++
		}
	}
	return count
}
func TestDefenseReturn(t *testing.T) {
	for _, test := range []string{"exit", "fade", "unchanged", "sleep", "gpu", "reused", "baseline"} {
		t.Run(test, func(t *testing.T) {
			d := freshGuard(t)
			for i := int64(0); i < 24; i++ {
				active := 0.
				if test == "baseline" {
					active = 35
				}
				observeFake(d, 1000+i*3, 0, active, 1)
			}
			for i := int64(0); i < 10; i++ {
				x := 25.
				if test == "gpu" {
					x = 0
				}
				born := int64(1)
				if test == "reused" && i >= 5 {
					born = 2
					x = 0
				}
				observeFake(d, 1072+i*3, 300+i*3, x, born)
				if test == "gpu" && i%4 == 0 {
					d.updateMetrics(1072+i*3, nil, true, map[int]float64{116: 90}, true)
				}
			}
			expect := 0
			switch test {
			case "exit":
				d.observe(nil, nil, 1102, 0)
				expect = 1
			case "sleep":
				d.observe(nil, nil, 1900, 0)
			case "unchanged":
				observeFake(d, 1102, 0, 25, 1)
				observeFake(d, 1105, 0, 25, 1)
			default:
				born := int64(1)
				if test == "reused" {
					born = 2
				}
				if test == "gpu" {
					d.updateMetrics(1102, nil, true, nil, true)
				}
				if test == "fade" || test == "gpu" {
					expect = 1
				}
				for i := int64(0); i < 15; i++ {
					observeFake(d, 1102+i*3, 0, 0, born)
				}
			}
			if n := countKind(d, "return"); n != expect {
				t.Fatalf("return alerts %d, want %d: %+v", n, expect, d.record.Events)
			}
		})
	}
}
func TestDefenseIdleNetwork(t *testing.T) {
	d := freshGuard(t)
	d.observe(nil, nil, 1000, 0)
	p := Proc{PID: 12, Name: "probe.exe"}
	r := map[int]RawProc{12: {PID: 12, Born: 5, Exe: `C:\Users\Public\probe.exe`}}
	d.observe([]Proc{p}, r, 1003, 301)
	d.updateMetrics(1004, map[int]int{12: 1}, true, nil, false)
	d.observe([]Proc{p}, r, 1006, 304)
	d.observe(nil, nil, 1009, 0)
	if countKind(d, "launch") != 1 || countKind(d, "network") != 1 || countKind(d, "return") != 1 || d.summary().Unread != 2 {
		t.Fatal(d.record.Events)
	}
}
func TestDefenseTCP(t *testing.T) {
	out := map[int]int{}
	v4 := make([]byte, 28)
	v4[0] = 1
	v4[4] = 5
	v4[16] = 127
	v4[24] = 77
	if !countTCP(v4, false, out) || len(out) != 0 {
		t.Fatal("loopback")
	}
	v4[16] = 8
	if !countTCP(v4, false, out) || out[77] != 1 {
		t.Fatal(out)
	}
	v6 := make([]byte, 60)
	binary.LittleEndian.PutUint32(v6, 1)
	v6[52] = 5
	v6[28] = 0x20
	v6[29] = 0x01
	v6[56] = 80
	if !countTCP(v6, true, out) || out[80] != 1 || countTCP(v6[:55], true, out) {
		t.Fatal(out)
	}
}
func TestDefenseHistory(t *testing.T) {
	d := freshGuard(t)
	now := time.Now().Unix()
	d.add(now, 1, "clip", "warn", "", nil)
	seq := d.record.Next
	for i := 0; i < 800; i++ {
		d.add(now, 0, "launch", "test", "", nil)
	}
	if len(d.record.Events) != 500 || d.summary().Unread != 1 {
		t.Fatal("retention")
	}
	d.add(now, 2, "wallet", "warn2", "", nil)
	if !d.ack(seq) || d.summary().Unread != 1 || d.ack(999999) {
		t.Fatal("ack range")
	}
	d.flush()
	var other defense
	other.init(d.path)
	if other.summary().Unread != 1 || other.record.Read != seq || other.blocked {
		t.Fatal("restart")
	}
	if err := os.WriteFile(d.path, []byte("{"), 0600); err != nil {
		t.Fatal(err)
	}
	var damaged defense
	damaged.init(d.path)
	damaged.flush()
	if data, _ := os.ReadFile(d.path); !damaged.blocked || string(data) != "{" {
		t.Fatal("corrupt file overwritten")
	}
}
func TestDefenseClip(t *testing.T) {
	a := clipSwitch{pid: 8, at: time.Now()}
	b := clipSwitch{pid: 20, at: a.at.Add(500 * time.Millisecond)}
	if !clipRisk(a, b, 8) || clipRisk(b, a, 8) || clipRisk(a, a, 8) || clipRisk(a, b, 20) {
		t.Fatal("owner heuristic")
	}
	b.at = b.at.Add(2 * time.Second)
	if clipRisk(a, b, 8) {
		t.Fatal("delayed user copy")
	}
}
func TestDefenseWallet(t *testing.T) {
	d := freshGuard(t)
	dir := t.TempDir()
	file := filepath.Join(dir, "main.js")
	if err := os.WriteFile(file, []byte("original"), 0600); err != nil {
		t.Fatal(err)
	}
	old, n, err := walletDigest(dir, 0)
	if err != nil || n != 1 {
		t.Fatal(n, err)
	}
	d.verifyWallet("wallet", old, n, err, 1000)
	if err := os.WriteFile(file, []byte("modified"), 0600); err != nil {
		t.Fatal(err)
	}
	changed, n, err := walletDigest(dir, 0)
	d.verifyWallet("wallet", changed, n, err, 1010)
	if old == changed || d.record.WalletHashes["wallet"] != old || d.summary().Unread != 1 {
		t.Fatal("baseline replaced")
	}
	d.compare(surface{items: map[string]string{}, findings: []string{"Example"}, partial: true}, "В норме", 1020)
	if d.summary().Finding == "" || d.record.WalletHashes["wallet"] != old {
		t.Fatal("partial inventory")
	}
	d.compare(surface{items: map[string]string{"Запуск · app": "fingerprint"}, partial: true}, "Проблема", 1030)
	if countKind(d, "av") != 1 || countKind(d, "startup") != 1 {
		t.Fatal(d.record.Events)
	}
}
func TestDefenseActualSensors(t *testing.T) {
	if testing.Short() {
		t.Skip()
	}
	idle := inputIdle()
	m, ok := connections()
	_, logOK := latestDefender(time.Now().Unix() - 3600)
	t.Logf("idle %d net %v programs %d av %s events %v", idle, ok, len(m), antivirusStatus(), logOK)
	if idle < 0 || !ok || !logOK {
		t.Error("one or more sensors are unavailable")
	}
	if strings.TrimSpace(antivirusStatus()) == "" {
		t.Error("missing AV status")
	}
}
func TestDefenseLiveFileNotification(t *testing.T) {
	d := freshGuard(t)
	root := filepath.Join(t.TempDir(), "Default", "Extensions")
	path := filepath.Join(root, "nkbihfbeogaeaoehlefnkodbefgpgknn", "1.2.3_0", "sample.js")
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("original"), 0600); err != nil {
		t.Fatal(err)
	}
	d.record.WalletHashes = map[string]string{"Chrome · Default · MetaMask · 1.2.3_0": "baseline"}
	d.watchRoots = make(chan []string, 1)
	d.rescan = make(chan bool, 1)
	done := make(chan bool)
	go func() { d.watchExtensions(); close(done) }()
	defer func() { d.watchRoots <- nil; <-done }()
	d.watchRoots <- []string{root}
	for i := 0; i < 50 && d.summary().Watchers != 1; i++ {
		time.Sleep(20 * time.Millisecond)
	}
	for i := 0; i < 15 && d.summary().Unread == 0; i++ {
		if err := os.WriteFile(path, []byte("modified"), 0600); err != nil {
			t.Fatal(err)
		}
		time.Sleep(80 * time.Millisecond)
	}
	if d.summary().Unread == 0 || len(d.rescan) == 0 {
		t.Fatal("no wallet event")
	}
}

func TestGuardJournalOutlivesWindow(t *testing.T) {
	d := freshGuard(t)
	now := time.Now().Unix()
	for i := 0; i < 1100; i++ {
		d.add(now, 0, "launch", "test", "", nil)
	}
	d.flush()
	path := filepath.Join(filepath.Dir(d.path), "journal.jsonl")
	journal := readLog[defenseEvent](path, 2000)
	if len(journal) != 1101 || len(d.record.Events) != 500 || journal[0].ID != 1 || journal[1100].ID != 1101 || d.view.Issue != "" {
		t.Fatal(len(journal), d.view.Issue)
	}
	var other defense
	other.init(d.path)
	other.flush()
	if got := readLog[defenseEvent](path, 2000); len(got) != 1102 || got[1101].ID != 1102 {
		t.Fatal("unexpected replay", len(got))
	}
	if err := appendGuardJournal(filepath.Dir(d.path), journal[:1], 1); err != nil {
		t.Fatal(err)
	}
	// readLog(path) reads both segments, oldest first.
	all := readLog[defenseEvent](path, 2000)
	if len(readLog[defenseEvent](path+".prev", 2000)) != 1102 || len(all) != 1103 || all[1102].ID != 1 {
		t.Fatal("rotation", len(all))
	}
	if err := appendGuardJournal(filepath.Dir(d.path), journal[1:2], 1); err != nil {
		t.Fatal(err)
	}
	if got := readLog[defenseEvent](path, 10); len(got) != 2 || got[0].ID != 1 || got[1].ID != 2 {
		t.Fatal("second rotation", len(got))
	}
}
func TestGuardImportsWindowAndRejectsLinks(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "history.json")
	old := defenseRecord{Next: 999, Events: []defenseEvent{{ID: 998}, {ID: 999}}}
	if err := atomicFile(path, old); err != nil {
		t.Fatal(err)
	}
	var d defense
	d.init(path)
	d.flush()
	journal := filepath.Join(dir, "journal.jsonl")
	rows := readLog[defenseEvent](journal, 10)
	if len(rows) != 3 || rows[0].ID != 998 || rows[2].ID != 1000 {
		t.Fatal("history migration", len(rows))
	}
	if err := os.Link(journal, filepath.Join(dir, "another")); err != nil {
		t.Skip(err)
	}
	if err := appendGuardJournal(dir, rows, 1024); err == nil {
		t.Fatal("wrote hardlink")
	}
}
