package main

import (
	"encoding/xml"
	"fmt"
	"golang.org/x/sys/windows"
	"path/filepath"
	"strings"
	"time"
	"unsafe"
)

func (d *defense) enqueueCheck() {
	select {
	case d.rescan <- true:
	default:
	}
}
func (d *defense) watchExtensions() {
	changes := make(chan change, 512)
	lost := make(chan string, 16)
	live := map[string]*fileWatch{}
	for {
		select {
		case roots := <-d.watchRoots:
			if roots == nil {
				for _, w := range live {
					w.close()
				}
				return
			}
			partial := false
			for path, w := range live {
				stopped := false
				select {
				case <-w.done:
					stopped = true
				default:
				}
				if stopped || !includes(roots, path) {
					w.close()
					delete(live, path)
				}
			}
			for _, path := range roots {
				if live[path] != nil {
					continue
				}
				if len(live) >= 24 || !diskLocalDir(path) {
					partial = true
					continue
				}
				if w := beginWatch(path, changes, lost); w != nil {
					live[path] = w
				} else {
					partial = true
				}
			}
			d.mu.Lock()
			d.view.Watchers = len(live)
			d.view.WatchIssue = ""
			if partial {
				d.view.WatchIssue = "Часть профилей доступна только при периодической сверке"
			}
			d.mu.Unlock()
		case root := <-lost:
			if w := live[root]; w != nil {
				select {
				case <-w.done:
					w.close()
					delete(live, root)
				default:
				}
			}
			d.mu.Lock()
			d.view.Watchers = len(live)
			d.view.WatchIssue = "Потеряны события файловой системы. Назначена повторная сверка."
			d.mu.Unlock()
			d.enqueueCheck()
		case c := <-changes:
			if !filepath.IsLocal(c.path) {
				continue
			}
			parts := strings.Split(c.path, `\`)
			if len(parts) < 1 || !extensionID.MatchString(parts[0]) {
				continue
			}
			if len(parts) > 2 && parts[2] == "_metadata" {
				continue
			}
			d.enqueueCheck()
			if wallet := walletIDs[parts[0]]; wallet != "" && len(parts) > 2 && versionDir.MatchString(parts[1]) {
				switch lower(filepath.Ext(c.path)) {
				case ".js", ".mjs", ".wasm", ".html", ".css", ".json":
					d.mu.Lock()
					// A normal update creates a new version directory. Report direct
					// writes into an existing version even if the change is rolled back.
					if c.action == windows.FILE_ACTION_MODIFIED && d.knownWallet(c.root, wallet, parts[1]) {
						d.add(time.Now().Unix(), 1, "wallet", "Запись в существующую версию кошелька", wallet+" · "+parts[1]+". Назначена сверка файлов. Возможно обновление браузера.", nil)
					}
					d.mu.Unlock()
				}
			}
		}
	}
}
func (d *defense) knownWallet(root, wallet, version string) bool {
	profile := filepath.Base(filepath.Dir(root))
	suffix := " · " + profile + " · " + wallet + " · " + version
	for k := range d.record.WalletHashes {
		if strings.HasSuffix(k, suffix) {
			return true
		}
	}
	return false
}

var evtDLL = windows.NewLazySystemDLL("wevtapi.dll")
var evtClose = evtDLL.NewProc("EvtClose")
var evtNext = evtDLL.NewProc("EvtNext")
var evtRender = evtDLL.NewProc("EvtRender")
var evtQuery = evtDLL.NewProc("EvtQuery")

// A bounded query of the local Defender operational log. Only system fields
// are retained. The XML may include command lines, so it never enters logs.
type winAlert struct {
	System struct {
		ID      int    `xml:"EventID"`
		Record  uint64 `xml:"EventRecordID"`
		Created struct {
			At string `xml:"SystemTime,attr"`
		} `xml:"TimeCreated"`
	}
}

func readDefenderAlert(handle uintptr) (winAlert, bool) {
	var used, props uint32
	var a winAlert
	defer evtClose.Call(handle)
	evtRender.Call(0, handle, 1, 0, 0, uintptr(unsafe.Pointer(&used)), uintptr(unsafe.Pointer(&props)))
	if used == 0 || used > 512<<10 {
		return a, false
	}
	buf := make([]uint16, (used+1)/2)
	ok, _, _ := evtRender.Call(0, handle, 1, uintptr(used), uintptr(unsafe.Pointer(&buf[0])), uintptr(unsafe.Pointer(&used)), uintptr(unsafe.Pointer(&props)))
	if ok == 0 {
		return a, false
	}
	err := xml.Unmarshal([]byte(windows.UTF16ToString(buf)), &a)
	clear(buf)
	return a, err == nil && a.System.Record > 0
}
func latestDefender(since int64) ([]winAlert, bool) {
	log := windows.StringToUTF16Ptr("Microsoft-Windows-Windows Defender/Operational")
	filter := windows.StringToUTF16Ptr(fmt.Sprintf("*[System[(EventID=1116 or EventID=1118 or EventID=1119 or EventID=5001 or EventID=5013) and TimeCreated[@SystemTime >= '%s']]]", time.Unix(since, 0).UTC().Format("2006-01-02T15:04:05.000Z")))
	q, _, _ := evtQuery.Call(0, uintptr(unsafe.Pointer(log)), uintptr(unsafe.Pointer(filter)), 0x201)
	if q == 0 {
		return nil, false
	}
	defer evtClose.Call(q)
	var result []winAlert
	for range 32 {
		var h uintptr
		var count uint32
		ok, _, err := evtNext.Call(q, 1, uintptr(unsafe.Pointer(&h)), 1000, 0, uintptr(unsafe.Pointer(&count)))
		if ok == 0 {
			return result, err == windows.ERROR_NO_MORE_ITEMS
		}
		if a, ok := readDefenderAlert(h); ok {
			result = append(result, a)
		} else {
			return result, false
		}
	}
	return result, true
}
func (d *defense) defenderEvents() {
	d.mu.Lock()
	since := d.record.Last
	if since <= 0 {
		since = d.view.Since
	}
	d.mu.Unlock()
	var lastID uint64
	for {
		now := time.Now().Unix()
		list, ok := latestDefender(max(since-3, now-86400))
		d.mu.Lock()
		d.view.DefenderLog = ok
		for i := len(list) - 1; i >= 0; i-- {
			a := list[i].System
			if a.Record <= lastID {
				continue
			}
			lastID = a.Record
			title := map[int]string{1116: "Defender обнаружил угрозу", 1118: "Ошибка обработки угрозы", 1119: "Критическая ошибка обработки угрозы", 5001: "Защита в реальном времени отключена", 5013: "Defender заблокировал попытку изменить защиту"}[a.ID]
			stamp, e := time.Parse(time.RFC3339Nano, a.Created.At)
			if e != nil {
				stamp = time.Now()
			}
			d.add(stamp.Unix(), 2, "av", title, fmt.Sprintf("Событие Windows %d · запись %d. Откройте журнал защиты.", a.ID, a.Record), nil)
		}
		d.mu.Unlock()
		if ok {
			since = now
		}
		time.Sleep(45 * time.Second)
	}
}
