package main

import (
	"context"
	"encoding/binary"
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestDeclaredCachePaths(t *testing.T) {
	root := t.TempDir()
	s := Space{Path: root, Kind: "external"}
	p := filepath.Join(root, ".pytest_cache")
	if err := os.Mkdir(p, 0700); err != nil {
		t.Fatal(err)
	}
	if cacheCandidatePath(s, p) {
		t.Fatal("ordinary external folder")
	}
	useProfile(t, localProfile{Locations: []dataLocation{{Path: root, Caches: []string{".pytest_cache"}}}})
	if !cacheCandidatePath(s, p) {
		t.Fatal("configured location missing")
	}
}
func TestDisposablePytest(t *testing.T) {
	root := t.TempDir()
	src := filepath.Join(root, "test_case.py")
	if err := os.WriteFile(src, []byte("def test_case(): pass"), 0600); err != nil {
		t.Fatal(err)
	}
	const nodes = "v\\cache\\nodeids"
	const failures = "v\\cache\\lastfailed"
	for _, tt := range []struct {
		rel, content string
		ok           bool
	}{
		{nodes, `["test_case.py::test_case"]`, true},
		{nodes, `["gone.py::test_case"]`, false},
		{nodes, `["x/../test_case.py::test_case"]`, false},
		{nodes, `["../test_case.py::test_case"]`, false},
		{nodes, `["test_case.py:alt.py::test_case"]`, false},
		{nodes, "[]", false},
		{failures, "{}", true},
		{failures, `{"test_case.py::test_case":true}`, false},
		{"README.md", "modified", false},
		{"v\\cache\\custom", "{}", false},
	} {
		path := filepath.Join(root, "entry")
		if err := os.WriteFile(path, []byte(tt.content), 0600); err != nil {
			t.Fatal(err)
		}
		entry, err := inspectCacheObject(path, false, false)
		if err != nil {
			t.Fatal(err)
		}
		ok := verifyPytest(t.Context(), root, tt.rel, entry)
		entry.Close()
		if ok != tt.ok {
			t.Errorf("%s %q accepted: %t", tt.rel, tt.content, ok)
		}
	}
}

func TestDisposableHash(t *testing.T) {
	for src, want := range map[string]uint64{"": 0x257a38c9ed8ef1ba, "print(4)": 0x991a35ec7e89cd83} {
		if got := pycSourceHash(0x0a0d0dcb, []byte(src)); got != want {
			t.Fatalf("pyc hash: got %x want %x", got, want)
		}
	}
}

func cacheFixture(t *testing.T, hash bool) (Space, string, string, string) {
	t.Helper()
	root := t.TempDir()
	cache := filepath.Join(root, "__pycache__")
	if err := os.Mkdir(cache, 0700); err != nil {
		t.Fatal(err)
	}
	src := filepath.Join(root, "case_test.py")
	file := filepath.Join(cache, "case_test.cpython-312.pyc")
	code := []byte("print(4)")
	if err := os.WriteFile(src, code, 0600); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(src)
	if err != nil {
		t.Fatal(err)
	}
	body := make([]byte, 1920)
	le := binary.LittleEndian
	le.PutUint32(body, 0x0a0d0dcb)
	if hash {
		le.PutUint32(body[4:], 3)
		le.PutUint64(body[8:], 0x991a35ec7e89cd83)
	} else {
		le.PutUint32(body[8:], uint32(info.ModTime().Unix()))
		le.PutUint32(body[12:], uint32(info.Size()))
	}
	body[16] = 0xe3
	if err := os.WriteFile(file, body, 0600); err != nil {
		t.Fatal(err)
	}
	return Space{Path: root, Kind: "project"}, cache, src, file
}

func TestDisposableConfirmBytecode(t *testing.T) {
	for _, hash := range []bool{false, true} {
		s, cache, src, file := cacheFixture(t, hash)
		old := time.Now().Add(48 * time.Hour)
		got, err := checkDisposable(t.Context(), s, cache, old)
		if err != nil || got.Bytes != 1920 || got.Files != 1 || got.Allocated <= 0 || got.Reason == "" {
			dir, errDir := inspectCacheObject(cache, true, false)
			if errDir == nil {
				dir.Close()
			}
			f, errFile := inspectCacheObject(file, false, false)
			if errFile == nil {
				f.Close()
			}
			py, errSrc := inspectCacheObject(src, false, true)
			if errSrc == nil {
				py.Close()
			}
			t.Fatalf("valid candidate rejected: check=%+v err=%v dir=%v file=%v source=%v", got, err, errDir, errFile, errSrc)
		}
		if _, err = checkDisposable(t.Context(), s, cache, time.Now()); err == nil {
			t.Fatal("recent cache approved")
		}
		if err = os.WriteFile(src, []byte("print(44)"), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err = checkDisposable(t.Context(), s, cache, old); err == nil {
			t.Fatal("changed source approved")
		}
	}
}

func TestDisposableReject(t *testing.T) {
	for _, tc := range []string{"hardlink", "source_link", "unknown", "mixed", "missing", "busy", "invalid", "external", "nested", "ads_file", "ads_dir", "pytest", "cancelled", "metadata", "duplicate"} {
		t.Run(tc, func(t *testing.T) {
			s, cache, src, file := cacheFixture(t, true)
			ctx, cancel := context.WithCancel(t.Context())
			defer cancel()
			var err error
			switch tc {
			case "hardlink":
				err = os.Link(file, filepath.Join(s.Path, "hardlink.pyc"))
			case "source_link":
				err = os.Link(src, filepath.Join(s.Path, "alias.py"))
			case "unknown":
				err = os.WriteFile(filepath.Join(cache, "records.csv"), []byte("1,2"), 0600)
			case "mixed":
				err = os.WriteFile(filepath.Join(cache, "numba.nbc"), []byte("test"), 0600)
			case "missing":
				err = os.Remove(src)
			case "busy":
				var held *os.File
				held, err = os.Open(file)
				if err == nil {
					defer held.Close()
				}
			case "invalid":
				err = os.WriteFile(file, make([]byte, 2000), 0600)
			case "external":
				s.Kind = "external"
			case "nested":
				err = os.Mkdir(filepath.Join(cache, "more"), 0700)
			case "ads_file":
				err = os.WriteFile(file+":private", []byte("x"), 0600)
			case "ads_dir":
				err = os.WriteFile(cache+":private", []byte("x"), 0600)
			case "pytest":
				old := cache
				cache = filepath.Join(s.Path, ".pytest_cache")
				err = os.Rename(old, cache)
			case "cancelled":
				cancel()
			case "metadata":
				s.Path = cache
			case "duplicate":
				err = os.WriteFile(filepath.Join(cache, "case_test.cpython-312.pyc.bak"), []byte("x"), 0600)
			}
			if err != nil {
				t.Fatal(err)
			}
			got, err := checkDisposable(ctx, s, cache, time.Now().Add(48*time.Hour))
			if err == nil || got != (CacheCheck{}) {
				t.Fatalf("unsafe result %+v", got)
			}
			if tc == "cancelled" && !errors.Is(err, context.Canceled) {
				t.Fatalf("missing cancellation: %v", err)
			}
		})
	}
}
