package shield

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestIndicators(t *testing.T) {
	if len(ids) != 122 || len(hashes) != 97 {
		t.Fatalf("signature count %d %d", len(ids), len(hashes))
	}
	cases := []struct {
		id, manifest, hash string
		level              int
	}{
		{"kdenlnncndfnhkognokgfpabgkgehodd", `{"name":"Harmless"}`, "", 2},
		{"vreo@j7tracker.io", "{}", "", 2},
		{"random", "{}", "311c49974f28d33947b8b74d78b48f51855eacac182d519a4fe1daa6af7f30e9", 2},
		{"cool-page-nova@cleankits.co", "{}", "", 1},
		{"other", `{"browser_specific_settings":{"gecko":{"id":"orbittracker@snapshot.xyz"}}}`, "", 2},
		{walletIDs["trustwallet"], `{"version":"2.68"}`, "", 2},
		{walletIDs["trustwallet"], `{"version":"2.69"}`, "", 0},
		{walletIDs["metamask"], `{"name":"MetaMask"}`, "", 0},
		{strings.Repeat("a", 32), `{"name":"MetaMask"}`, "", 1},
		{"regular", `{"permissions":["storage","tabs"]}`, "", 0},
		{"regular", `{"permissions":["proxy","webRequest"]}`, "", 1},
		{"regular", `{"permissions":["management"],"host_permissions":["<all_urls>"]}`, "", 1},
		{"regular", `{"permissions":["downloads.open"],"host_permissions":["https://*/*"]}`, "", 1},
		{"regular", `{"permissions":["clipboardWrite"],"host_permissions":["*://*/*"]}`, "", 1},
		{"regular", `{"permissions":["clipboardWrite"],"host_permissions":["https://example.org/*"]}`, "", 0},
		{"regular", `{"permissions":["cookies"],"host_permissions":["<all_urls>"]}`, "", 1},
		{"regular", `{"content_scripts":[{"matches":["*://*.axiom.trade/*"]}]}`, "", 1},
	}
	for _, c := range cases {
		var m manifest
		if json.Unmarshal([]byte(c.manifest), &m) != nil {
			t.Fatal("fixture")
		}
		i := Item{ID: c.id}
		classify(&i, m, c.hash)
		if i.Level != c.level {
			t.Errorf("%s got %d", c.id, i.Level)
		}
	}
	if !BrowserChild("chrome.exe", "powershell.exe") || BrowserChild("explorer.exe", "cmd.exe") || BrowserChild("firefox", "firefox") {
		t.Fatal("process chain")
	}
}
func TestProfiles(t *testing.T) {
	dir := t.TempDir()
	profile := filepath.Join(dir, "Default/Extensions")
	bad := filepath.Join(profile, "pkoccklolohdacbfooifnpebakpbeipc/1.1_0")
	gap := filepath.Join(profile, strings.Repeat("b", 32), "1_0")
	ff := filepath.Join(dir, "demo.default/extensions")
	for _, p := range []string{bad, gap, ff} {
		if e := os.MkdirAll(p, 0700); e != nil {
			t.Fatal(e)
		}
	}
	if e := os.WriteFile(filepath.Join(bad, "manifest.json"), []byte(`{"version":"1.1","name":"Test"}`), 0600); e != nil {
		t.Fatal(e)
	}
	f, e := os.Create(filepath.Join(ff, "vreo@j7tracker.io.xpi"))
	if e != nil {
		t.Fatal(e)
	}
	z := zip.NewWriter(f)
	w, _ := z.Create("manifest.json")
	w.Write([]byte(`{"name":"test","version":"2"}`))
	z.Close()
	f.Close()
	firefoxRoot := t.TempDir()
	if e := os.Rename(filepath.Dir(ff), filepath.Join(firefoxRoot, "demo.default")); e != nil {
		t.Fatal(e)
	}
	roots := []root{{"Chrome", dir, false}, {"Firefox", firefoxRoot, true}}
	v, cache := scan(roots, nil)
	if v.High != 2 || v.Checked != 2 || v.Skipped != 1 || v.Profiles != 2 || len(cache) != 1 {
		t.Fatalf("report %+v", v)
	}
	second, _ := scan(roots, cache)
	if second.Checked != 2 || second.High != 2 {
		t.Fatal("cached results lost")
	}
}
func TestFilter(t *testing.T) {
	list := domains()
	if len(list) != domainCount {
		t.Fatal("unexpected list size")
	}
	for i, x := range list {
		if !validHost(x) || i > 0 && list[i-1] >= x {
			t.Fatalf("bad domain at %d", i)
		}
	}
	for _, host := range []string{"metamask.io", "github.com", "example.org", list[0] + ".example.org"} {
		if match(host) != "" {
			t.Fatal("false positive")
		}
	}
	if match("sub."+list[0]) != list[0] {
		t.Fatal("subdomain not covered")
	}
	f := files()
	for _, file := range []string{"manifest.json", "rules.json"} {
		if !json.Valid(f[file]) {
			t.Fatal(file)
		}
	}
	var rules []struct {
		Condition struct{ RequestDomains []string }
		Action    struct{ Type string }
	}
	if e := json.Unmarshal(f["rules.json"], &rules); e != nil {
		t.Fatal(e)
	}
	n := 0
	for _, r := range rules {
		if r.Action.Type != "block" || len(r.Condition.RequestDomains) > 400 {
			t.Fatal("unexpected rule")
		}
		n += len(r.Condition.RequestDomains)
	}
	if n != domainCount {
		t.Fatal("missing domains")
	}
	dest := filepath.Join(t.TempDir(), "filter")
	for range 2 {
		if _, e := Export(dest); e != nil {
			t.Fatal(e)
		}
	}
	if e := os.WriteFile(filepath.Join(dest, "manifest.json"), []byte("{}"), 0600); e != nil {
		t.Fatal(e)
	}
	if _, e := Export(dest); e == nil {
		t.Fatal("unexpected filter accepted")
	}
}
func TestAPI(t *testing.T) {
	s := Service{}
	for _, bad := range []string{`{"Action":"domain","Host":"https://example.org/key"}`, `{"Action":"export","Path":"example"}`, `{"Action":"domain","Host":"two words"}`} {
		w := httptest.NewRecorder()
		s.Handle(w, httptest.NewRequest("POST", "/shield", bytes.NewBufferString(bad)))
		if w.Code != 400 {
			t.Fatal("bad request accepted")
		}
	}
}

