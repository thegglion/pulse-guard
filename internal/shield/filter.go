package shield

import (
	"bytes"
	"compress/gzip"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
)

//go:embed domains.gz
var packed []byte

//go:embed NOTICE.txt
var notice []byte

const domainCount = 119077
const filterVersion = "1.4.0"

var domainRE = regexp.MustCompile(`^([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$`)

func validHost(host string) bool { return len(host) <= 253 && domainRE.MatchString(host) }

var domains = sync.OnceValue(func() []string {
	z, e := gzip.NewReader(bytes.NewReader(packed))
	if e != nil {
		panic(e)
	}
	defer z.Close()
	b, e := io.ReadAll(z)
	if e != nil {
		panic(e)
	}
	return strings.Fields(string(b))
})

func match(host string) string {
	for {
		if _, found := slices.BinarySearch(domains(), host); found {
			return host
		}
		_, suffix, ok := strings.Cut(host, ".")
		if !ok {
			return ""
		}
		host = suffix
	}
}
func files() map[string][]byte {
	names := domains()
	rules := []any{}
	for start := 0; start < len(names); start += 400 {
		part := names[start:min(start+400, len(names))]
		rules = append(rules, map[string]any{"id": len(rules) + 1, "priority": 1, "action": map[string]string{"type": "block"}, "condition": map[string]any{"requestDomains": part, "resourceTypes": []string{"main_frame", "sub_frame", "script", "xmlhttprequest", "websocket", "other", "object", "image", "stylesheet", "font", "media", "ping"}}})
	}
	raw, _ := json.Marshal(rules)
	const manifest = `{
 "manifest_version":3,
 "name":"Pulse Guard · Web",
 "version":"` + filterVersion + `",
 "minimum_chrome_version":"101",
 "description":"Local Web3 phishing filter. No browsing history, page scripts or wallet access.",
 "permissions":["declarativeNetRequest"],
 "action":{"default_title":"Pulse Guard","default_popup":"status.html"},
 "declarative_net_request":{"rule_resources":[{"id":"phishing","enabled":true,"path":"rules.json"}]}
}`
	var filters strings.Builder
	filters.WriteString("! Pulse Guard · Web3 phishing · MetaMask/eth-phishing-detect · 2026-12-22\n")
	for _, h := range names {
		filters.WriteString("||" + h + "^\n")
	}
	popup := fmt.Sprintf(`<!doctype html><meta charset="utf-8"><style>body{width:242px;background:#14172f;color:#eef6ff;font:14px/1.5 system-ui;padding:14px}strong{color:#7dfade;font-size:18px}</style><strong>Pulse Guard · Web</strong><p>Фильтр фишинга Web3<br>%d доменов · 22.12.2026</p>Список работает локально. Всегда проверяй адрес и права в окне кошелька.`, len(names))
	return map[string][]byte{"manifest.json": []byte(manifest), "rules.json": raw, "status.html": []byte(popup), "domains.txt": []byte(filters.String()), "NOTICE.txt": notice}
}

var exportLock sync.Mutex

// Never load an existing folder as trusted extension code. Accept only the
// exact packaged content and Chrome's generated metadata.
func Export(path string) (string, error) {
	return exportFiles(path, files())
}
func exportFiles(path string, content map[string][]byte) (string, error) {
	exportLock.Lock()
	defer exportLock.Unlock()
	if _, e := os.Lstat(path); os.IsNotExist(e) {
		tmp, err := os.MkdirTemp(filepath.Dir(path), ".web-")
		if err != nil {
			return "", err
		}
		defer os.RemoveAll(tmp)
		for name, b := range content {
			if err = os.WriteFile(filepath.Join(tmp, name), b, 0600); err != nil {
				return "", err
			}
		}
		if err = os.Rename(tmp, path); err != nil {
			return "", err
		}
		return path, nil
	}
	mismatch := errors.New("filter modified")
	if fi, e := os.Lstat(path); e != nil || !fi.IsDir() {
		return "", mismatch
	}
	list, e := os.ReadDir(path)
	if e != nil {
		return "", e
	}
	for _, f := range list {
		if f.Name() == "_metadata" && f.IsDir() {
			continue
		}
		expected, ok := content[f.Name()]
		i, e := f.Info()
		if !ok || e != nil || !i.Mode().IsRegular() || i.Size() != int64(len(expected)) {
			return "", mismatch
		}
		data, e := os.ReadFile(filepath.Join(path, f.Name()))
		if e != nil || !bytes.Equal(expected, data) {
			return "", mismatch
		}
		delete(content, f.Name())
	}
	if len(content) > 0 {
		return "", mismatch
	}
	return path, nil
}
