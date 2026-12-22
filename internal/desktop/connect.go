package desktop

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"time"

	"github.com/pelletier/go-toml/v2"
)

const begin = "# >>> Pulse Guard MCP"
const end = "# <<< Pulse Guard MCP"

type Connection struct {
	Connected, Managed, Available bool
	Message                       string
}

var conflict = errors.New("У Codex уже есть другая запись pulse. Текущие настройки сохранены без изменений.")
var invalid = errors.New("Не удалось безопасно прочитать config.toml. Проверь права и формат файла.")
var changed = errors.New("Настройки Codex изменились. Повтори попытку.")

func codexDir() string {
	if p := os.Getenv("CODEX_HOME"); filepath.IsAbs(p) {
		return filepath.Clean(p)
	}
	h, e := os.UserHomeDir()
	if e != nil {
		return ""
	}
	return filepath.Join(h, ".codex")
}
func localConfig(dir string) ([]byte, os.FileInfo, error) {
	if !filepath.IsAbs(dir) || strings.HasPrefix(dir, `\\`) {
		return nil, nil, invalid
	}
	st, err := os.Lstat(dir)
	if err != nil || !st.IsDir() {
		return nil, nil, invalid
	}
	p := filepath.Join(dir, "config.toml")
	s, e := os.Lstat(p)
	if os.IsNotExist(e) {
		return nil, nil, nil
	}
	if e != nil || !s.Mode().IsRegular() || s.Size() > 4<<20 {
		return nil, nil, invalid
	}
	b, e := os.ReadFile(p)
	if e != nil {
		return nil, nil, invalid
	}
	return b, s, nil
}
func block(exe, eol string) string {
	// Encode a TOML basic string without allowing a path to introduce options.
	b, _ := json.Marshal(exe)
	return strings.Join([]string{begin, "[mcp_servers.pulse]", "command = " + string(b), `args = ["--mcp"]`, end, ""}, eol)
}
func sameExe(a, b string) bool {
	if runtime.GOOS == "windows" {
		return strings.EqualFold(filepath.Clean(a), filepath.Clean(b))
	}
	return a == b
}
func inspectConfig(b []byte, exe string) (Connection, error) {
	var cfg struct {
		Servers map[string]tomlServer `toml:"mcp_servers"`
	}
	if toml.Unmarshal(bytes.TrimPrefix(b, []byte{0xef, 0xbb, 0xbf}), &cfg) != nil {
		return Connection{}, invalid
	}
	s, exists := cfg.Servers["pulse"]
	if !exists {
		return Connection{Available: true, Message: "Codex сможет читать сводки и ставить метки. Удалять файлы через MCP нельзя."}, nil
	}
	if !sameExe(s.Command, exe) || len(s.Args) != 1 || s.Args[0] != "--mcp" || s.Enabled != nil && !*s.Enabled {
		return Connection{}, conflict
	}
	text := strings.ReplaceAll(string(b), "\r\n", "\n")
	exact := block(exe, "\n")
	owned := strings.Count(text, begin) == 1 && strings.HasSuffix("\n"+text, "\n"+exact)
	return Connection{Connected: true, Managed: owned, Available: true, Message: "Pulse подключён в настройках Codex."}, nil
}

type tomlServer struct {
	Command string   `toml:"command"`
	Args    []string `toml:"args"`
	Enabled *bool    `toml:"enabled"`
}

