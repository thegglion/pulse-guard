package shield

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	_ "embed"
	"encoding/json"
	"errors"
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
const filterVersion = "1.6.0"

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
 "name":"Pulse Guard",
 "version":"` + filterVersion + `",
 "minimum_chrome_version":"111",
 "description":"Локальный фильтр фишинга и проверка запросов к совместимым EVM-кошелькам на веб-страницах.",
 "permissions":["declarativeNetRequest"],
 "action":{"default_title":"Pulse Guard · состояние защиты","default_popup":"popup.html"},
 "content_scripts":[
  {"matches":["https://*/*","http://*/*"],"exclude_matches":["http://127.0.0.1/*","http://localhost/*","http://[::1]/*"],"world":"MAIN","run_at":"document_start","all_frames":true,"js":["watch.js"]},
  {"matches":["https://*/*","http://*/*"],"exclude_matches":["http://127.0.0.1/*","http://localhost/*","http://[::1]/*"],"world":"ISOLATED","run_at":"document_start","js":["status.js"]}
 ],
 "declarative_net_request":{"rule_resources":[{"id":"phishing","enabled":true,"path":"rules.json"}]}
}`
	var filters strings.Builder
	filters.WriteString("! Pulse Guard · Web3 phishing · MetaMask/eth-phishing-detect · 2026-12-22\n")
	for _, h := range names {
		filters.WriteString("||" + h + "^\n")
	}
	content := map[string][]byte{
		"manifest.json": []byte(manifest), "rules.json": raw, "domains.txt": []byte(filters.String()), "NOTICE.txt": notice,
		"popup.html": popupHTML, "popup.js": popup, "status.js": status,
		"watch.js": []byte("(()=>{\n'use strict'\n" + string(Risk) + "\n" + watch + "\n})()"),
	}
	// Keep the installed bytes identical across Git checkouts on different OSes.
	// Only canonicalize the embedded inputs, never accept changed files on disk.
	for name, data := range content {
		if bytes.Contains(data, []byte("\r\n")) {
			content[name] = bytes.ReplaceAll(data, []byte("\r\n"), []byte("\n"))
		}
	}
	return content
}

var exportLock sync.Mutex

const extensionFolder = "Pulse Guard Browser " + filterVersion

type fileInfo struct {
	size   int64
	digest [sha256.Size]byte
}

var packaged = sync.OnceValue(func() map[string]fileInfo {
	out := map[string]fileInfo{}
	for name, data := range files() {
		out[name] = fileInfo{int64(len(data)), sha256.Sum256(data)}
	}
	return out
})

// The folder may already be loaded in another application. Never overwrite an
// unexpected file. Only browser-generated metadata and Finder metadata are exempt.
func Export(path string) (string, error) {
	exportLock.Lock()
	defer exportLock.Unlock()
	return exportLocked(path)
}
func exportLocked(path string) (string, error) {
	if _, e := os.Lstat(path); os.IsNotExist(e) {
		tmp, err := os.MkdirTemp(filepath.Dir(path), ".web-")
		if err != nil {
			return "", err
		}
		defer os.RemoveAll(tmp)
		for name, data := range files() {
			if err = os.WriteFile(filepath.Join(tmp, name), data, 0600); err != nil {
				return "", err
			}
		}
		if err = os.Rename(tmp, path); err != nil {
			return "", err
		}
	}
	if err := verifyFolder(path); err != nil {
		return "", err
	}
	return path, nil
}

func verifyFolder(path string) error {
	mismatch := errors.New("browser package modified")
	if fi, e := os.Lstat(path); e != nil || !fi.IsDir() {
		return mismatch
	}
	expected := packaged()
	dir, e := os.Open(path)
	if e != nil {
		return e
	}
	defer dir.Close()
	list, e := dir.ReadDir(len(expected) + 3)
	if e != nil {
		return e
	}
	count := 0
	for _, f := range list {
		if f.Name() == "_metadata" && f.IsDir() || f.Name() == ".DS_Store" && f.Type().IsRegular() {
			continue
		}
		info, ok := expected[f.Name()]
		i, e := f.Info()
		if !ok || e != nil || !i.Mode().IsRegular() || i.Size() != info.size {
			return mismatch
		}
		fd, err := os.Open(filepath.Join(path, f.Name()))
		if err != nil {
			return err
		}
		hash := sha256.New()
		n, err := io.Copy(hash, io.LimitReader(fd, info.size+1))
		fd.Close()
		if err != nil || n != info.size || !bytes.Equal(hash.Sum(nil), info.digest[:]) {
			return mismatch
		}
		count++
	}
	if count != len(expected) {
		return mismatch
	}
	return nil
}

func checkPackage(dir string, r *Report) {
	path := filepath.Join(dir, extensionFolder)
	if _, err := os.Lstat(path); os.IsNotExist(err) {
		return
	}
	if verifyFolder(path) == nil {
		r.PackageVerified = true
		return
	}
	r.PackageProblem = true
	r.High++
	r.Checked++
	issue := Item{Risk: "package", Browser: "Pulse", Profile: "Папка расширения", ID: "Pulse Guard", Name: "Pulse Guard", Version: filterVersion, Level: 2,
		Reason: "Целостность расширения не подтверждена. Проверь доступ к папке и отключи эту копию в браузере до проверки."}
	r.Items = append([]Item{issue}, r.Items...)
}

// Only restore our own fixed export. Leave all browser settings and old files
// untouched, and move the original folder back on an incomplete installation.
func repairFolder(dir string) error {
	exportLock.Lock()
	defer exportLock.Unlock()
	path := filepath.Join(dir, extensionFolder)
	if !filepath.IsAbs(dir) {
		return errors.New("profile path")
	}
	st, err := os.Lstat(path)
	if os.IsNotExist(err) {
		_, err = exportLocked(path)
		return err
	}
	if err != nil || !st.IsDir() {
		return errors.New("unsafe folder")
	}
	if verifyFolder(path) == nil {
		return nil
	}
	backup, err := os.MkdirTemp(dir, "Pulse Browser Backup-")
	if err != nil {
		return err
	}
	original := filepath.Join(backup, "original")
	if err = os.Rename(path, original); err != nil {
		return err
	}
	if _, err = exportLocked(path); err != nil {
		if _, check := os.Lstat(path); os.IsNotExist(check) {
			if rollback := os.Rename(original, path); rollback != nil {
				return errors.Join(err, rollback)
			}
		}
		return err
	}
	return nil
}