func TestUnifiedBrowserGuard(t *testing.T) {
	f := files()
	var m struct {
		Version     string
		Permissions []string
		Scripts     []struct {
			World       string
			JS, Matches []string
			At          string `json:"run_at"`
			Frames      bool   `json:"all_frames"`
		} `json:"content_scripts"`
	}
	if err := json.Unmarshal(f["manifest.json"], &m); err != nil {
		t.Fatal(err)
	}
	if m.Version != filterVersion || strings.Join(m.Permissions, ",") != "declarativeNetRequest" || len(m.Scripts) != 2 {
		t.Fatal("unexpected browser manifest")
	}
	for idx, s := range m.Scripts {
		if len(s.JS) != 1 || len(f[s.JS[0]]) == 0 || s.At != "document_start" || strings.Join(s.Matches, ",") != "https://*/*,http://*/*" || s.World != []string{"MAIN", "ISOLATED"}[idx] || s.Frames != (idx == 0) {
			t.Fatal("unexpected content script", s)
		}
	}
	if showGuide(t.TempDir(), "file:///bad") {
		t.Fatal("untrusted browser allowed")
	}
	t.Setenv("PULSE_TEST_DIR", t.TempDir())
	service := Service{dir: t.TempDir()}
	connect := func() *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		service.Handle(w, httptest.NewRequest("POST", "/shield", strings.NewReader(`{"Action":"connect","Browser":"Chrome"}`)))
		return w
	}
	w := connect()
	var result struct {
		Path           string
		Opened, Guided bool
	}
	if w.Code != 200 || json.Unmarshal(w.Body.Bytes(), &result) != nil || result.Guided || result.Opened || filepath.Dir(result.Path) != service.dir {
		t.Fatal("unexpected connect result")
	}
	var original Report
	checkPackage(service.dir, &original)
	if !original.PackageVerified || original.High != 0 {
		t.Fatal("valid package not recognized")
	}
	modified := files()["watch.js"]
	modified[0] ^= 1
	if err := os.WriteFile(filepath.Join(result.Path, "watch.js"), modified, 0600); err != nil {
		t.Fatal(err)
	}
	var altered Report
	checkPackage(service.dir, &altered)
	if altered.High != 1 || altered.PackageVerified {
		t.Fatal("altered package not reported")
	}
	if connect().Code != 400 {
		t.Fatal("changed script accepted")
	}
}

func TestOfflineGuide(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "Pulse # пробел")
	if err := os.Mkdir(dir, 0700); err != nil {
		t.Fatal(err)
	}
	target := setupURL(dir, "Edge")
	u, err := url.Parse(target)
	if err != nil || u.Scheme != "file" || u.Fragment != "Edge" || u.Host != "" || strings.Contains(target, " ") {
		t.Fatalf("bad setup URL %q", target)
	}
	if setupURL(dir, "Edge") != target {
		t.Fatal("second launch failed")
	}
	path := filepath.Join(dir, filepath.Base(u.Path))
	body, err := os.ReadFile(path)
	if err != nil || !bytes.Contains(body, []byte(extensionFolder)) || bytes.Contains(body, []byte(dir)) {
		t.Fatal("unexpected guide content")
	}
	body[0] ^= 1
	if err = os.WriteFile(path, body, 0600); err != nil {
		t.Fatal(err)
	}
	if setupURL(dir, "Edge") != "" {
		t.Fatal("modified guide accepted")
	}
}
