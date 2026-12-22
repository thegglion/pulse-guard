package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"
	"unsafe"
)

// Public browser package identifiers are detection signatures. User-specific
// watch lists and additional wallet IDs belong exclusively to the local profile.
var walletIDs = map[string]string{
	"bfnaelmomeimhlpmgjnjophhpkkoljpa": "Phantom",
	"bhhhlbepdkbapadjdnnojkbgioiodbic": "Solflare",
	"iledlaeogohbilgbfhmbgkgmpplbfboh": "Jupiter",
	"nkbihfbeogaeaoehlefnkodbefgpgknn": "MetaMask",
	"omaabbefbmiijedngplfjmnooppbclkk": "Keeper",
	"pdliaogehgdbhbnmkklieghmmjkpigpa": "Bybit",
	"acmacodkjbdgmoleebolmdjonilkdbch": "Rabby",
	"egjidjbpglichdcondbcbdnbeeppgdph": "Trust Wallet",
	"mcohilncbfahbmgdjkbpemcciiolgcge": "OKX",
}
var walletLabel = regexp.MustCompile(`(?i)wallet|кошел[её]к`)
var extensionID = regexp.MustCompile("^[a-p]{32}$")
var versionDir = regexp.MustCompile(`^[0-9]+(?:\.[0-9]+){0,4}(?:_[0-9]+)?$`)
var securityHealth = windows.NewLazySystemDLL("wscapi.dll").NewProc("WscGetSecurityProviderHealth")

func antivirusStatus() string {
	var state uint32
	if securityHealth.Find() != nil {
		return "Нет данных"
	}
	hr, _, _ := securityHealth.Call(4, uintptr(unsafe.Pointer(&state)))
	if hr != 0 || state > 3 {
		return "Нет данных"
	}
	return []string{"В норме", "Требует внимания", "Проблема", "Отложено"}[state]
}

type surface struct {
	roots      []string
	items      map[string]string
	wallets    map[string]string
	extensions int
	findings   []string
	partial    bool
}

