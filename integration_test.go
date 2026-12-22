package main

import (
	"encoding/json"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

func TestMain(m *testing.M) {
	// Windows may supply 8.3 aliases in TMP. Create test fixtures under
	// the real path, just as the app does with its system roots.
	if dir := os.TempDir(); dir != longSystemRoot(dir) {
		for _, name := range []string{"TMP", "TEMP"} {
			if e := os.Setenv(name, longSystemRoot(dir)); e != nil {
				panic(e)
			}
		}
	}
	os.Exit(m.Run())
}

func TestLocalRequests(t *testing.T) {
	ep := endpoint{Port: 44201, Key: strings.Repeat("a", 64)}
	m := newMonitor(t.TempDir(), t.TempDir())
	handler := ep.handler(m)
	for _, tc := range []struct {
		method, path, host, origin, key string
		code                            int
	}{
		{"GET", "/api/live", ep.host(), "", "", 401},
		{"GET", "/api/defense", ep.host(), "", "", 401},
		{"GET", "/api/defense", ep.host(), "", ep.Key, 200},
		{"POST", "/api/defense/read", ep.host(), "", "", 401},
		{"POST", "/api/defense/read", ep.host(), "", ep.Key, 400},
		{"GET", "/api/live", "bad.invalid", "", "", 403},
		{"GET", "/api/live", ep.host(), "https://bad.invalid", ep.Key, 403},
		{"GET", "/api/ping", ep.host(), "", ep.Key, 200},
		{"GET", "/api/live", ep.host(), "", ep.Key, 200},
		{"GET", "/api/volumes", ep.host(), "", "", 401},
		{"GET", "/api/volumes", ep.host(), "", ep.Key, 200},
		{"POST", "/api/volumes", ep.host(), "", ep.Key, 400},
		{"POST", "/api/guard", ep.host(), "", "", 401},
		{"POST", "/api/guard", ep.host(), "", ep.Key, 400},
		{"POST", "/api/guard", ep.host(), "https://bad.invalid", ep.Key, 403},
		{"GET", "/api/folder", ep.host(), "", ep.Key, 404},
		{"POST", "/api/scan", ep.host(), "", ep.Key, 200},
		{"POST", "/api/scan", ep.host(), ep.url(), "bad", 401},
	} {
		req := httptest.NewRequest(tc.method, ep.url()+tc.path, nil)
		req.Host = tc.host
		req.Header.Set("X-Pulse", tc.key)
		if tc.origin != "" {
			req.Header.Set("Origin", tc.origin)
		}
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		if w.Code != tc.code {
			t.Fatalf("%s %s: %d want %d", tc.method, tc.path, w.Code, tc.code)
		}
	}
}
func TestMCPBoundaries(t *testing.T) {
	m := newMonitor(t.TempDir(), t.TempDir())
	private := "private-do-not-reveal"
	m.live.Groups = []Group{{Root: private, Name: "demo", RAM: 1, Kind: "project"}}
	m.live.Procs = []Proc{{Root: private, Name: "demo", Kind: "project"}}
	m.live.Events = []Event{{Kind: "file", Name: private}}
	m.index.Spaces = []Space{{Path: private, Name: "demo", Skipped: 2}}
	m.index.Chats = []Chat{{Name: private}}
	for tool := range mcpTools {
		result, err := m.inspect(tool, "")
		if err != nil {
			t.Fatal(err)
		}
		b, _ := json.Marshal(result)
		if strings.Contains(string(b), private) {
			t.Fatal("MCP leaked folder or chat name")
		}
	}
	if _, err := m.inspect("unexpected", ""); err == nil {
		t.Fatal("unknown tool accepted")
	}
	var request message
	request.Method = "tools/call"
	request.Params.Name = "resource_summary"
	request.Params.Arguments = obj{"x": "test"}
	if _, code, _ := handleMCP("", request); code != -32602 {
		t.Fatal("unknown arguments accepted")
	}
}
func TestProjectAliases(t *testing.T) {
	if projectTitle("Q:\\Sandbox\\Codex\\Chats\\2026-10-01\\rf") == projectTitle("Q:\\Sandbox\\Codex\\Chats\\2026-11-02\\rf") {
		t.Fatal("duplicate dated project label")
	}
}
