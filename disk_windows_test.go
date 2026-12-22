package main

import (
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"
)

func diskFixture(t *testing.T, root, path string, size int) {
	t.Helper()
	name := filepath.Join(root, path)
	if err := os.MkdirAll(filepath.Dir(name), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(name, make([]byte, size), 0600); err != nil {
		t.Fatal(err)
	}
}

func TestDiskUniqueRootsAndCategories(t *testing.T) {
	home := t.TempDir()
	proj := filepath.Join(home, `Desktop\Сборщик`)
	sub := filepath.Join(proj, "child")
	for path, n := range map[string]int{
		`node_modules\npm\package.json`: 51,
		`.venv\Lib\python.exe`:          21,
		`data\cacheable.db-wal`:         11,
		`data\prices.csv`:               6,
		`logs\today.jsonl`:              5,
		`.cache\stats.json`:             7,
		`readme.txt`:                    8,
		`child\data.json`:               9,
	} {
		diskFixture(t, proj, path, n)
	}
	diskFixture(t, home, `.codex\thread_history_1.sqlite`, 40)
	diskFixture(t, home, `.codex\sessions\2026\rollout-123.jsonl`, 30)
	diskFixture(t, home, `.codex\plugins\cache\tool\1.0\settings.json`, 20)
	diskFixture(t, home, `.codex\cache\models.json`, 10)
	diskFixture(t, home, `.cache\codex-runtimes\deps\runtime.exe`, 14)
	pkg := filepath.Join(home, `AppData\Local\Packages\OpenAI.Codex_test\LocalCache`)
	diskFixture(t, pkg, `Local\SampleApp\example.sqlite`, 65)
	diskFixture(t, pkg, `Roaming\Codex\web\Codex\Default\Code Cache\v8\file`, 35)
	diskFixture(t, home, `AppData\Local\SampleApp\example.sqlite`, 65)
	diskFixture(t, home, `AppData\Roaming\Codex\web\Codex\Default\Code Cache\v8\file`, 35)
	diskFixture(t, home, `Desktop\irrelevant.txt`, 500)
	done, total := -1, 0
	roots := []string{home, filepath.Dir(proj), sub, proj, strings.ToUpper(proj), filepath.Join(home, `AppData\Local\SampleApp`)}
	rows := scanDisk(home, roots, func(i, n int, _ string) {
		if i < done || n < i {
			t.Fatal("bad progress")
		}
		done, total = i, n
	})
	if done != total || total == 0 {
		t.Fatalf("progress %d / %d", done, total)
	}
	var sums Space
	byPath := map[string]Space{}
	for _, s := range rows {
		if s.Skipped != 0 || s.Updated <= 0 || len(s.Top) == 0 {
			t.Errorf("incomplete %+v", s)
		}
		if s.Cache+s.Deps+s.Data+s.Logs > s.Bytes {
			t.Errorf("overlap %+v", s)
		}
		byPath[s.Path] = s
		sums.Bytes += s.Bytes
		sums.Cache += s.Cache
		sums.Deps += s.Deps
		sums.Data += s.Data
		sums.Logs += s.Logs
	}
	if sums.Bytes != 332 || sums.Cache != 52 || sums.Deps != 106 || sums.Data != 131 || sums.Logs != 35 {
		t.Errorf("wrong totals %+v", sums)
	}
	if byPath[proj].Bytes != 109 || byPath[sub].Bytes != 9 || byPath[proj].Files != 7 {
		t.Errorf("wrong project rows %+v", rows)
	}
	if byPath[filepath.Join(pkg, `Local\SampleApp`)].Kind != "desktop" {
		t.Error("missing LocalCache app")
	}
}

func TestDiskTopAndLimit(t *testing.T) {
	home := t.TempDir()
	proj := filepath.Join(home, "example")
	for n := 1; n <= 19; n++ {
		diskFixture(t, proj, fmt.Sprintf("data-%d.json", n), n)
	}
	rows := scanDisk(home, []string{proj}, nil)
	if len(rows) != 1 || len(rows[0].Top) != 10 || rows[0].Files != 19 {
		t.Fatalf("unexpected rows %+v", rows)
	}
	for i, entry := range rows[0].Top {
		if entry.Bytes != int64(19-i) || entry.Kind != "data" || entry.Updated <= 0 || !filepath.IsAbs(entry.Path) {
			t.Errorf("entry %d: %+v", i, entry)
		}
	}
	w := diskWalk{remaining: 5, deadline: time.Now().Add(time.Second)}
	var s Space
	w.visit(&s, proj, "", 0)
	if s.Files != 5 || s.Skipped == 0 {
		t.Errorf("limit not reported %+v", s)
	}
}

func TestDiskIgnoresSymlinks(t *testing.T) {
	home := t.TempDir()
	proj := filepath.Join(home, "project")
	other := filepath.Join(home, "other")
	diskFixture(t, proj, "main.go", 2)
	diskFixture(t, other, `sensitive\data.db`, 1024)
	link := filepath.Join(proj, "linked")
	if err := os.Symlink(other, link); err != nil {
		// Directory junctions don't require the Windows symlink privilege.
		ps := filepath.Join(os.Getenv("SystemRoot"), `System32\WindowsPowerShell\v1.0\powershell.exe`)
		cmd := exec.Command(ps, "-NoProfile", "-NonInteractive", "-Command",
			"New-Item -ItemType Junction -Path $env:PULSE_TEST_LINK -Target $env:PULSE_TEST_TARGET -ErrorAction Stop")
		cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true}
		cmd.Env = append(os.Environ(), "PULSE_TEST_LINK="+link, "PULSE_TEST_TARGET="+other)
		if err := cmd.Run(); err != nil {
			t.Skip("junction unavailable", err)
		}
	}
	rows := scanDisk(home, []string{proj, filepath.Join(link, "sensitive")}, nil)
	if len(rows) != 1 || rows[0].Skipped == 0 || rows[0].Bytes != 2 {
		t.Fatalf("unexpected rows %+v", rows)
	}
}