func fingerprint(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}
func (s *surface) login() {
	for _, root := range []struct {
		key registry.Key
		id  string
	}{{registry.CURRENT_USER, "HKCU"}, {registry.LOCAL_MACHINE, "HKLM"}} {
		for _, sub := range []string{"Run", "RunOnce"} {
			k, err := registry.OpenKey(root.key, `SOFTWARE\Microsoft\Windows\CurrentVersion\`+sub, registry.QUERY_VALUE)
			if err != nil {
				if err != registry.ErrNotExist {
					s.partial = true
				}
				continue
			}
			names, e := k.ReadValueNames(512)
			if e != nil && e != io.EOF {
				s.partial = true
			}
			for _, name := range names {
				if name == "" || len(name) > 220 {
					continue
				}
				str, _, err := k.GetStringValue(name)
				if err == nil {
					s.items["Запуск · "+root.id+`\`+sub+`\`+name] = fingerprint([]byte(str))
				}
			}
			k.Close()
		}
	}
	for _, base := range []string{os.Getenv("APPDATA"), os.Getenv("ProgramData")} {
		dir := filepath.Join(base, `Microsoft\Windows\Start Menu\Programs\Startup`)
		if !diskLocalDir(dir) {
			continue
		}
		files, e := os.ReadDir(dir)
		if e != nil {
			s.partial = true
			continue
		}
		for _, f := range files {
			if f.IsDir() || lower(f.Name()) == "desktop.ini" {
				continue
			}
			if info, err := f.Info(); err == nil {
				s.items["Запуск · "+filepath.Join(dir, f.Name())] = fmt.Sprint(info.Size(), "/", info.ModTime().UnixNano())
			}
		}
	}
}
func (s *surface) browser(name, root string) {
	if !diskLocalDir(root) {
		return
	}
	profiles, e := os.ReadDir(root)
	if e != nil {
		s.partial = true
		return
	}
	for _, profile := range profiles {
		if !profile.IsDir() || profile.Name() == "Guest Profile" || profile.Name() == "System Profile" {
			continue
		}
		dir := filepath.Join(root, profile.Name(), "Extensions")
		if !diskLocalDir(dir) {
			continue
		}
		ids, e := os.ReadDir(dir)
		if e != nil {
			s.partial = true
			continue
		}
		s.roots = append(s.roots, dir)
		for _, id := range ids {
			if !extensionID.MatchString(id.Name()) {
				continue
			}
			path := filepath.Join(dir, id.Name())
			if !diskLocalDir(path) {
				s.partial = true
				continue
			}
			versions, e := os.ReadDir(path)
			if e != nil {
				s.partial = true
				continue
			}
			s.extensions++
			prefix := name + " · " + profile.Name() + " · "
			if label := personal.WatchExtensions[id.Name()]; label != "" {
				s.findings = append(s.findings, prefix+label)
			}
			for _, ver := range versions {
				if !ver.IsDir() || !versionDir.MatchString(ver.Name()) {
					continue
				}
				folder := filepath.Join(path, ver.Name())
				if !diskLocalDir(folder) {
					s.partial = true
					continue
				}
				manifest := filepath.Join(folder, "manifest.json")
				info, err := os.Lstat(manifest)
				if err != nil || diskReparse(info) || !info.Mode().IsRegular() || info.Size() > 1<<20 {
					s.partial = true
					continue
				}
				data, err := os.ReadFile(manifest)
				if err != nil {
					s.partial = true
					continue
				}
				var head struct{ Name string }
				if json.Unmarshal(data, &head) != nil {
					s.partial = true
					continue
				}
				if strings.HasPrefix(head.Name, "__MSG_") || len(head.Name) > 100 || head.Name == "" {
					head.Name = id.Name()
				}
				wallet := walletIDs[id.Name()]
				if wallet != "" {
					head.Name = wallet
				}
				if wallet == "" && (includes(personal.WalletExtensions, id.Name()) || walletLabel.MatchString(head.Name)) {
					// An unrecognized extension name is only a hint, never a trusted identity.
					wallet = id.Name()
				}
				if wallet != "" {
					s.wallets[prefix+wallet+" · "+ver.Name()] = folder
				}
				all := string(data)
				risk := ""
				for _, flag := range []string{"<all_urls>", "://*", "clipboardRead", "clipboardWrite", "nativeMessaging", "debugger", "proxy", "cookies"} {
					if strings.Contains(all, flag) {
						risk = " · расширенные права"
						break
					}
				}
				s.items["Расширение · "+prefix+id.Name()+" · "+ver.Name()] = head.Name + risk + "|" + fingerprint(data)
			}
		}
	}
}

func inventory() surface {
	s := surface{items: map[string]string{}, wallets: map[string]string{}}
	s.login()
	for name, sub := range map[string]string{"Chrome": `Google\Chrome`, "Edge": `Microsoft\Edge`, "Яндекс": `Yandex\YandexBrowser`, "Brave": `BraveSoftware\Brave-Browser`, "Vivaldi": "Vivaldi"} {
		s.browser(name, filepath.Join(os.Getenv("LOCALAPPDATA"), sub, "User Data"))
	}
	for i, root := range personal.BrowserRoots {
		s.browser(fmt.Sprintf("Chromium %d", i+1), root)
	}
	return s
}

func (d *defense) compare(s surface, av string, at int64) {
	old := d.record.Inventory
	v := &d.view
	if v.AV != av && (av == "Проблема" || av == "Требует внимания") {
		d.add(at, 2, "av", "Проверьте антивирус", av+" по данным Центра безопасности Windows", nil)
	}
	v.AV = av
	v.Extensions = s.extensions
	v.Wallets = len(s.wallets)
	v.LastScan = at
	v.Checked = 0
	v.ScanIssue = ""
	if s.partial {
		v.ScanIssue = "Часть папок или настроек недоступна"
	}
	if len(s.findings) > 0 {
		sort.Strings(s.findings)
		finding := "Найдены файлы из списка наблюдения · " + strings.Join(s.findings[:min(4, len(s.findings))], ", ")
		if len(s.findings) > 4 {
			finding += fmt.Sprintf(" · ещё %d", len(s.findings)-4)
		}
		if finding != v.Finding {
			d.add(at, 1, "extension", "Расширение из списка наблюдения", finding+". Проверьте его состояние в браузере.", nil)
		}
		v.Finding = finding
	} else if !s.partial {
		v.Finding = ""
	}
	if old != nil {
		for key, val := range s.items {
			if prev, exists := old[key]; !exists || prev != val {
				if strings.HasPrefix(key, "Запуск") {
					d.add(at, 1, "startup", "Новая или изменённая запись автозапуска", key, nil)
				} else {
					title := "Новая версия или установка расширения"
					label, _, _ := strings.Cut(val, "|")
					severity := 0
					if exists {
						title = "Манифест изменён в той же версии"
						severity = 2
					} else if strings.Contains(val, "расширенные права") {
						prefix := key[:strings.LastIndex(key, " · ")+len(" · ")]
						severity = 1
						for k, previous := range old {
							if strings.HasPrefix(k, prefix) && strings.Contains(previous, "расширенные права") {
								severity = 0
								break
							}
						}
					}
					d.add(at, severity, "extension", title, label+" · "+key, nil)
				}
			}
		}
		for key := range d.record.WalletHashes {
			if _, exists := s.wallets[key]; !exists && !s.partial {
				d.add(at, 0, "wallet", "Версия кошелька больше не найдена", key, nil)
				delete(d.record.WalletHashes, key)
			}
		}
	}
	if !s.partial || old == nil {
		d.record.Inventory = s.items
	}
	d.changed()
}

// Hash code only. Never traverse the profile's extension storage, wallet
// vaults or browser databases. Slow sequential reads keep disk bursts small.
func walletDigest(dir string, pause time.Duration) (string, int, error) {
	if !diskLocalDir(dir) {
		return "", 0, os.ErrPermission
	}
	h := sha256.New()
	buf := make([]byte, 128<<10)
	count := 0
	var total, batch int64
	err := filepath.WalkDir(dir, func(path string, entry os.DirEntry, e error) error {
		if e != nil {
			return e
		}
		if entry.IsDir() && entry.Name() == "_metadata" {
			return filepath.SkipDir
		}
		info, e := entry.Info()
		if e != nil || diskReparse(info) {
			return os.ErrPermission
		}
		if entry.IsDir() {
			return nil
		}
		switch lower(filepath.Ext(path)) {
		case ".js", ".mjs", ".wasm", ".html", ".css":
		default:
			if entry.Name() != "manifest.json" {
				return nil
			}
		}
		count++
		if count > 12000 || !info.Mode().IsRegular() || info.Size() > 128<<20 || total+info.Size() > 512<<20 {
			return os.ErrInvalid
		}
		fmt.Fprintf(h, "%s\x00%d\x00", path[len(dir):], info.Size())
		f, e := os.Open(path)
		if e != nil {
			return e
		}
		defer f.Close()
		for remaining := info.Size(); remaining > 0; {
			n, e := io.ReadFull(f, buf[:min(int64(len(buf)), remaining)])
			if e != nil {
				return e
			}
			h.Write(buf[:n])
			total += int64(n)
			batch += int64(n)
			remaining -= int64(n)
			if batch >= 512<<10 {
				time.Sleep(pause)
				batch = 0
			}
		}
		return nil
	})
	if err == nil && count == 0 {
		err = os.ErrNotExist
	}
	return hex.EncodeToString(h.Sum(nil)), count, err
}

func (d *defense) verifyWallet(key, hash string, n int, err error, at int64) {
	if d.record.WalletHashes == nil {
		d.record.WalletHashes = map[string]string{}
	}
	old := d.record.WalletHashes[key]
	if err != nil {
		d.view.ScanIssue = "Не все версии кошельков доступны для сверки"
		d.add(at, 1, "wallet", "Не удалось проверить файлы кошелька", key, nil)
	} else if old != "" && old != hash {
		d.view.ScanIssue = "Есть изменения файлов кошелька"
		d.add(at, 2, "wallet", "Изменены файлы кошелька без смены версии", key+". Приостановите подпись операций и проверьте расширение.", nil)
	} else {
		d.record.WalletHashes[key] = hash
		d.view.Checked += n
	}
}
func (d *defense) scanLoop() {
	// Poll AV and configuration separately from the throttled integrity pass.
	go func() {
		tick := time.NewTicker(60 * time.Second)
		defer tick.Stop()
		for range tick.C {
			av := antivirusStatus()
			d.mu.Lock()
			if d.view.AV != av && (av == "Проблема" || av == "Требует внимания") {
				d.add(time.Now().Unix(), 2, "av", "Проверьте антивирус", av+" по данным Центра безопасности Windows", nil)
			}
			d.view.AV = av
			d.mu.Unlock()
		}
	}()
	stamps := map[string]string{}
	var lastFull time.Time
	for {
		s, av := inventory(), antivirusStatus()
		d.watchRoots <- append([]string{}, s.roots...)
		d.mu.Lock()
		d.compare(s, av, time.Now().Unix())
		d.mu.Unlock()
		full := time.Since(lastFull) > 12*time.Hour
		if full {
			lastFull = time.Now()
		}
		next := map[string]string{}
		for key, dir := range s.wallets {
			stamp, n := walletStamp(dir)
			d.mu.Lock()
			prev := d.record.WalletHashes[key]
			if !full && prev != "" && stamp != "" && stamp == stamps[key] {
				d.view.Checked += n
				next[key] = stamp
				d.mu.Unlock()
				continue
			}
			d.view.Progress = key
			d.mu.Unlock()
			hash, count, err := walletDigest(dir, 75*time.Millisecond)
			d.mu.Lock()
			d.verifyWallet(key, hash, count, err, time.Now().Unix())
			if err == nil && (prev == "" || prev == hash) {
				next[key] = stamp
			}
			d.mu.Unlock()
		}
		stamps = next
		d.mu.Lock()
		d.view.Progress = ""
		d.view.LastScan = time.Now().Unix()
		d.changed()
		d.mu.Unlock()
		select {
		case <-time.After(5 * time.Minute):
		case <-d.rescan:
			// Coalesce unpacking and renaming during browser updates.
			time.Sleep(15 * time.Second)
		}
	}
}
func walletStamp(dir string) (string, int) {
	h := sha256.New()
	n := 0
	err := filepath.WalkDir(dir, func(path string, e os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if e.Name() == "_metadata" && e.IsDir() {
			return filepath.SkipDir
		}
		f, err := e.Info()
		if err != nil || diskReparse(f) {
			return os.ErrPermission
		}
		if e.IsDir() {
			return nil
		}
		switch lower(filepath.Ext(path)) {
		case ".js", ".mjs", ".wasm", ".html", ".css":
		default:
			if e.Name() != "manifest.json" {
				return nil
			}
		}
		n++
		fmt.Fprintf(h, "%s\x00%d:%d\n", path[len(dir):], f.Size(), f.ModTime().UnixNano())
		return nil
	})
	if err != nil {
		return "", 0
	}
	return hex.EncodeToString(h.Sum(nil)), n
}
