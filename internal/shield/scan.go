// Package shield analyses extension metadata without opening wallet stores.
package shield

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	_ "embed"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"time"
	"unicode"
)

//go:embed indicators.tsv
var indicators string

var ids, hashes = signatures()

func signatures() (map[string]int, map[string]int) {
	a, b := map[string]int{}, map[string]int{}
	for _, line := range strings.Split(indicators, "\n") {
		s := strings.Fields(line)
		if len(s) != 4 {
			continue
		}
		level := 1
		if s[0] == "2" {
			level = 2
		}
		a[s[1]] = level
		if s[2] != "-" {
			b[s[2]] = level
		}
	}
	return a, b
}

type Item struct {
	State, Risk                                 string
	Browser, Profile, Name, ID, Version, Reason string
	Level                                       int
}
type Report struct {
	Revision                                                       uint64
	Connections                                                    []Connection
	StatusGaps, Inactive                                           int
	PackageProblem                                                 bool
	PackageVerified                                                bool
	Browsers                                                       []string
	At                                                             int64
	Running, Paused                                                bool
	Checked, Skipped, Profiles, High, Review, IDs, Hashes, Domains int
	Items                                                          []Item
}
type manifest struct {
	Name, Version string
	Locale        string `json:"default_locale"`
	Permissions   []string
	Hosts         []string                            `json:"host_permissions"`
	Scripts       []struct{ Matches []string }        `json:"content_scripts"`
	Settings      struct{ Gecko struct{ ID string } } `json:"browser_specific_settings"`
}

var walletIDs = map[string]string{
	"metamask":    "nkbihfbeogaeaoehlefnkodbefgpgknn",
	"phantom":     "bfnaelmomeimhlpmgjnjophhpkkoljpa",
	"rabby":       "acmacodkjbdgmoleebolmdjonilkdbch",
	"trustwallet": "egjidjbpglichdcondbcbdnbeeppgdph",
	"okx":         "mcohilncbfahbmgdjkbpemcciiolgcge",
	"solflare":    "bhhhlbepdkbapadjdnnojkbgioiodbic",
	"jupiter":     "iledlaeogohbilgbfhmbgkgmpplbfboh",
}
var chromeID = regexp.MustCompile("^[a-p]{32}$")
var cleanName = regexp.MustCompile("[^a-z0-9]")
var versionFolder = regexp.MustCompile(`^[0-9]+(?:\.[0-9]+){0,4}(?:_[0-9]+)?$`)