func TestDiskRootSafety(t *testing.T) {
	home := `C:\Users\example`
	for _, bad := range []string{home, `C:\`, `C:\Windows\System32`, `C:\Users\example\Desktop`,
		`C:\Users\example\Documents`, `C:\Users\example\AppData\Local`, `Q:\Sandbox\Codex\Chats`,
		`\\server\share\app`, `\\?\C:\Users\example\Desktop`, `..\relative`} {
		if diskProjectAllowed(bad, home) {
			t.Errorf("allowed unsafe path: %q", bad)
		}
	}
	if !diskProjectAllowed(home+`\AppData\Local\MyCollector`, home) {
		t.Error("an explicit app folder should be selectable")
	}
}

func TestDiskCompressedRollout(t *testing.T) {
	if diskFile("rollout-2026-07-14-abc.jsonl.zst") != "logs" {
		t.Error("compressed chat archives should be counted as logs")
	}
}

func TestDiskLinkedDataPinsRemainExternal(t *testing.T) {
	const home = "C:\\Users\\demo"
	owner := filepath.Join(home, "Desktop", "SampleApp")
	const researchHome = "R:\\Linked"
	useProfile(t, localProfile{Locations: []dataLocation{{Path: researchHome, Owner: owner}}})
	nested := filepath.Join(researchHome, "temp", "sub")
	child := filepath.Join(nested, "profiles")
	other := researchHome + "-sandbox"
	// Simulate availability of D:\ data without inspecting a user's disk.
	local := func(p string) bool {
		return p == owner || p == other || externalLocation(p)
	}
	for _, tc := range []struct {
		name   string
		pins   []string
		wanted []string
	}{
		{"unrelated", []string{other}, []string{researchHome}},
		{"child alone", []string{child}, []string{researchHome}},
		{"standalone subtree", []string{child, nested, strings.ToUpper(child)}, []string{researchHome}},
		{"standalone root", []string{nested, strings.ToLower(researchHome)}, []string{researchHome}},
		{"owner and pins", []string{child, researchHome, owner, nested, other}, []string{researchHome}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			plans, seen := diskPlansFor(home, tc.pins, local)
			for _, parent := range tc.wanted {
				if !seen[lower(parent)] {
					t.Errorf("missing external path %q", parent)
				}
			}
			if includes(tc.pins, other) && !seen[lower(other)] {
				t.Fatal("lookalike project disappeared")
			}
			count := 0
			for _, p := range plans {
				if p.Path == owner || p.Path == other {
					if p.Kind != "project" {
						t.Errorf("wrong project kind for %q", p.Path)
					}
					continue
				}
				count++
				if !includes(tc.wanted, p.Path) || p.Kind != "external" || blocked(p.Space, filepath.Join(p.Path, "test.csv"), home) == "" {
					t.Errorf("unexpected or writable plan %+v", p)
				}
				if includes(tc.pins, owner) && p.Owner != owner {
					t.Errorf("missing owner for %q", p.Path)
				}
			}
			if count != len(tc.wanted) {
				t.Errorf("got %d external plans, want %d", count, len(tc.wanted))
			}
		})
	}
}

func TestDiskStreaming(t *testing.T) {
	home := t.TempDir()
	proj := filepath.Join(home, "project")
	diskFixture(t, home, `.codex\history.sqlite`, 4)
	diskFixture(t, proj, "project.db", 12)
	var initial []Space
	rows := scanDiskStreaming(home, []string{proj}, nil, func(spaces []Space) {
		if initial == nil {
			initial = spaces
		}
	})
	if len(rows) != 2 || rows[0].Bytes != 12 || len(initial) != 1 || initial[0].Bytes != 4 {
		t.Errorf("partial snapshot changed during the scan: initial=%v final=%v", initial, rows)
	}
}

func TestDiskLocalInventory(t *testing.T) {
	if os.Getenv("PULSE_TEST_DISK") != "1" {
		t.Skip("opt-in scan")
	}
	home := os.Getenv("USERPROFILE")
	c := loadCatalog(home)
	start := time.Now()
	rows := scanDiskStreaming(home, c.Roots, nil, func(rows []Space) {
		t.Logf("%v, %d completed rows", time.Since(start), len(rows))
	})
	var all Space
	byKind := map[string]int64{}
	var skipped, empty int
	for _, s := range rows {
		if s.Cache+s.Deps+s.Data+s.Logs > s.Bytes || len(s.Top) > 10 {
			t.Fatal("inconsistent totals")
		}
		all.Bytes += s.Bytes
		all.Cache += s.Cache
		all.Files += s.Files
		skipped += s.Skipped
		if s.Files == 0 && s.Skipped > 0 {
			empty++
		}
		byKind[s.Kind] += s.Bytes
	}
	t.Logf("%v, %d rows, %d files, %d omitted entries/branches (%d empty rows), %d MiB logical, %d MiB caches, bytes=%v",
		time.Since(start), len(rows), all.Files, skipped, empty, all.Bytes>>20, all.Cache>>20, byKind)
}
