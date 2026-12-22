package main

import (
	"encoding/binary"
	"fmt"
	"golang.org/x/sys/windows"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
	"unicode/utf16"
)

func TestGuardCoverageSchedule(t *testing.T) {
	now := time.Now().Unix()
	ok := coverageReport{Prefs: coveragePrefs{Enabled: true}, AV: scanState{Active: true, Installed: true, StatusOK: true, At: now}}
	if !shouldRequestFull(ok, now, 1800, true, true) {
		t.Fatal("overdue")
	}
	if shouldRequestFull(ok, now, 1799, true, true) || shouldRequestFull(ok, now, 1800, false, true) || shouldRequestFull(ok, now, 1800, true, false) {
		t.Fatal("idle guard")
	}
	for i := range 10 {
		s := ok
		switch i {
		case 0:
			s.Prefs.Enabled = false
		case 1:
			s.AV.Installed = false
		case 2:
			s.AV.Running = true
		case 3:
			s.AV.Active = false
		case 4:
			s.Paused = true
		case 5:
			s.AV.LastFull = now - 60
		case 6:
			s.AV.LastTask = now - 80000
		case 7:
			s.Prefs.LastRequest = now - 1
		case 8:
			s.AV.At = now - 125
		case 9:
			s.Busy = true
		}
		if shouldRequestFull(s, now, 4000, true, true) {
			t.Fatal(i)
		}
	}
	ok.AV.LastFull = now - 600
	ok.Prefs.NextIdle = true
	if !shouldRequestFull(ok, now, 4000, true, true) {
		t.Fatal("manual next idle")
	}
	if contentStage(false, true, false, 300) != "" || contentStage(false, true, false, 299) == "" || contentStage(false, true, false, -1) == "" || contentStage(false, false, false, 2000) == "" || contentStage(false, true, true, 2000) == "" || contentStage(true, true, false, 2000) == "" {
		t.Fatal("worker gates")
	}
	if !highLoad(systemSample{}, systemSample{}) || highLoad(systemSample{100, 110, 30}, systemSample{190, 200, 40}) || !highLoad(systemSample{100, 110, 30}, systemSample{110, 200, 40}) {
		t.Fatal("cpu")
	}
}
func TestGuardCoverageTarget(t *testing.T) {
	path := "V:\\some\\links\\demo"
	if directTarget(path, "..\\original", true) != "V:\\some\\original" || directTarget(path, "\\??\\E:\\test", false) != "E:\\test" {
		t.Fatal("local")
	}
	for _, p := range []string{"\\\\host\\share", "\\??\\UNC\\host", "V:\\a:stream", "V:\\temp\\..\\x", "\\??\\Global\\V:\\test", "V:\\trailing.", "V:relative", "V:\\a\\b \\"} {
		if directTarget(path, p, false) != "" {
			t.Errorf("unsafe %q", p)
		}
	}
	if directTarget(path, "\\\\host\\share", true) != "" || directTarget(path, "/root", true) != "" {
		t.Fatal("nonrelative")
	}
	var buf [100]byte
	le := binary.LittleEndian
	le.PutUint32(buf[:], 0xa000000c)
	link := utf16.Encode([]rune("..\\test"))
	le.PutUint16(buf[4:], uint16(12+2*len(link)))
	le.PutUint16(buf[10:], uint16(2*len(link)))
	le.PutUint32(buf[16:], 1)
	for i, c := range link {
		le.PutUint16(buf[20+i*2:], c)
	}
	if dest, rel := decodeRedirect(buf[:]); !rel || dest != "..\\test" {
		t.Fatal(dest)
	}
	for i := 0; i < 20+2*len(link); i++ {
		if dest, _ := decodeRedirect(buf[:i]); dest != "" {
			t.Fatal("truncation", i)
		}
	}
	denied := map[string]bool{"v:\\protected": true}
	if !beneathDenied("V:\\Protected\\sub\\tool.exe", denied) || beneathDenied("V:\\Protected2\\tool.exe", denied) {
		t.Fatal("descendant")
	}
}
func TestCoverageLiveMetadata(t *testing.T) {
	root := t.TempDir()
	name := filepath.Join(root, "sample.js")
	if os.WriteFile(name, []byte("const answer=42"), 0600) != nil {
		t.Fatal("write")
	}
	dir := filepath.Join(root, "inner")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	f, e := os.Open(root)
	if e != nil {
		t.Fatal(e)
	}
	defer f.Close()
	h, e := minimalDirectory(windows.Handle(f.Fd()), "inner")
	if e != nil {
		t.Fatal(e)
	}
	defer windows.CloseHandle(h)
	audit := &driveAudit{reduced: map[windows.Handle]bool{h: true}, busy: func() bool { return false }}
	w := volumeWalk{audit: audit}
	n, e := w.readDirectory(h, make([]byte, 65536))
	if n == 0 && e != windows.ERROR_NO_MORE_FILES {
		t.Fatal("reduced read", e)
	}
	audit.Counts = map[string]int{}
	audit.denied = map[string]bool{}
	testVol := fixedVolume{root + "\\", root}
	audit.drive = testVol
	var progress atomic.Uint64
	v := measureDrive(testVol, &progress, nil, audit)
	if v.Files != 1 || v.Skipped != 0 || len(audit.jobs) != 1 {
		t.Fatal(v, len(audit.jobs))
	}
	if !strings.EqualFold(audit.jobs[0].path, name) {
		t.Fatal("path lost")
	}
	volumes, _ := localVolumes()
	for _, d := range volumes {
		if strings.HasPrefix(lower(name), lower(d.path)) {
			h, e := directOpen(d, name, true)
			if e != nil {
				t.Fatal("direct read", e)
			}
			windows.CloseHandle(h)
			if os.Getenv("PULSE_COVERAGE_LIVE") == "1" {
				var scanner bufferScanner
				defer scanner.close()
				note, alert := scanner.inspect(fileJob{drive: d, path: name})
				if note != "" || alert {
					t.Fatal(note)
				}
			}
			return
		}
	}
	t.Skip("temp volume not fixed")
}

