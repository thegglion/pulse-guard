package main

import (
	"encoding/json"
	"fmt"
	"maps"
	"os"
	"path/filepath"
	"pulse/internal/shield"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"time"
)

const awayAfter = 300

type defenseEvent struct {
	ID                              uint64
	At                              int64
	Kind, Title, Detail, Name, Path string
	PID, Parent, Level              int
	Away                            bool
}
type defenseRecord struct {
	Next, Read   uint64
	Archived     uint64 `json:",omitempty"`
	JournalLoss  uint64 `json:",omitempty"`
	Last         int64
	Events       []defenseEvent
	Inventory    map[string]string
	WalletHashes map[string]string
}
type defenseSummary struct {
	At, Idle, Since, AwaySince, LastScan, NetAt, GPUAt   int64
	Unread, Processes, TCP, Wallets, Checked, Extensions int
	Clip, Network, GPU                                   bool
	AV, Progress                                         string
	Watchers                                             int
	WatchIssue                                           string
	DefenderLog                                          bool
	GPUUse                                               float64
	Issue, ScanIssue, Finding                            string
}
type defenseReport struct {
	defenseSummary
	Events []defenseEvent
	Read   uint64
}
type defense struct {
	engineTotal           float64
	coverage              *coverageGuard
	mu                    sync.Mutex
	writerMu              sync.Mutex
	pendingEvents         []defenseEvent
	view                  defenseSummary
	record                defenseRecord
	path                  string
	dirty, blocked        bool
	lastFlush, lastNotice int64
	returnAt              int64
	queue                 chan struct{}
	watchRoots            chan []string
	rescan                chan bool
	clipReady             atomic.Bool
	clips                 chan clipSwitch
	clipLast              clipSwitch // owned by widget thread
	tracks                map[procIdentity]*behavior
	net                   map[int]int
	gpu                   map[int]float64
}
type behavior struct {
	name, path                                     string
	pid, parent                                    int
	activeCPU, activeGPU                           float64
	high, highGPU, low                             int
	bornAway, noted, observedNet, raised, reported bool
	lastHot, started                               int64
	peak, peakGPU                                  float64
}

func (d *defense) start(dir string) {
	d.init(filepath.Join(dir, "Guard", "history.json"))
	d.watchRoots = make(chan []string, 1)
	d.rescan = make(chan bool, 1)
	go d.watchExtensions()
	go d.defenderEvents()
	go d.writer()
	go d.scanLoop()
	go d.metrics()
}

func (d *defense) init(path string) {
	d.path = path
	d.queue = make(chan struct{}, 1)
	d.clips = make(chan clipSwitch, 32)
	d.tracks = make(map[procIdentity]*behavior)
	d.view.Since = time.Now().Unix()
	d.view.Idle = -1
	dir := filepath.Dir(path)
	if os.MkdirAll(dir, 0700) != nil || !diskLocalDir(dir) {
		d.blocked = true
	} else if st, err := os.Lstat(path); err == nil {
		if diskReparse(st) || st.Size() > 8<<20 {
			d.blocked = true
		} else if b, e := os.ReadFile(path); e != nil || json.Unmarshal(b, &d.record) != nil || len(d.record.Events) > 500 {
			d.blocked = true
			d.record = defenseRecord{}
		}
	} else if !os.IsNotExist(err) {
		d.blocked = true
	}
	if d.blocked {
		d.view.Issue = "История недоступна. Запись только в памяти"
	} else {
		// On the first upgrade, import the existing window before any eviction.
		for _, event := range d.record.Events {
			if event.ID > d.record.Archived {
				d.pendingEvents = append(d.pendingEvents, event)
			}
		}
	}
	d.add(d.view.Since, 0, "system", "Наблюдение запущено", "", nil)
	if d.record.Last > 0 && d.view.Since-d.record.Last > 180 {
		d.add(d.view.Since, 0, "gap", "Перерыв в наблюдении", fmt.Sprintf("Последняя запись была %d мин назад. Возможны сон или выход из Pulse.", (d.view.Since-d.record.Last)/60), nil)
	}
}

