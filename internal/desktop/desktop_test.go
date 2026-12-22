package desktop

import (
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestProfile(t *testing.T) {
	dir := t.TempDir()
	exe := filepath.Join(dir, "Тест & Pulse", "Pulse.exe")
	file := filepath.Join(dir, "config.toml")
	for _, original := range []string{"", "# comment\r\n[mcp_servers.demo]\r\ncommand = 'tool'\r\n", "[projects.demo]\ntrust_level = 'trusted'\n"} {
		if original != "" {
			if err := os.WriteFile(file, []byte(original), 0600); err != nil {
				t.Fatal(err)
			}
		}
		for range 2 {
			if err := edit(dir, exe, true); err != nil {
				t.Fatal(err)
			}
		}
		b, e := os.ReadFile(file)
		m := Manager{codex: dir, exe: exe}
		if e != nil || !bytes.HasPrefix(b, []byte(original)) || bytes.Count(b, []byte(begin)) != 1 || !m.connection().Managed {
			t.Fatal("append or duplicate")
		}
		if err := edit(dir, exe, false); err != nil {
			t.Fatal(err)
		}
		b, e = os.ReadFile(file)
		if e != nil || string(b) != original || m.connection().Connected {
			t.Fatal("profile not preserved")
		}
	}
}
func TestPreserveOtherServers(t *testing.T) {
	dir := t.TempDir()
	file := filepath.Join(dir, "config.toml")
	for _, original := range []string{"[bad", "[mcp_servers.pulse]\ncommand='other'", "[mcp_servers.pulse]\ncommand='Pulse'\nargs=['--mcp']\nenabled=false", begin + "\n", "[mcp_servers.pulse]\ncommand='Pulse'\nargs=['--mcp']\n"} {
		if err := os.WriteFile(file, []byte(original), 0600); err != nil {
			t.Fatal(err)
		}
		_ = edit(dir, "Pulse", true)
		_ = edit(dir, "Pulse", false)
		b, e := os.ReadFile(file)
		if e != nil || string(b) != original {
			t.Fatal("unexpected config change")
		}
	}
}
func TestControls(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("PULSE_TEST_DIR", dir)
	m := new(Manager)
	m.Start(dir, "", nil)
	call := func(payload string, code int) {
		w := httptest.NewRecorder()
		m.Handle(w, httptest.NewRequest("POST", "/control", strings.NewReader(payload)))
		if w.Code != code {
			t.Fatal(w.Code, w.Body.String())
		}
	}
	call(`{"Action":"connect","exe":"anything"}`, 400)
	call(`{"Action":"sound"}`, 400)
	call(`{"Action":"guard","On":false}`, 200)
	if m.Allowed(true) || !m.Allowed(false) {
		t.Fatal("guard filter")
	}
	call(`{"Action":"sound","On":false}`, 200)
	call(`{"Action":"automatic","On":false}`, 200)
	m.get = func() (string, string, error) { return "v99.1.0", "example", nil }
	call(`{"Action":"check"}`, 200)
	if m.view(false).Update.URL != "example" {
		t.Fatal("no update")
	}
	call(`{"Action":"dismiss"}`, 200)
	fresh := new(Manager)
	fresh.Start(dir, "", nil)
	if fresh.Allowed(false) || fresh.Allowed(true) || !fresh.prefs.GuardMuted || !fresh.prefs.ManualOnly || fresh.prefs.Dismissed != "99.1.0" {
		t.Fatal("preferences not saved")
	}
}
func TestReleases(t *testing.T) {
	if !newer("v1.10.0", "1.9.9") || newer("v1.2.0", "1.2.0") || newer("v0.9.9", "1.0.0") || newer("v2.0.0-beta", "1.0.0") {
		t.Fatal("versions")
	}
	for _, p := range [][3]string{{"windows", "amd64", "Pulse.exe"}, {"linux", "amd64", "Pulse-Linux-x64.tar.gz"}, {"linux", "arm64", "Pulse-Linux-arm64.tar.gz"}, {"darwin", "amd64", "Pulse-macOS-x64.zip"}, {"darwin", "arm64", "Pulse-macOS-arm64.zip"}} {
		var r Release
		url := repo + "download/v1.3.0/" + p[2]
		raw := `{"tag_name":"v1.3.0","assets":[{"size":12,"name":"` + p[2] + `","browser_download_url":"` + url + `"}]}`
		if json.Unmarshal([]byte(raw), &r) != nil {
			t.Fatal("fixture")
		}
		good := func() bool { _, u, e := selectRelease(r, p[0], p[1]); return e == nil && u == url }
		if !good() {
			t.Fatal("missing", p)
		}
		r.Draft = true
		if good() {
			t.Fatal("draft")
		}
		r.Draft = false
		r.Prerelease = true
		if good() {
			t.Fatal("unstable")
		}
		r.Prerelease = false
		r.Assets[0].URL = "https://example.org/" + p[2]
		if _, _, e := selectRelease(r, p[0], p[1]); e == nil {
			t.Fatal("untrusted")
		}
	}
}
