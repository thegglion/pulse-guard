//go:build darwin || linux

package main

import (
	"bufio"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestPackagedMCP(t *testing.T) {
	exe := os.Getenv("PULSE_BINARY")
	if exe == "" {
		t.Skip("set PULSE_BINARY to the packaged executable")
	}
	root := sandbox(t)
	f := filepath.Join(root, "sample.csv")
	fixture(t, f, []byte("demo"))
	fixture(t, filepath.Join(homeDir, ".codex/sessions/rollout-demo.jsonl"), []byte(`{"type":"session_meta","payload":{"cwd":"`+root+`"}}`))
	if e := saveLocal("options.json", Options{Roots: []string{root}, Paused: true}); e != nil {
		t.Fatal(e)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 55*time.Second)
	defer cancel()
	c := exec.CommandContext(ctx, exe, "--mcp")
	in, e := c.StdinPipe()
	if e != nil {
		t.Fatal(e)
	}
	out, e := c.StdoutPipe()
	if e != nil {
		t.Fatal(e)
	}
	c.Stderr = os.Stderr
	if e = c.Start(); e != nil {
		t.Fatal(e)
	}
	defer func() {
		in.Close()
		_ = c.Wait()
		if e := exec.CommandContext(ctx, exe, "--stop").Run(); e != nil {
			t.Error("could not stop monitor")
		}
	}()
	reader := bufio.NewReader(out)
	request := func(method string, params obj) obj {
		if e := json.NewEncoder(in).Encode(obj{"id": 7, "method": method, "params": params, "jsonrpc": "2.0"}); e != nil {
			t.Fatal(e)
		}
		line, e := reader.ReadBytes('\n')
		if e != nil {
			t.Fatal(e)
		}
		var res struct {
			ID     int
			Result obj
		}
		if json.Unmarshal(line, &res) != nil || res.ID != 7 || res.Result == nil {
			t.Fatal("invalid stdio response", method)
		}
		return res.Result
	}
	if request("initialize", obj{"protocolVersion": "2025-11-25"})["protocolVersion"] != "2025-11-25" {
		t.Fatal("handshake")
	}
	json.NewEncoder(in).Encode(obj{"jsonrpc": "2.0", "method": "notifications/initialized"})
	list := request("tools/list", nil)["tools"].([]any)
	if len(list) != 6 {
		t.Fatal("tools")
	}
	for _, tool := range list {
		name := tool.(map[string]any)["name"].(string)
		a := obj{}
		if name == "mark_data" {
			a = obj{"path": f, "level": "keep", "reason": "test"}
		}
		r := request("tools/call", obj{"name": name, "arguments": a})
		if r["isError"] != false {
			t.Fatal(name)
		}
		raw := r["content"].([]any)[0].(map[string]any)["text"].(string)
		if strings.Contains(raw, homeDir) {
			t.Fatal("path disclosed", name)
		}
		if name == "mark_data" && !strings.Contains(raw, `"ok":true`) {
			t.Fatal("label not acknowledged")
		}
	}
	r := request("tools/call", obj{"name": "mark_data", "arguments": obj{"path": f, "level": "temporary", "reason": "test"}})
	if r["isError"] != true {
		t.Fatal("downgrade")
	}
	ep, ok := existing()
	if !ok {
		t.Fatal("missing server")
	}
	for _, action := range []string{"connect", "test", "disconnect"} {
		b, e := ep.call("control", []byte(`{"Action":"`+action+`"}`))
		var v struct {
			Connection struct{ Connected, Managed bool }
		}
		if e != nil || json.Unmarshal(b, &v) != nil || v.Connection.Connected != (action != "disconnect") || v.Connection.Managed != v.Connection.Connected {
			t.Fatal("settings", action, e, string(b))
		}
	}
	b, e := ep.call("dashboard", nil)
	if e != nil || !strings.Contains(string(b), "--mcp") {
		t.Fatal("dashboard")
	}
	body, _ := json.Marshal(Request{Path: root})
	if _, e = ep.call("scan", body); e != nil {
		t.Fatal(e)
	}
	for range 50 {
		b, e = ep.call("files", body)
		if e == nil && strings.Contains(string(b), "sample.csv") {
			return
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatal("missing file")
}
