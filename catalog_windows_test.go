package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"unsafe"

	"golang.org/x/sys/windows"
)

func catalogTestFile(t *testing.T, path, text string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(text), 0600); err != nil {
		t.Fatal(err)
	}
}

func catalogTestDB(t *testing.T, file, schema string) {
	t.Helper()
	if catalogOpen.Find() != nil {
		t.Skip("winsqlite3.dll unavailable")
	}
	path, err := windows.BytePtrFromString(file)
	if err != nil {
		t.Fatal(err)
	}
	var db uintptr
	const createTestDB = 2 | 4
	rc, _, _ := catalogOpen.Call(uintptr(unsafe.Pointer(path)), uintptr(unsafe.Pointer(&db)), createTestDB, 0)
	runtime.KeepAlive(path)
	if db != 0 {
		defer catalogClose.Call(db)
	}
	if rc != 0 {
		t.Fatalf("creating fixture returned %d", rc)
	}
	if _, ok := catalogQuery(db, schema); !ok {
		t.Fatal("fixture did not initialize")
	}
}

func TestCatalogStateMetadata(t *testing.T) {
	home := t.TempDir()
	base := filepath.Join(home, ".codex")
	dir := filepath.Join(home, "Desktop", "Проект")
	if err := os.MkdirAll(dir, 0700); err != nil {
		t.Fatal(err)
	}
	id := "11111111-2222-3333-4444-555555555555"
	child := "11111111-2222-3333-4444-555555555556"
	grand := "11111111-2222-3333-4444-555555555557"
	arch := "11111111-2222-3333-4444-555555555558"
	for suffix, data := range map[string]string{
		id + ".jsonl": "a", id + "_" + arch + ".jsonl.zst": "bb", child + ".jsonl.zst": "ccc", grand + ".jsonl": "dddd",
	} {
		catalogTestFile(t, filepath.Join(base, "sessions", "2026", "11", "03", "rollout-fixture-"+suffix), data)
	}
	catalogTestFile(t, filepath.Join(base, "archived_sessions", "rollout-test-"+arch+".jsonl.zst"), "eeeee")
	db := filepath.Join(base, "state_10.sqlite")
	catalogTestFile(t, filepath.Join(base, "state_9.sqlite"), "obsolete")
	catalogTestDB(t, db, fmt.Sprintf(`
		CREATE TABLE threads (id TEXT, name TEXT, title TEXT, cwd TEXT, updated_at INTEGER, archived INTEGER);
		CREATE TABLE thread_spawn_edges (parent_thread_id TEXT, child_thread_id TEXT);
		CREATE TABLE project_roots (path TEXT);
		INSERT INTO threads VALUES
			('%s', 'Мой чат', 'not-public', '\\?\%s', 20, 0),
			('%s', NULL, 'not-public', '', 25, 0),
			('%s', '', 'not-public', '', 27, 0),
			('%s', NULL, 'not-public', '', 15, 1);
		INSERT INTO thread_spawn_edges VALUES ('%s','%s'),('%s','%s');
	`, id, strings.ReplaceAll(dir, "'", "''"), child, grand, arch, id, child, child, grand))
	if !readCatalogDB(db, func(handle uintptr) bool {
		_, writable := catalogQuery(handle, "CREATE TABLE forbidden (name TEXT)")
		return !writable
	}) {
		t.Fatal("expected a read-only connection")
	}
	c := loadCatalog(home)
	if len(c.Issues) != 0 || !slices.Equal(c.Roots, []string{dir}) || len(c.Chats) != 2 {
		t.Fatalf("unexpected catalog %+v", c)
	}
	if c.Chats[0] != (Chat{ID: id, Name: "Мой чат", Root: dir, Updated: 27, Bytes: 10, Agents: 2}) {
		t.Fatalf("nested agent aggregation %+v", c.Chats[0])
	}
	if c.Chats[1] != (Chat{ID: arch, Name: "Чат 11111111", Updated: 15, Bytes: 5, Archived: true}) {
		t.Fatalf("unnamed archive %+v", c.Chats[1])
	}
}