func safe(s string) string {
	t := strings.Map(func(c rune) rune {
		if unicode.IsControl(c) || unicode.Is(unicode.Cf, c) {
			return -1
		}
		return c
	}, s)
	a := []rune(t)
	return string(a[:min(120, len(a))])
}
func classify(i *Item, m manifest, hash string) {
	i.Name = safe(m.Name)
	i.Version = safe(m.Version)
	if i.Name == "" || strings.HasPrefix(i.Name, "__MSG_") {
		i.Name = "Расширение"
	}
	id := strings.ToLower(i.ID)
	known := max(ids[id], ids[strings.ToLower(m.Settings.Gecko.ID)], hashes[hash])
	switch {
	case hashes[hash] == 2:
		i.Level = 2
		i.Risk = "xpi"
		i.Reason = "Хеш пакета совпал с образцом из отчёта Socket."
	case known == 2:
		i.Level = 2
		i.Risk = "known"
		i.Reason = "Идентификатор из расследования Socket. Проверь версию и отключи расширение до проверки."
	case id == walletIDs["trustwallet"] && (m.Version == "2.68" || m.Version == "2.68.0"):
		i.Level = 2
		i.Risk = "trust"
		i.Reason = "Trust Wallet 2.68. Разработчик подтвердил компрометацию этой версии."
	case known == 1:
		i.Level = 1
		i.Risk = "related"
		i.Reason = "Связано с кампанией поддельных расширений по данным Socket. Нужна проверка версии."
	default:
		if chromeID.MatchString(id) {
			name := cleanName.ReplaceAllString(strings.ToLower(m.Name), "")
			for brand, official := range walletIDs {
				if id != official && (name == brand || strings.HasPrefix(name, brand+"wallet") || strings.HasPrefix(name, brand+"extension")) {
					i.Level = 1
					i.Risk = "copy"
					i.Reason = "Название похоже на кошелёк, но ID отличается от известной версии для Chrome. Проверь издателя."
					return
				}
			}
		}
		p := map[string]bool{}
		for _, v := range m.Permissions {
			p[v] = true
		}
		for _, v := range m.Hosts {
			p[v] = true
		}
		for _, s := range m.Scripts {
			for _, v := range s.Matches {
				p[v] = true
			}
		}
		targeted := false
		for entry := range p {
			_, hostname, ok := strings.Cut(entry, "://")
			if !ok {
				continue
			}
			hostname, _, _ = strings.Cut(hostname, "/")
			hostname = strings.TrimPrefix(strings.ToLower(hostname), "*.")
			switch hostname {
			case "axiom.trade", "gmgn.ai", "jup.ag", "uniswap.org", "opensea.io", "metamask.io", "phantom.com", "binance.com", "bybit.com", "okx.com", "coinbase.com", "pump.fun", "hyperliquid.xyz":
				targeted = true
			}
		}
		broad := p["<all_urls>"] || p["*://*/*"] || p["https://*/*"] || p["http://*/*"]
		switch {
		case targeted && (p["cookies"] || p["scripting"] || p["clipboardWrite"] || len(m.Scripts) > 0):
			i.Risk = "finance"
			i.Reason = "Явный доступ к криптосервисам вместе с возможностью работы со страницами, cookies или буфером."
		case p["debugger"]:
			i.Risk = "debugger"
			i.Reason = "Доступ к отладчику вкладок."
		case p["clipboardRead"] && p["clipboardWrite"]:
			i.Risk = "clipboard"
			i.Reason = "Чтение и запись буфера обмена. Проверь, нужна ли эта возможность."
		case broad && p["cookies"]:
			i.Risk = "cookies"
			i.Reason = "Доступ к cookies и широкому кругу сайтов."
		case broad && p["nativeMessaging"]:
			i.Risk = "native"
			i.Reason = "Доступ к сайтам и связь с локальными программами."
		case broad && p["management"]:
			i.Risk = "management"
			i.Reason = "Широкий доступ к сайтам и управление другими расширениями. Проверь издателя и необходимость прав."
		case p["proxy"] && (broad || p["webRequest"]):
			i.Risk = "proxy"
			i.Reason = "Управление прокси вместе с доступом к запросам или сайтам. Проверь, доверяешь ли ты этому сервису."
		case broad && p["downloads.open"]:
			i.Risk = "downloads"
			i.Reason = "Доступ к сайтам и возможность открывать загруженные файлы."
		case broad && p["clipboardWrite"]:
			i.Risk = "write"
			i.Reason = "Расширение может записывать в буфер обмена на разных сайтах. Перепроверяй адреса после вставки."
		case broad && p["webRequestBlocking"]:
			i.Risk = "network"
			i.Reason = "Может менять сетевые запросы на разных сайтах. Проверь назначение расширения."
		case broad && p["clipboardRead"]:
			i.Risk = "read"
			i.Reason = "Доступ к сайтам и чтение буфера обмена."
		}
		if i.Reason != "" {
			i.Level = 1
		}
	}
}

type cachedXPI struct {
	Info   os.FileInfo
	At     time.Time
	Result Item
}

type scanner struct {
	cache, previous map[string]cachedXPI
	Report
	left int64
	dirs int
}

