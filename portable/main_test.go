//go:build linux || darwin

package main

import (
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestLocalAPI(t *testing.T) {
	style.path = filepath.Join(t.TempDir(), "prefs")
	h := handler("127.0.0.1:8000", "key", func() {})
	for _, test := range []struct {
		path, key, method, body string
		code                    int
	}{
		{"/status", "", "GET", "", 403}, {"/status", "key", "GET", "", 200}, {"/stop", "key", "GET", "", 404},
		{"/settings", "key", "POST", `{"Scale":65}`, 400}, {"/settings", "key", "POST", `{"Scale":95,"Mint":true}`, 200},
		{"/settings", "key", "GET", "", 200}, {"/stop", "key", "POST", "", 200},
	} {
		req := httptest.NewRequest(test.method, "http://127.0.0.1:8000"+test.path, strings.NewReader(test.body))
		req.Header.Set("X-Pulse", test.key)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code != test.code {
			t.Fatal(test.path, w.Code)
		}
		req.Host = "example.test"
		w = httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code != 403 {
			t.Fatal("host")
		}
	}
	b, e := os.ReadFile(style.path)
	if e != nil || !strings.Contains(string(b), `"Mint":true`) {
		t.Fatal("settings")
	}
}
func TestGuard(t *testing.T) {
	if len(delta(map[string]string{"a": "1", "b": "3"}, map[string]string{"b": "4", "c": "2"})) != 3 {
		t.Fatal("startup")
	}
	if d, ok := disk("/", "/"); !ok || d.Used > d.Total {
		t.Fatal("disk")
	}
}
func TestProjects(t *testing.T) {
	base := t.TempDir()
	t.Setenv("CODEX_HOME", base)
	dir := filepath.Join(base, "sessions")
	if e := os.Mkdir(dir, 0700); e != nil {
		t.Fatal(e)
	}
	f := filepath.Join(dir, "rollout-test.jsonl")
	if e := os.WriteFile(f, []byte(`{"type":"session_meta","payload":{"cwd":"/sample"}}`), 0600); e != nil {
		t.Fatal(e)
	}
	if e := os.Symlink(f, filepath.Join(dir, "rollout-link.jsonl")); e != nil {
		t.Fatal(e)
	}
	collectCodex(base)
	if state.r.Skipped != 1 || state.r.Files != 1 || len(state.r.Projects) != 1 || state.r.Projects[0] != "/sample" {
		t.Fatal("sessions")
	}
}
