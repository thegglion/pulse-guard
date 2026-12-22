package main

import (
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestMCPMarkCatalog(t *testing.T) {
	reply, code, _ := handleMCP("", message{Method: "tools/list"})
	tools := reply.(obj)["tools"].([]obj)
	if code != 0 || len(tools) != 6 {
		t.Fatalf("tools/list: %d, count %d", code, len(tools))
	}
	seen := map[string]bool{}
	for _, tool := range tools {
		name := tool["name"].(string)
		if seen[name] {
			t.Fatalf("duplicate tool %q", name)
		}
		seen[name] = true
		a := tool["annotations"].(obj)
		schema := tool["inputSchema"].(obj)
		if a["readOnlyHint"] != (name != "mark_data") || a["destructiveHint"] != false || schema["additionalProperties"] != false {
			t.Fatalf("unsafe contract on %q", name)
		}
		if name == "mark_data" {
			if a["idempotentHint"] != true || len(schema["properties"].(obj)) != 4 || strings.Join(schema["required"].([]string), ",") != "path,level,reason" {
				t.Fatal("incorrect mark_data schema")
			}
		} else if mcpTools[name] == "" {
			t.Fatalf("missing inspector for %q", name)
		}
	}
	if !seen["cleanup_report"] || !seen["mark_data"] {
		t.Fatal("missing label tools")
	}
	var monitor Monitor
	if _, err := monitor.inspect("mark_data", ""); err == nil {
		t.Fatal("write routed through read-only inspector")
	}
}

func TestMCPMarkArgs(t *testing.T) {
	valid := func() obj {
		return obj{"path": "D:/Проект/вывод", "level": "keep", "reason": " Снимок для проверки "}
	}
	for _, level := range []string{"keep", "review", "temporary", "rebuildable"} {
		args := valid()
		args["level"] = level
		if level == "rebuildable" {
			args["restore"] = "Рассчитать заново по сохранённой выборке"
		}
		got, ok := parseMarkArgs(args)
		if !ok || got.Path != "D:\\Проект\\вывод" || got.Reason != "Снимок для проверки" || got.Level != level {
			t.Errorf("rejected valid %s label", level)
		}
	}
	for _, tc := range []struct {
		name  string
		value any
	}{
		{"path", ""}, {"path", "D:\\"}, {"path", "../secret"}, {"path", "D:\\a\\..\\b"},
		{"path", "\\\\host\\share\\folder"}, {"path", "\\\\?\\D:\\a\\file"}, {"path", "D:\\file:stream"},
		{"path", "D:\\NUL"}, {"path", "D:\\bad\x00name"}, {"path", nil},
		{"level", "rebuildable"}, {"level", "remove"}, {"level", ""}, {"level", true},
		{"reason", "   "}, {"reason", "x\nsecond"}, {"reason", strings.Repeat("я", 201)},
		{"restore", strings.Repeat("ж", 251)}, {"restore", []string{"test"}}, {"restore", "ab\u202Ecd"},
		{"source", "Pulse"}, {"Path", "D:\\other"}, {"remove", true}, {"ticket", "abc"}, {"query", "q"}, {"enabled", true},
	} {
		args := valid()
		args[tc.name] = tc.value
		// Validate locally so a failed assertion cannot launch a monitor.
		if _, ok := parseMarkArgs(args); ok {
			t.Errorf("accepted %s=%v", tc.name, tc.value)
		}
	}
	if _, ok := parseMarkArgs(nil); ok {
		t.Error("empty arguments accepted")
	}
}

func TestMCPMarkReport(t *testing.T) {
	var m Monitor
	m.live.At = time.Now().Unix()
	m.review.at = m.live.At
	m.review.items = []Candidate{
		{Path: "D:\\private\\cache", Project: "Example", Kind: "cache", Allocated: 2},
		{Path: "D:\\private\\copy", Project: "Example", Kind: "copy", Allocated: 3, Original: "private original"},
		{Path: "D:\\private\\locked", Project: "Example", Kind: "copy", Allocated: 9},
		{Path: "D:\\other\\hidden", Project: "Other", Kind: "copy", Allocated: 16},
	}
	m.marks.marks = []Mark{
		{Path: "D:\\private\\locked", Project: "Example", Level: "keep", Reason: "private reason", Restore: "private text"},
		{Path: "D:\\other\\data", Project: "Other", Level: "review"},
	}
	result, err := m.inspect("cleanup_report", "EXAMPLE")
	if err != nil {
		t.Fatal(err)
	}
	r := result.(obj)
	if r["eligibleAllocatedBytes"] != int64(5) || r["copiesBytes"] != int64(3) || r["cacheBytes"] != int64(2) ||
		r["held"] != 1 || len(r["rows"].([]obj)) != 2 || len(r["marks"].([]obj)) != 1 {
		t.Fatalf("incorrect filtered report: %v", r)
	}
	raw, err := json.Marshal(result)
	if err != nil || strings.Contains(string(raw), "private") || strings.Contains(string(raw), "Other") {
		t.Error("exposed paths, metadata text or another project in report")
	}
}

// Use a temporary in-process HTTP peer. No live Pulse process or data.
func TestMCPMarkTransport(t *testing.T) {
	req := MarkRequest{Path: "D:\\Project\\unique", Level: "keep", Reason: "Private note"}
	for _, tc := range []struct {
		name   string
		status int
		body   string
		bad    bool
	}{
		{"ok", 200, "{\"ok\":true,\"sampleUnix\":55,\"extra\":\"private\"}", false},
		{"denied", 400, "private", true},
		{"unconfirmed", 200, "{\"ok\":false,\"sampleUnix\":55}", true},
		{"bad json", 200, "private", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var calls atomic.Int32
			key := strings.Repeat("k", 64)
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				calls.Add(1)
				if r.Method != "POST" || r.URL.Path != "/api/mcp-mark" || r.Header.Get("X-Pulse") != key {
					t.Error("unexpected route")
				}
				var in MarkRequest
				if json.NewDecoder(r.Body).Decode(&in) != nil || in != req {
					t.Error("mark payload changed")
				}
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
			}))
			defer server.Close()
			ep := endpoint{Port: server.Listener.Addr().(*net.TCPAddr).Port, Key: key}
			reply, code, _ := submitMark(ep, req)
			if calls.Load() != 1 || code != 0 || reply.(obj)["isError"] != tc.bad {
				t.Fatalf("calls=%d, code=%d, bad=%v", calls.Load(), code, reply.(obj)["isError"])
			}
			raw, _ := json.Marshal(reply)
			if strings.Contains(strings.ToLower(string(raw)), "private") || strings.Contains(string(raw), "unique") {
				t.Error("untrusted response, path or note exposed")
			}
		})
	}
}