func TestCatalogConfigAndFallback(t *testing.T) {
	home := t.TempDir()
	base := filepath.Join(home, ".codex")
	manifest := filepath.Join(base, "skills", ".system", "native", "SKILL.md")
	trusted := filepath.Join(home, "Desktop", "app")
	legacy := filepath.Join(home, "Documents", "second")
	untrusted := filepath.Join(home, "Documents", "third")
	for _, path := range []string{trusted, legacy, untrusted} {
		if err := os.MkdirAll(path, 0700); err != nil {
			t.Fatal(err)
		}
	}
	catalogTestFile(t, manifest, "1234")
	catalogTestFile(t, filepath.Join(base, "skills", ".system", "native", "asset.zip"), "arbitrary data")
	catalogTestFile(t, filepath.Join(base, "plugins", "cache", "p", "v", "skills", "other", "SKILL.md"), "1")
	catalogTestFile(t, filepath.Join(home, ".agents", "skills", "worker", "SKILL.md"), "1")
	catalogTestFile(t, filepath.Join(base, "config.toml"), fmt.Sprintf(`
[mcp_servers.alpha]
command = 'hidden-command'
args = ['hidden-arg']
[mcp_servers.alpha.env]
API_KEY = 'hidden-value'
[mcp_servers.disabled]
enabled = false
[[skills.config]]
path = '%s'
enabled = false
[projects.'%s']
trust_level = 'trusted'
[projects.'%s']
trust_level = 'untrusted'
`, manifest, trusted, untrusted))
	catalogTestFile(t, filepath.Join(base, ".codex-global-state.json"), fmt.Sprintf(`{"local-projects":{"a":{"rootPaths":[%q,%q]}}}`, legacy, trusted))
	catalogTestFile(t, filepath.Join(base, "session_index.jsonl"), `{"id":"abcd","thread_name":"Index","updated_at":"2026-12-01T01:02:03Z"}`)
	c := loadCatalog(home)
	if len(c.Chats) != 1 || c.Chats[0].Name != "Index" || len(c.Issues) == 0 {
		t.Fatalf("fallback %+v", c)
	}
	if len(c.Servers) != 2 || !c.Servers[0].Enabled || c.Servers[1].Enabled || len(c.Skills) != 3 || c.Skills[0].Bytes != 4 || c.Skills[0].Enabled {
		t.Fatalf("wrong source metadata %+v", c)
	}
	if !slices.Equal(c.Roots, []string{trusted, legacy}) {
		t.Fatalf("unexpected roots %+v", c.Roots)
	}
	data, _ := json.Marshal(c)
	if strings.Contains(string(data), "hidden-") {
		t.Fatal("private server configuration escaped into catalog")
	}
}

func TestCatalogExcludesBroadPathsAndLinks(t *testing.T) {
	home := t.TempDir()
	for _, bad := range []string{"Desktop", "Documents", "Downloads", ".codex", "Codex", "Codex/Chats", "Codex/Projects", "Codex/Chats/2026-01-02", "AppData/foo"} {
		path := filepath.Join(home, bad)
		if err := os.MkdirAll(path, 0700); err != nil {
			t.Fatal(err)
		}
		if catalogProject(home, path) {
			t.Errorf("unsafe root %q", path)
		}
	}
	for _, path := range []string{home, filepath.Dir(home), filepath.VolumeName(home) + `\`, `\\server\share\project`, `\\?\UNC\server\path`, `..\foo`} {
		if catalogProject(home, path) {
			t.Errorf("unsafe path %q", path)
		}
	}
	target := filepath.Join(home, "target")
	catalogTestFile(t, filepath.Join(target, "linked", "SKILL.md"), "x")
	link := filepath.Join(home, ".codex", "skills")
	if err := os.Symlink(target, link); err != nil {
		t.Log("user lacks symlink privileges")
		return
	}
	if catalogProject(home, filepath.Join(link, "linked")) || len(loadCatalog(home).Skills) != 0 {
		t.Fatal("followed directory link")
	}
}

func TestCatalogLiveMetadata(t *testing.T) {
	if os.Getenv("PULSE_CATALOG_SMOKE") != "1" {
		t.Skip("opt in using PULSE_CATALOG_SMOKE=1")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	c := loadCatalog(home)
	var agents int
	var bytes int64
	for _, item := range c.Chats {
		agents += item.Agents
		bytes += item.Bytes
	}
	t.Logf("%d chats, %d agents, %d bytes, %d roots, %d MCP, %d skill manifests, %d issues", len(c.Chats), agents, bytes, len(c.Roots), len(c.Servers), len(c.Skills), len(c.Issues))
	if bytes == 0 || len(c.Issues) > 0 {
		t.Fatal(c.Issues)
	}
}