func (s *scanner) entries(path string) []os.DirEntry {
	if s.dirs >= 2500 || s.left <= 0 {
		s.Skipped++
		return nil
	}
	info, e := os.Lstat(path)
	if os.IsNotExist(e) {
		return nil
	}
	if e != nil || !info.IsDir() {
		s.Skipped++
		return nil
	}
	f, e := os.Open(path)
	if e != nil {
		s.Skipped++
		return nil
	}
	defer f.Close()
	s.dirs++
	list, e := f.ReadDir(1025)
	if e != nil && e != io.EOF {
		s.Skipped++
	}
	if len(list) > 1024 {
		list = list[:1024]
		s.Skipped++
	}
	return list
}
func (s *scanner) add(dir, path, browser, profile, id string, firefox bool) {
	if s.Checked >= 1024 || s.left <= 0 {
		s.Skipped++
		return
	}
	i := Item{Browser: browser, Profile: safe(profile), ID: safe(id)}
	if firefox {
		key := filepath.Join(dir, path)
		stat, e := os.Lstat(key)
		old, found := s.previous[key]
		if found && e == nil && stat.Mode().IsRegular() && os.SameFile(stat, old.Info) && stat.ModTime() == old.Info.ModTime() && stat.Size() == old.Info.Size() && time.Since(old.At) < 6*time.Hour {
			s.cache[key] = old
			s.include(old.Result, true)
			return
		}
	}
	m, hash, ok := s.load(dir, path, firefox)
	classify(&i, m, hash)
	if firefox && ok {
		key := filepath.Join(dir, path)
		if stat, e := os.Lstat(key); e == nil && stat.Mode().IsRegular() {
			s.cache[key] = cachedXPI{stat, time.Now(), i}
		}
	}
	s.include(i, ok)
}
func (s *scanner) include(i Item, ok bool) {
	if !ok {
		s.Skipped++
	} else {
		s.Checked++
	}
	if i.Level == 0 && !ok {
		return
	}
	if i.Level == 2 {
		s.High++
	} else if i.Level == 1 {
		s.Review++
	}
	s.Items = append(s.Items, i)
	if len(s.Items)%20 == 0 {
		time.Sleep(15 * time.Millisecond)
	}
}

func (s *scanner) load(dir, path string, xpi bool) (m manifest, hash string, ok bool) {
	limit := int64(1 << 20)
	if xpi {
		limit = 32 << 20
	}
	root, e := os.OpenRoot(dir)
	if e != nil {
		return
	}
	defer root.Close()
	info, e := root.Lstat(path)
	if e != nil || !info.Mode().IsRegular() || info.Size() < 1 || info.Size() > min(limit, s.left) {
		return
	}
	f, e := root.Open(path)
	if e != nil {
		return
	}
	defer f.Close()
	check, e := f.Stat()
	if e != nil || !os.SameFile(info, check) {
		return
	}
	b, e := io.ReadAll(io.LimitReader(f, info.Size()+1))
	s.left -= int64(len(b))
	if e != nil || int64(len(b)) != info.Size() {
		return
	}
	var archive *zip.Reader
	if xpi {
		hash = fmt.Sprintf("%x", sha256.Sum256(b))
		z, e := zip.NewReader(bytes.NewReader(b), int64(len(b)))
		if e != nil {
			return m, hash, false
		}
		archive = z
		x, e := z.Open("manifest.json")
		if e != nil {
			return m, hash, false
		}
		defer x.Close()
		b, e = io.ReadAll(io.LimitReader(x, (1<<20)+1))
		if e != nil || len(b) > 1<<20 {
			return m, hash, false
		}
	}
	ok = json.Unmarshal(b, &m) == nil && m.Version != ""
	if ok && strings.HasPrefix(m.Name, "__MSG_") {
		s.resolveName(root, filepath.Dir(path), archive, &m)
	}
	return
}

type root struct {
	Name, Path string
	Firefox    bool
}

