package main

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

func importanceFixture(t *testing.T) (*Monitor, string) {
	t.Helper()
	spaces, _, path := testProject(t)
	spaces[0].Name = "Проверка"
	m := &Monitor{dir: t.TempDir()}
	m.marks.load(m.dir)
	m.index.Spaces = spaces
	m.live.At = time.Now().Unix()
	return m, path
}

func TestImportanceMCPAndUserOwnership(t *testing.T) {
	m, path := importanceFixture(t)
	r := MarkRequest{Path: path, Level: "keep", Reason: "Единственный оригинал"}
	if _, err := m.setMark(r, true); err != nil {
		t.Fatal(err)
	}
	var persisted importanceStore
	persisted.load(m.dir)
	marks, problem, _ := persisted.snapshot()
	if problem != "" || len(marks) != 1 {
		t.Fatalf("read stored marks: %v %q", marks, problem)
	}
	got := marks[0]
	if got.Path != path || got.Level != r.Level || got.Reason != r.Reason || got.Project != "Проверка" || got.Source != "MCP" {
		t.Fatalf("stored mark: %+v", got)
	}
	_, _, revision := m.marks.snapshot()
	if _, err := m.setMark(r, true); err != nil {
		t.Fatal(err)
	}
	for _, level := range []string{"review", "rebuildable", "temporary", "remove"} {
		r.Level, r.Restore = level, "Восстановить из копии"
		if _, err := m.setMark(r, true); err == nil {
			t.Errorf("MCP weakened protection to %q", level)
		}
	}
	if list, _, rev := m.marks.snapshot(); rev != revision || len(list) != 1 || got != list[0] {
		t.Fatal("duplicate or forbidden request changed protection")
	}
	r.Level = "review"
	if _, err := m.setMark(r, false); err != nil {
		t.Fatal(err)
	}
	r.Level = "keep"
	if _, err := m.setMark(r, true); err == nil {
		t.Fatal("MCP overwrote a user decision")
	}
	if _, err := m.setMark(MarkRequest{Path: path, Level: "remove"}, false); err != nil {
		t.Fatal(err)
	}
	var after importanceStore
	after.load(m.dir)
	if marks, problem, _ := after.snapshot(); problem != "" || len(marks) != 0 {
		t.Fatalf("removing a label was not persisted: %+v %q", marks, problem)
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != "first" {
		t.Fatalf("editing a label affected the project file: %q %v", data, err)
	}
}

func TestImportanceSafetyBoundaries(t *testing.T) {
	m, path := importanceFixture(t)
	root := filepath.Dir(path)
	secret := filepath.Join(root, ".env.local")
	if err := os.WriteFile(secret, nil, 0600); err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{base(path), t.TempDir(), m.dir, root + "\\..\\" + base(root), path + ":stream", path + ".missing", secret} {
		if _, err := m.setMark(MarkRequest{Path: p, Level: "keep", Reason: "test"}, true); err == nil {
			t.Errorf("accepted untracked or protected path %q", p)
		}
	}
	for _, r := range []MarkRequest{
		{Path: path, Level: "rebuildable", Reason: "missing restoration method"},
		{Path: path, Level: "unknown", Reason: "invalid level"},
		{Path: path, Level: "keep", Reason: "  "},
		{Path: path, Level: "review", Reason: "hidden\u202etext"},
		{Path: path, Level: "review", Reason: strings.Repeat("ё", 201)},
	} {
		if _, err := m.setMark(r, false); err == nil {
			t.Errorf("accepted invalid request %+v", r)
		}
	}
	for _, level := range []string{"keep", "review", "rebuildable", "temporary"} {
		marks := []Mark{{Path: path, Level: level}}
		for _, p := range []string{root, strings.ToUpper(path), filepath.Join(path, "nested")} {
			if markBlocks(marks, p, false) != (level == "keep") || markBlocks(marks, p, true) != (level != "temporary") {
				t.Errorf("wrong protection for %q and %q", level, p)
			}
		}
		if markBlocks(marks, path+".other", true) {
			t.Fatalf("prefix collision with %q", path)
		}
	}
}

func TestImportanceReviewActivityAndBreakdown(t *testing.T) {
	m, path := importanceFixture(t)
	m.review.at = m.live.At
	m.review.items = []Candidate{
		{Path: path, Kind: "copy", Project: "Example", Bytes: 5, Allocated: 4096},
		{Path: filepath.Join(filepath.Dir(path), "cache"), Kind: "cache", Project: "Example", Bytes: 8000, Allocated: 8192},
	}
	if v := m.reviewSnapshot("example"); v.Eligible != 12288 || v.Copies != 4096 || v.Cache != 8192 || len(v.Candidates) != 2 {
		t.Fatalf("incorrect allocation or query: %+v", v)
	}
	if _, err := m.setMark(MarkRequest{Path: path, Level: "review", Reason: "check first"}, true); err != nil {
		t.Fatal(err)
	}
	if v := m.reviewSnapshot(""); v.Eligible != 8192 || v.Held != 1 || v.Copies != 0 {
		t.Fatalf("review mark failed to hold: %+v", v)
	}
	m.live.Procs = []Proc{{Kind: "project", Root: filepath.Dir(path)}}
	if v := m.reviewSnapshot(""); v.Eligible != 0 || v.Held != 2 {
		t.Fatalf("active project offered: %+v", v)
	}
	m.live.Procs = nil
	m.live.At = time.Now().Add(-time.Minute).Unix()
	if v := m.reviewSnapshot(""); v.Eligible != 0 || v.Held != 2 || v.Error == "" {
		t.Fatalf("stale live state accepted: %+v", v)
	}
}

// Use only the preview endpoint. No test in this file invokes the Shell.
func importancePreview(t *testing.T, m *Monitor, path string, reviewed bool, want int) *httptest.ResponseRecorder {
	t.Helper()
	body, err := json.Marshal(fileRequest{Paths: []string{path}, Reviewed: reviewed})
	if err != nil {
		t.Fatal(err)
	}
	resp := httptest.NewRecorder()
	m.fileAction(resp, httptest.NewRequest(http.MethodPost, "/api/preview", bytes.NewReader(body)))
	if resp.Code != want || (m.files.token != "") != (want == http.StatusOK) {
		t.Fatalf("preview status %d, want %d, has ticket %t", resp.Code, want, m.files.token != "")
	}
	return resp
}

func TestImportanceStaleForm(t *testing.T) {
	m, path := importanceFixture(t)
	_, _, old := m.marks.snapshot()
	if _, err := m.setMark(MarkRequest{Path: path, Level: "keep", Reason: "new protection"}, true); err != nil {
		t.Fatal(err)
	}
	if _, err := m.setMark(MarkRequest{Path: path, Level: "remove", Expected: &old}, false); err == nil {
		t.Fatal("stale form removed newer mark")
	}
	marks, _, _ := m.marks.snapshot()
	if !markBlocks(marks, path, false) {
		t.Fatal("lost protection")
	}
}

func TestImportancePreflightAndCorruption(t *testing.T) {
	m, path := importanceFixture(t)
	importancePreview(t, m, path, true, http.StatusBadRequest)
	importancePreview(t, m, path, false, http.StatusOK)
	if _, err := m.setMark(MarkRequest{Path: filepath.Dir(path), Level: "keep", Reason: "lock parent"}, true); err != nil {
		t.Fatal(err)
	}
	if m.files.token != "" {
		t.Fatal("new mark failed to invalidate open preview")
	}
	importancePreview(t, m, path, false, http.StatusBadRequest)
	if err := os.WriteFile(m.marks.file, []byte("["), 0600); err != nil {
		t.Fatal(err)
	}
	reopened := &Monitor{dir: m.dir, index: m.index}
	reopened.marks.load(reopened.dir)
	if _, problem, _ := reopened.marks.snapshot(); problem == "" {
		t.Fatal("corrupt mark store ignored")
	}
	importancePreview(t, reopened, path, false, http.StatusBadRequest)
	if _, err := reopened.setMark(MarkRequest{Path: path, Level: "keep", Reason: "test"}, false); err == nil {
		t.Fatal("corrupt mark store overwritten")
	}
}

func TestImportanceReviewedCachePreflight(t *testing.T) {
	m, _ := importanceFixture(t)
	s, dir, src, file := cacheFixture(t, true)
	// Both creation and modification times must be old enough.
	age := windows.NsecToFiletime(time.Now().Add(-48 * time.Hour).UnixNano())
	for _, path := range []string{file, dir} {
		h, err := windows.CreateFile(windows.StringToUTF16Ptr(path), windows.FILE_WRITE_ATTRIBUTES, volumeShare, nil, windows.OPEN_EXISTING, windows.FILE_FLAG_BACKUP_SEMANTICS, 0)
		if err != nil {
			t.Fatal(err)
		}
		err = windows.SetFileTime(h, &age, nil, &age)
		windows.CloseHandle(h)
		if err != nil {
			t.Fatal(err)
		}
	}
	s.cacheChecks = []string{dir}
	m.index.Spaces = []Space{s}
	m.review.items, m.review.partial = scanRecommendations(t.Context(), m.index.Spaces, m.dir)
	m.review.at = time.Now().Unix()
	if len(m.review.items) != 1 || m.review.partial {
		t.Fatalf("expected one cache, got %+v", m.review.items)
	}
	resp := importancePreview(t, m, dir, true, http.StatusOK)
	var plan struct {
		Estimated int64
		Verified  []Candidate
	}
	if err := json.Unmarshal(resp.Body.Bytes(), &plan); err != nil || plan.Estimated <= 0 || plan.Estimated != m.review.items[0].Allocated || len(plan.Verified) != 1 {
		t.Fatalf("incorrect verified estimate: %+v %v", plan, err)
	}
	if _, err := m.setMark(MarkRequest{Path: file, Level: "keep", Reason: "nested data"}, true); err != nil {
		t.Fatal(err)
	}
	importancePreview(t, m, dir, true, http.StatusBadRequest)
	importancePreview(t, m, dir, false, http.StatusBadRequest)
	if _, err := m.setMark(MarkRequest{Path: file, Level: "remove"}, false); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(src, []byte("print(44)"), 0600); err != nil {
		t.Fatal(err)
	}
	importancePreview(t, m, dir, true, http.StatusBadRequest)
}