func (d *defense) changed() {
	d.dirty = true
	select {
	case d.queue <- struct{}{}:
	default:
	}
}
func (d *defense) writer() {
	for range d.queue {
		time.Sleep(250 * time.Millisecond)
		d.flush()
	}
}
func (d *defense) flush() {
	d.writerMu.Lock()
	defer d.writerMu.Unlock()
	d.mu.Lock()
	if !d.dirty || d.blocked {
		d.mu.Unlock()
		return
	}
	d.record.Last = time.Now().Unix()
	d.lastFlush = d.record.Last
	// Only this goroutine writes. All fields are copied before releasing mu.
	snapshot := d.record
	pending := slices.Clone(d.pendingEvents)
	snapshot.Events = slices.Clone(snapshot.Events)
	snapshot.WalletHashes = maps.Clone(snapshot.WalletHashes)
	d.dirty = false
	d.mu.Unlock()
	var err, logErr error
	if len(pending) > 0 {
		logErr = appendGuardJournal(filepath.Dir(d.path), pending, 64<<20)
		if logErr == nil {
			snapshot.Archived = pending[len(pending)-1].ID
		}
	}
	if !diskLocalDir(filepath.Dir(d.path)) {
		err = os.ErrPermission
	} else if st, e := os.Lstat(d.path + ".new"); e == nil && diskReparse(st) {
		err = os.ErrPermission
	} else {
		err = atomicFile(d.path, snapshot)
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	if logErr == nil && len(pending) > 0 {
		d.record.Archived = snapshot.Archived
		d.pendingEvents = slices.Delete(d.pendingEvents, 0, len(pending))
	}
	switch {
	case err != nil:
		d.view.Issue = "Не удалось записать историю. Повтор через минуту"
	case logErr != nil:
		d.view.Issue = "Архив событий недоступен. Повтор через минуту"
	case d.record.JournalLoss != 0:
		d.view.Issue = fmt.Sprintf("Переполнение очереди архива. Пропущено событий за время работы · %d", d.record.JournalLoss)
	default:
		d.view.Issue = ""
	}
}
func (d *defense) statusLocked() defenseSummary {
	x := d.view
	x.Clip = d.clipReady.Load()
	for _, e := range d.record.Events {
		if e.Level > 0 && e.ID > d.record.Read {
			x.Unread++
		}
	}
	return x
}
func (d *defense) summary() defenseSummary {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.statusLocked()
}
func (d *defense) snapshot() defenseReport {
	d.mu.Lock()
	defer d.mu.Unlock()
	return defenseReport{d.statusLocked(), slices.Clone(d.record.Events), d.record.Read}
}
func (d *defense) ack(id uint64) bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	if id == 0 || id > d.record.Next {
		return false
	}
	d.record.Read = max(id, d.record.Read)
	d.changed()
	return true
}

// Caller holds mu or is initializing. High frequency informational events
// must not evict security findings from the journal.
func (d *defense) add(at int64, level int, kind, title, detail string, b *behavior) {
	e := defenseEvent{At: at, Kind: kind, Level: level, Title: title, Detail: detail, Away: d.view.Idle >= awayAfter}
	if b != nil {
		e.Name = b.name
		e.PID = b.pid
		e.Parent = b.parent
		e.Path = b.path
	}
	events := d.record.Events
	if level > 0 {
		for i := len(events) - 1; i >= 0 && events[i].At >= at-900; i-- {
			old := events[i]
			if old.Kind == kind && old.Title == title && old.Path == e.Path && old.Name == e.Name && old.Detail == detail {
				return
			}
		}
	}
	d.record.Next++
	e.ID = d.record.Next
	if d.path != "" && !d.blocked {
		if len(d.pendingEvents) < 4096 {
			d.pendingEvents = append(d.pendingEvents, e)
		} else {
			d.record.JournalLoss++
		}
	}
	d.changed()
	if len(events) >= 500 {
		drop := 0
		for i, v := range events {
			if v.Level == 0 || v.ID <= d.record.Read {
				drop = i
				break
			}
		}
		if events[drop].Level > 0 && events[drop].ID > d.record.Read && level == 0 {
			return
		}
		events = slices.Delete(events, drop, drop+1)
	}
	d.record.Events = append(events, e)
	if level > 0 && at-d.lastNotice >= 45 && os.Getenv("PULSE_TEST_DIR") == "" && d.path != "" {
		d.lastNotice = at
		text := strings.ReplaceAll(title+" · "+e.Name+"  "+detail, "\x00", "")
		go showCapacityWarning(text, 3)
	}
}