func TestCoverageAPI(t *testing.T) {
	dir := t.TempDir()
	m := newMonitor(dir, t.TempDir())
	m.defense.init(filepath.Join(dir, "Guard", "history.json"))
	m.coverage.init(dir, &m.defense)
	ep := endpoint{Port: 44201, Key: strings.Repeat("v", 64)}
	handler := ep.handler(m)
	for _, tc := range []struct {
		path, data string
		auth       bool
		want       int
	}{
		{"coverage", "", false, 401}, {"coverage", "", true, 200},
		{"coverage", "{\"Action\":\"enable\"}", false, 401},
		{"coverage", "{\"Action\":\"enable\",\"Command\":\"x\"}", true, 400},
		{"coverage", "{\"Action\":\"unsupported\"}", true, 400},
		{"coverage", "{\"Action\":\"decline\"}", true, 200},
		{"coverage/details", "{\"Offset\":-1}", true, 400},
		{"coverage/details", "{}", false, 401},
	} {
		method := "GET"
		if tc.data != "" {
			method = "POST"
		}
		req := httptest.NewRequest(method, ep.url()+"/api/"+tc.path, strings.NewReader(tc.data))
		if tc.auth {
			req.Header.Set("X-Pulse", ep.Key)
		}
		out := httptest.NewRecorder()
		handler.ServeHTTP(out, req)
		if out.Code != tc.want {
			t.Fatal(tc, out.Code)
		}
	}
	var g coverageGuard
	g.init(dir, &m.defense)
	if !g.view.Prefs.Asked || g.view.Prefs.Enabled {
		t.Fatal("decline not persisted")
	}
	vols, _ := localVolumes()
	if len(vols) == 0 {
		t.Skip("no fixed drives")
	}
	d := vols[0]
	a := g.begin(d)
	row := coverageRow{Kind: "direct", Path: d.path + "link"}
	a.linkChange(&row, "old")
	if a.Changes != 0 {
		t.Fatal("first baseline")
	}
	a.add(row)
	for i := 0; i < 101; i++ {
		a.problem(fmt.Sprintf("%sblocked%d", d.path, i), "open", windows.STATUS_ACCESS_DENIED)
	}
	g.finish(a, Volume{At: 1, Skipped: 102})
	result := g.details(coverageQuery{Drive: d.path, Kind: "denied", Query: "BLOCKED", Offset: 80})
	if result.Total != 101 || len(result.Rows) != 21 {
		t.Fatal("paging", result.Total, len(result.Rows))
	}
	b := g.begin(d)
	b.linkChange(&row, "old")
	if b.Changes != 0 {
		t.Fatal("unchanged")
	}
	b.linkChange(&row, "new")
	if b.Changes != 1 || row.Change == "" {
		t.Fatal("redirection not noticed")
	}
}

func TestCoverageQueueAndLaunch(t *testing.T) {
	a := driveAudit{}
	for i := range maxDriveQueue + 2 {
		b := make([]byte, 0, 20)
		for _, c := range []byte("job.js") {
			b = append(b, c, 0)
		}
		a.candidate("V:\\scripts", volumeRecord{changed: uint64(i + 1), raw: b})
	}
	if len(a.jobs) != maxDriveQueue || a.Deferred != 2 || a.jobs[0].at != 3 {
		t.Fatal("bad bounded queue", a.Deferred, a.jobs[0].at)
	}
	dir := t.TempDir()
	d := new(defense)
	d.init(filepath.Join(dir, "Guard", "history.json"))
	g := new(coverageGuard)
	g.init(dir, d)
	drive := fixedVolume{"V:\\", "fake"}
	g.inspectLaunch(behavior{path: "V:\\closed\\demo.exe"})
	g.inspectLaunch(behavior{path: "V:\\other\\demo.exe"})
	scan := g.begin(drive)
	scan.problem("V:\\closed", "open", windows.STATUS_ACCESS_DENIED)
	g.finish(scan, Volume{At: 1, Skipped: 1})
	if len(g.launches) != 1 || len(g.initial) != 0 || g.view.Dropped != 0 {
		t.Fatal("early launch lost")
	}
	if request := g.configure("next"); request == nil {
		t.Fatal("automatic scan before setup")
	}
}
func TestCoverageWindowsProvider(t *testing.T) {
	if os.Getenv("PULSE_COVERAGE_LIVE") != "1" {
		t.Skip("optional read-only Windows checks")
	}
	if path := os.Getenv("PULSE_TEST_PACKAGE"); path != "" && registeredPackage(path) == "" {
		t.Fatal("no package match")
	}
	if s := readScanState(); s.At == 0 || !s.StatusOK || !s.Available {
		t.Fatal("provider unavailable", s)
	}
	// Construct an in-memory definition. Never register or invoke it in tests.
	create, _, ok := strings.Cut(installAction, "[void]$root.RegisterTaskDefinition")
	if !ok {
		t.Fatal("script changed")
	}
	_, check, ok := strings.Cut(taskBase, "$valid=$false")
	if !ok {
		t.Fatal("task identity")
	}
	script := taskBase + "\n$t=$null\n" + create + "\n$t=[pscustomobject]@{ Definition=$d; Enabled=$true }\n" + check + "\nif(!$valid){exit 10};$a.Arguments='other';$valid=$false\n" + check + "\nif($valid){exit 11}"
	if _, e := runSystemQuery(script); e != nil {
		t.Fatal("definition", e)
	}
}