func locations(home string, extra []string) []root {
	var roots []root
	var paths []string
	var firefox []string
	base := filepath.Join(home, ".config")
	if runtime.GOOS == "windows" {
		base = filepath.Join(home, "AppData", "Local")
		if os.Getenv("PULSE_TEST_DIR") == "" && filepath.IsAbs(os.Getenv("LOCALAPPDATA")) {
			base = os.Getenv("LOCALAPPDATA")
		}
		paths = []string{"Google/Chrome/User Data", "Microsoft/Edge/User Data", "BraveSoftware/Brave-Browser/User Data", "Chromium/User Data", "Vivaldi/User Data", "Yandex/YandexBrowser/User Data", "Google/Chrome Beta/User Data"}
		roaming := filepath.Join(home, "AppData", "Roaming")
		if os.Getenv("PULSE_TEST_DIR") == "" && filepath.IsAbs(os.Getenv("APPDATA")) {
			roaming = os.Getenv("APPDATA")
		}
		firefox = []string{filepath.Join(roaming, "Mozilla", "Firefox", "Profiles")}
		roots = append(roots, root{"Opera", filepath.Join(roaming, "Opera Software", "Opera Stable"), false}, root{"Opera GX", filepath.Join(roaming, "Opera Software", "Opera GX Stable"), false})
	} else if runtime.GOOS == "darwin" {
		base = filepath.Join(home, "Library/Application Support")
		paths = []string{"Google/Chrome", "Microsoft Edge", "BraveSoftware/Brave-Browser", "Chromium", "Vivaldi", "Yandex/YandexBrowser", "Google/Chrome Beta", "com.operasoftware.Opera"}
		firefox = []string{filepath.Join(base, "Firefox/Profiles")}
	} else {
		if filepath.IsAbs(os.Getenv("XDG_CONFIG_HOME")) {
			base = os.Getenv("XDG_CONFIG_HOME")
		}
		paths = []string{"google-chrome", "microsoft-edge", "BraveSoftware/Brave-Browser", "chromium", "vivaldi", "yandex-browser", "google-chrome-beta", "opera"}
		firefox = []string{filepath.Join(home, ".mozilla/firefox"), filepath.Join(home, "snap/firefox/common/.mozilla/firefox"), filepath.Join(home, ".var/app/org.mozilla.firefox/.mozilla/firefox"), filepath.Join(base, "mozilla/firefox")}
	}
	for n, p := range paths {
		roots = append(roots, root{[]string{"Chrome", "Edge", "Brave", "Chromium", "Vivaldi", "Яндекс", "Chrome Beta", "Opera"}[n], filepath.Join(base, p), false})
	}
	for _, p := range firefox {
		roots = append(roots, root{"Firefox", p, true})
	}
	for _, p := range extra {
		if filepath.IsAbs(p) {
			roots = append(roots, root{"Chromium", p, false})
		}
	}
	return roots
}

func scan(roots []root, previous map[string]cachedXPI) (Report, map[string]cachedXPI) {
	s := scanner{left: 96 << 20, previous: previous, cache: map[string]cachedXPI{}}
	seen := map[string]bool{}
	for _, r := range roots {
		if seen[r.Path] {
			continue
		}
		seen[r.Path] = true
		for _, profile := range s.entries(r.Path) {
			if !profile.IsDir() {
				if profile.Type()&os.ModeSymlink != 0 && strings.HasPrefix(profile.Name(), "Profile") {
					s.Skipped++
				}
				continue
			}
			dir := filepath.Join(r.Path, profile.Name(), "Extensions")
			if r.Firefox {
				dir = filepath.Join(r.Path, profile.Name(), "extensions")
			} else if profile.Name() == "Extensions" {
				dir = filepath.Join(r.Path, "Extensions")
			}
			list := s.entries(dir)
			if list == nil {
				continue
			}
			s.Profiles++
			for _, id := range list {
				if r.Firefox {
					if strings.HasSuffix(id.Name(), ".xpi") {
						s.add(dir, id.Name(), r.Name, profile.Name(), strings.TrimSuffix(id.Name(), ".xpi"), true)
					} else if id.IsDir() {
						s.add(dir, filepath.Join(id.Name(), "manifest.json"), r.Name, profile.Name(), id.Name(), false)
					} else {
						s.Skipped++
					}
					continue
				}
				if !chromeID.MatchString(id.Name()) {
					continue
				}
				if !id.IsDir() {
					s.Skipped++
					continue
				}
				for _, ver := range s.entries(filepath.Join(dir, id.Name())) {
					if !ver.IsDir() || !versionFolder.MatchString(ver.Name()) {
						s.Skipped++
						continue
					}
					s.add(dir, filepath.Join(id.Name(), ver.Name(), "manifest.json"), r.Name, profile.Name(), id.Name(), false)
				}
			}
		}
	}
	sort.SliceStable(s.Items, func(i, j int) bool { return s.Items[i].Level > s.Items[j].Level })
	s.At = time.Now().Unix()
	return s.Report, s.cache
}

func BrowserChild(parent, child string) bool {
	name := func(s string) string { return strings.TrimSuffix(strings.ToLower(filepath.Base(s)), ".exe") }
	switch name(parent) {
	case "chrome", "brave", "msedge", "firefox", "chromium", "vivaldi", "opera", "yandex", "google chrome", "safari", "microsoft edge", "brave browser":
	default:
		return false
	}
	switch name(child) {
	case "powershell", "pwsh", "mshta", "wscript", "cscript", "cmd", "osascript", "bash", "sh", "zsh", "curl", "wget":
		return true
	}
	return false
}