func unusualLocation(path string) bool {
	p := lower(path)
	for _, s := range []string{`\temp\`, `\downloads\`, `\users\public\`, `\appdata\roaming\`, `\appdata\local\temp\`, `\$recycle.bin\`} {
		if strings.Contains(p, s) {
			return true
		}
	}
	return false
}
func (d *defense) sample(procs []Proc, raw map[int]RawProc, at int64) {
	if d.tracks == nil {
		return
	}
	idle := inputIdle()
	d.mu.Lock()
	defer d.mu.Unlock()
	d.observe(procs, raw, at, idle)
	for len(d.clips) > 0 {
		c := <-d.clips
		p, ok := raw[c.pid]
		b := &behavior{pid: c.pid, name: p.Name, path: p.Exe, parent: p.Parent}
		if !ok || p.Born/10000000-11644473600 > c.at.Unix() {
			b = &behavior{pid: c.pid}
		}
		d.add(c.at.Unix(), 1, "clip", "Быстрая смена владельца буфера", fmt.Sprintf("После PID %d текст перезаписан фоновым процессом за %d мс. Сверьте адрес получателя. Возможен менеджер буфера.", c.before, c.elapsed), b)
	}
}
func (d *defense) observe(procs []Proc, raw map[int]RawProc, at, idle int64) {
	v := &d.view
	reset := v.At == 0 || at-v.At > 20 || at < v.At || idle < 0 || v.Idle < 0
	if v.At > 0 && at-v.At > 20 {
		d.add(at, 0, "gap", "Пропуск замеров", fmt.Sprintf("%d с без данных. Сравнение начато заново.", at-v.At), nil)
	}
	if reset {
		clear(d.tracks)
		v.AwaySince = 0
	}
	away := idle >= awayAfter
	returning := !reset && v.Idle >= awayAfter && !away
	v.Idle = idle
	v.Processes = len(procs)
	v.At = at
	if away && v.AwaySince == 0 {
		v.AwaySince = at
		d.add(at, 0, "away", "Начало наблюдения в простое", "Нет ввода не менее пяти минут", nil)
	} else if returning {
		d.add(at, 0, "away", "Возврат к компьютеру", fmt.Sprintf("Под наблюдением в простое %d мин. Сравниваю активность ещё 30 с.", (at-v.AwaySince)/60), nil)
	}
	if returning {
		d.returnAt = at
	}
	after := !away && v.AwaySince > 0 && at-d.returnAt <= 30
	if !away && !after {
		v.AwaySince = 0
	}
	for _, p := range procs {
		r := raw[p.PID]
		id := procIdentity{p.PID, r.Born}
		b := d.tracks[id]
		if b == nil {
			b = &behavior{name: p.Name, pid: p.PID, parent: p.Parent, path: r.Exe, started: at, bornAway: away && !reset}
			d.tracks[id] = b
			if parent, ok := raw[p.Parent]; ok && parent.Born <= r.Born && shield.BrowserChild(parent.Name, p.Name) {
				d.add(at, 1, "browser", "Браузер запустил командный процесс", parent.Name+" → "+p.Name+". Проверь, ожидал ли ты этот запуск. Возможна работа внешнего приложения.", b)
			}
			if d.coverage != nil && b.path != "" && p.Kind != "self" {
				select {
				case d.coverage.launches <- *b:
				default:
					d.coverage.mu.Lock()
					d.coverage.view.Dropped++
					d.coverage.mu.Unlock()
				}
			}
			if b.bornAway && p.Kind != "self" {
				d.add(at, 0, "launch", "Запуск во время простоя", "Впервые замечен при отсутствии ввода", b)
			}
		}
		if reset {
			continue
		}
		if !away && !after {
			// Freeze the reference before a delayed activation can become normal.
			if idle < 30 {
				b.activeCPU = .85*b.activeCPU + .15*p.CPU
			}
			b.bornAway = false
			b.raised = false
			b.reported = false
			b.high = 0
			b.highGPU = 0
			b.peak = 0
			b.peakGPU = 0
			b.lastHot = 0
			b.low = 0
		}
		if d.view.NetAt >= b.started && at-d.view.NetAt < 18 && d.net[p.PID] > 0 {
			if !b.observedNet && (b.bornAway || unusualLocation(b.path) || isScriptHost(p.Name)) && !b.noted {
				level := 0
				if b.bornAway && unusualLocation(b.path) || isScriptHost(p.Name) || strings.Contains(lower(b.path), `\temp\`) || strings.Contains(lower(b.path), `\downloads\`) {
					level = 1
				}
				d.add(at, level, "network", "Внешнее соединение", fmt.Sprintf("Внешних TCP-соединений %d. Проверьте происхождение программы и путь запуска.", d.net[p.PID]), b)
				b.noted = true
			}
			b.observedNet = true
		}
		if away {
			if p.CPU >= max(4, b.activeCPU+3) {
				b.high++
			} else {
				b.high = 0
			}
			b.peak = max(b.peak, p.CPU)
			if b.high >= 5 {
				b.lastHot = at
				if !b.raised {
					d.add(at, 0, "load", "Рост CPU в простое", fmt.Sprintf("CPU %.1f%%, до простоя %.1f%%", b.peak, b.activeCPU), b)
					b.raised = true
				}
			}
			if b.high == 20 && (b.bornAway || b.observedNet || unusualLocation(b.path)) {
				d.add(at, 1, "sustained", "Длительная нагрузка в простое", fmt.Sprintf("Около минуты повышенной нагрузки. Пик CPU %.1f%%. Проверьте, запускали ли вы эту задачу.", b.peak), b)
			}
		} else if after && b.raised && !b.reported && at-b.lastHot <= 45 {
			if p.CPU <= max(1, b.activeCPU+1) && (b.peakGPU < 40 || (d.view.GPUAt >= d.returnAt && d.view.GPU && d.gpu[p.PID] < 15)) {
				b.low++
			} else {
				b.low = 0
			}
			if b.low >= 2 {
				d.faded(at, b, "Нагрузка упала после возврата")
			}
		}
	}
	for id, b := range d.tracks {
		if r, ok := raw[id.pid]; ok && r.Born == id.born {
			continue
		}
		if after && !b.reported && (b.raised && at-b.lastHot <= 45 || b.bornAway && b.observedNet) {
			d.faded(at, b, "Процесс завершился при возврате")
		} else if b.bornAway && away {
			d.add(at, 0, "exit", "Завершение в простое", fmt.Sprintf("Наблюдался %d с, пик CPU %.1f%%", at-b.started, b.peak), b)
		}
		delete(d.tracks, id)
	}
	if at-d.lastFlush >= 60 {
		d.changed()
	}
}
func (d *defense) faded(at int64, b *behavior, title string) {
	b.reported = true
	d.add(at, 1, "return", title, fmt.Sprintf("Пики в простое: CPU %.1f%%, GPU %.1f%%. Возможна штатная задача Windows.", b.peak, b.peakGPU), b)
}
func isScriptHost(name string) bool {
	switch lower(name) {
	case "mshta.exe", "wscript.exe", "cscript.exe", "powershell.exe", "pwsh.exe", "regsvr32.exe", "rundll32.exe":
		return true
	}
	return false
}