func (m *Manager) connection() Connection {
	if m.codex == "" || m.exe == "" {
		return Connection{Message: "Профиль Codex не найден. Запусти Codex хотя бы один раз."}
	}
	if _, e := os.Stat(m.codex); os.IsNotExist(e) {
		return Connection{Message: "Сначала запусти Codex, затем нажми «Проверить»."}
	}
	b, _, e := localConfig(m.codex)
	if e == nil {
		var c Connection
		c, e = inspectConfig(b, m.exe)
		if e == conflict && m.target.Path != "" && !sameExe(m.exe, m.target.Path) {
			if saved, err := inspectConfig(b, m.target.Path); err == nil && saved.Connected {
				saved.Managed = false
				saved.Message = "Codex подключён к основной установке Pulse. Сейчас открыта другая копия."
				return saved
			}
		}
		if e == nil {
			return c
		}
	}
	return Connection{Message: e.Error()}
}
func testMCP(exe string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 6*time.Second)
	defer cancel()
	c := exec.CommandContext(ctx, exe, "--mcp")
	hide(c)
	c.Dir = filepath.Dir(exe)
	c.Stdin = strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-11-25"}}
{"jsonrpc":"2.0","method":"notifications/initialized"}
{"jsonrpc":"2.0","id":2,"method":"tools/list"}
`)
	b, e := c.Output()
	fail := errors.New("Pulse не ответил на проверку MCP. Подключение не изменено.")
	if e != nil {
		return fail
	}
	dec := json.NewDecoder(bytes.NewReader(b))
	var init struct {
		ID     int
		Result struct{ ServerInfo struct{ Name string } }
	}
	var list struct {
		ID     int
		Result struct{ Tools []struct{ Name string } }
	}
	if dec.Decode(&init) != nil || init.ID != 1 || init.Result.ServerInfo.Name != "pulse" || dec.Decode(&list) != nil || list.ID != 2 {
		return fail
	}
	names := map[string]bool{}
	for _, t := range list.Result.Tools {
		names[t.Name] = true
	}
	for _, n := range []string{"resource_summary", "disk_usage", "recent_events", "cleanup_report", "project_processes", "mark_data"} {
		if !names[n] {
			return fail
		}
	}
	return nil
}
func (m *Manager) connect(on bool) error {
	m.link.Lock()
	defer m.link.Unlock()
	if m.exe == "" {
		return invalid
	}
	if on {
		if e := testMCP(m.exe); e != nil {
			return e
		}
	}
	return edit(m.codex, m.exe, on)
}
func edit(dir, exe string, on bool) error {
	before, st, e := localConfig(dir)
	if e != nil {
		return e
	}
	state, e := inspectConfig(before, exe)
	if e != nil {
		return e
	}
	if state.Connected == on {
		return nil
	}
	eol := "\n"
	if bytes.Contains(before, []byte("\r\n")) {
		eol = "\r\n"
	}
	own := []byte(block(exe, eol))
	var after []byte
	if on {
		if bytes.Contains(before, []byte(begin)) {
			return conflict
		}
		after = bytes.Clone(before)
		if len(after) > 0 && !bytes.HasSuffix(after, []byte("\n")) {
			after = append(after, eol...)
		}
		after = append(after, own...)
	} else {
		if !state.Managed || !bytes.HasSuffix(before, own) {
			return conflict
		}
		after = bytes.TrimSuffix(before, own)
	}
	if c, e := inspectConfig(after, exe); e != nil || c.Connected != on {
		return invalid
	}
	target := filepath.Join(dir, "config.toml")
	f, e := os.CreateTemp(dir, ".pulse-config-*")
	if e != nil {
		return invalid
	}
	defer os.Remove(f.Name())
	_, e = f.Write(after)
	if e == nil {
		e = f.Sync()
	}
	ec := f.Close()
	if e != nil || ec != nil {
		return invalid
	}
	current, file, e := localConfig(dir)
	if e != nil || !bytes.Equal(before, current) || (st == nil) != (file == nil) || st != nil && !os.SameFile(st, file) {
		return changed
	}
	if st == nil {
		if os.Link(f.Name(), target) != nil {
			return invalid
		}
	} else if os.Rename(f.Name(), target) != nil {
		return invalid
	}
	saved, _, e := localConfig(dir)
	if e != nil || !bytes.Equal(saved, after) {
		return changed
	}
	return nil
}
