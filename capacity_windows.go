package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"golang.org/x/sys/windows"
	"io"
	"math"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"pulse/internal/desktop"
	"strings"
	"syscall"
	"time"
	"unsafe"
)

type freeSample struct {
	at          int64
	free, total uint64
}
type diskTrend struct{ samples []freeSample }

func (t *diskTrend) update(now int64, free, total uint64, threshold float64) (rate float64, seconds int64) {
	if total == 0 || free > total {
		t.samples = nil
		return
	}
	a := t.samples
	if n := len(a); n > 0 && (a[n-1].total != total || now <= a[n-1].at || now-a[n-1].at > 20) {
		a = nil
	}
	a = append(a, freeSample{now, free, total})
	for len(a) > 1 && now-a[0].at > 300 {
		a = a[1:]
	}
	t.samples = a
	elapsed := now - a[0].at
	if elapsed < 60 || free >= a[0].free {
		return
	}
	rate = float64(a[0].free-free) / float64(elapsed)
	// A single abrupt copy or a brief burst is not a continuous stream.
	var spans int
	recent := a[0]
	for i := 1; i < len(a); i++ {
		if now-a[i].at >= 24 {
			recent = a[i]
		}
		if a[i-1].free > a[i].free {
			spans++
		}
	}
	remaining := float64(free) - threshold*gib
	if spans < 3 || remaining <= 0 || rate < 1<<10 || recent.free <= free || float64(recent.free-free)/float64(now-recent.at) < rate*.1 {
		return rate, 0
	}
	seconds = int64(math.Ceil(remaining / rate))
	return
}

type alarmNote struct {
	level     int
	key, text string
}

func assess(w WidgetData, s HealthSettings) (int, string, []alarmNote) {
	var notes []alarmNote
	var soon DiskReserve
	if len(w.Disks) == 0 {
		notes = append(notes, alarmNote{1, "disks", "Нет показаний локальных дисков"})
	}
	for _, item := range append(append([]DiskReserve{}, w.Disks...), DiskReserve{Drive: "RAM", Free: w.RAMFree, Total: w.RAMTotal, Limit: s.RAM}) {
		if item.Total == 0 {
			notes = append(notes, alarmNote{1, "missing" + item.Drive, "Нет показаний " + item.Drive})
			continue
		}
		ratio := float64(item.Free) / gib / item.Limit
		if ratio <= 1 {
			severity := 1
			if ratio <= .5 {
				severity = 2
			}
			notes = append(notes, alarmNote{severity, item.Drive, strings.ReplaceAll(fmt.Sprintf("%s · свободно %.1f ГиБ", item.Drive, float64(item.Free)/gib), ".", ",")})
		}
		if item.Seconds > 0 && item.Seconds <= 3600 {
			sev := 1
			if item.Seconds <= 900 {
				sev = 2
			}
			notes = append(notes, alarmNote{sev, "ETA:" + item.Drive, fmt.Sprintf("%s до порога около %d мин", item.Drive, (item.Seconds+59)/60)})
		}
		if item.Seconds > 3600 && item.Seconds < 86400 && (soon.Seconds == 0 || item.Seconds < soon.Seconds) {
			soon = item
		}
	}
	if len(notes) == 0 {
		if soon.Seconds > 0 {
			return 0, fmt.Sprintf("%s до порога около %d ч", soon.Drive, (soon.Seconds+1800)/3600), nil
		}
		return 0, "Запас в норме", nil
	}
	top := notes[0]
	for _, n := range notes {
		if n.level > top.level {
			top = n
		}
	}
	msg := top.text
	if len(notes) > 1 {
		msg += fmt.Sprintf(" · ещё %d", len(notes)-1)
	}
	return top.level, msg, notes
}

type warningGate struct {
	prior int
	count int
	sent  int
	last  int64
}

func (g *warningGate) warn(at int64, level int) bool {
	if level == 0 {
		g.prior = 0
		g.count = 0
		return false
	}
	if level != g.prior {
		g.count = 0
		g.prior = level
	}
	g.count++
	// Two samples for a warning, immediate escalation for a critical reading.
	if g.count < 2 && level == 1 {
		return false
	}
	if g.last > 0 && level <= g.sent && at >= g.last && at-g.last < 900 {
		return false
	}
	g.sent = level
	g.last = at
	return true
}
func (h *healthTracker) current() Monitoring { h.mu.RLock(); defer h.mu.RUnlock(); return h.state }
func (m *Monitor) monitoring() Monitoring {
	v := m.health.current()
	v.Share = m.share.snapshot()
	v.ProfileIssue = profileWarning
	marks, problem, _ := m.marks.snapshot()
	v.AutoCount = markCount(marks, "Авто")
	v.AutoError = m.auto.errorText()
	if problem != "" {
		v.AutoError = problem
	}
	return v
}
func (m *Monitor) measureCapacity(trends map[string]*diskTrend, gates map[string]*warningGate) {
	d := WidgetData{At: time.Now().Unix()}
	now := cpuReading()
	prev := m.lastCPU
	m.lastCPU = now
	if prev.kernel != 0 && now.kernel > prev.kernel && now.user >= prev.user && now.idle >= prev.idle {
		total := now.kernel - prev.kernel + now.user - prev.user
		d.CPU = 100 * (1 - min(1, float64(now.idle-prev.idle)/float64(total)))
		d.CPUReady = true
	}
	m.defense.mu.Lock()
	d.GPUReady = m.defense.view.GPU && d.At-m.defense.view.GPUAt <= 25
	d.GPU = m.defense.engineTotal
	m.defense.mu.Unlock()
	m.mu.RLock()
	if d.At-m.live.At <= 12 && m.live.Status.LiveError == "" {
		d.RAMTotal = m.live.Total
		d.RAMFree = m.live.Available
	}
	initial := m.live.At == 0 && m.live.Status.LiveError == ""
	m.mu.RUnlock()
	if initial {
		return
	}
	report := m.volumes.Snapshot()
	h := &m.health
	h.mu.Lock()
	s := h.state.Settings
	d.Style = s.Style
	d.Visible = s.Visible
	present := map[string]bool{}
	for _, v := range report.Disks {
		key := filepath.VolumeName(v.Path)
		present[key] = true
		if trends[key] == nil {
			trends[key] = &diskTrend{}
		}
		limit := s.limit(key, v.Total)
		rate, secs := trends[key].update(d.At, v.Free, v.Total, limit)
		d.Disks = append(d.Disks, DiskReserve{key, v.Free, v.Total, limit, rate, secs})
	}
	for key := range trends {
		if !present[key] {
			delete(trends, key)
		}
	}
	level, msg, notes := assess(d, s)
	d.Severity = level
	d.Message = msg
	h.state.Data = d
	h.mu.Unlock()
	var notify []string
	priority := 0
	keys := map[string]bool{}
	for key := range gates {
		keys[key] = true
	}
	for _, n := range notes {
		keys[n.key] = true
	}
	for key := range keys {
		if gates[key] == nil {
			gates[key] = &warningGate{}
		}
		var n alarmNote
		for _, v := range notes {
			if v.key == key {
				n = v
			}
		}
		if !s.Alerts {
			gates[key] = &warningGate{}
			continue
		}
		if gates[key].warn(d.At, n.level) {
			priority = max(priority, n.level)
			notify = append(notify, n.text)
		}
	}
	if len(notify) > 0 {
		text := strings.Join(notify, "\n")
		delivered := os.Getenv("PULSE_TEST_DIR") != "" || showCapacityWarning(text, priority)
		if !delivered {
			text += " · Уведомление Windows недоступно"
		}
		m.mu.Lock()
		m.event(Event{Kind: "system", Name: "Запас ресурсов", Detail: text})
		m.mu.Unlock()
	}
}
func (m *Monitor) capacityLoop() {
	trends := map[string]*diskTrend{}
	gates := map[string]*warningGate{}
	tick := time.NewTicker(3 * time.Second)
	defer tick.Stop()
	for {
		m.measureCapacity(trends, gates)
		<-tick.C
	}
}

// Use our own tray icon from energye/systray. Do not target an identically
// named window belonging to another process.
func trayWindow() uintptr {
	find := uiDLL.NewProc("FindWindowExW")
	pidOf := uiDLL.NewProc("GetWindowThreadProcessId")
	var last uintptr
	for i := 0; i < 256; i++ {
		h, _, _ := find.Call(0, last, uintptr(unsafe.Pointer(windows.StringToUTF16Ptr("SystrayClass"))), 0)
		if h == 0 || h == last {
			return 0
		}
		var pid uint32
		pidOf.Call(h, uintptr(unsafe.Pointer(&pid)))
		if pid == uint32(os.Getpid()) {
			return h
		}
		last = h
	}
	return 0
}
func showCapacityWarning(text string, level int) bool {
	if !desktop.App.Allowed(level == 3) {
		return true
	}
	type notice struct {
		Size                uint32
		Wnd                 uintptr
		ID, Flags, Callback uint32
		Icon                uintptr
		Tip                 [128]uint16
		State, Mask         uint32
		Info                [256]uint16
		Timeout             uint32
		Title               [64]uint16
		InfoFlags           uint32
		GUID                windows.GUID
		Balloon             uintptr
	}
	n := notice{Wnd: trayWindow(), ID: 100, Flags: 16, InfoFlags: 2}
	if n.Wnd == 0 {
		return false
	}
	n.Size = uint32(unsafe.Sizeof(n))
	title := "Pulse · Проверьте запас ресурсов"
	if level == 3 {
		title = "Pulse Guard · Проверьте событие"
	}
	if level == 2 {
		title = "Pulse · Критически мало ресурсов"
		n.InfoFlags = 3
	}
	copy(n.Title[:63], windows.StringToUTF16(title))
	copy(n.Info[:255], windows.StringToUTF16(text))
	result, _, _ := windows.NewLazySystemDLL("shell32.dll").NewProc("Shell_NotifyIconW").Call(1, uintptr(unsafe.Pointer(&n)))
	return result != 0
}

// A packaged parent can redirect the Run key to its private registry.
// Use the Windows registry provider for the signed-in user's actual key.
// Only this named value and the exact installed executable are in scope.
// The script is constant. The executable path is an environment value, never code.
const startupQuery = `
$ErrorActionPreference='Stop'
$reg=[wmiclass]'root\default:StdRegProv'
$hkcu=[uint32]2147483649
$key='Software\Microsoft\Windows\CurrentVersion\Run'
$name='PulseCodexMonitor'
$wanted='"'+$env:PULSE_LOGIN_EXE+'" --background'
function Read-PulseLogin {
 $items=$reg.EnumValues($hkcu,$key)
 if($items.ReturnValue -ne 0){throw 'read'}
 if($items.sNames -notcontains $name){return $false}
 $entry=$reg.GetStringValue($hkcu,$key,$name)
 if($entry.ReturnValue -ne 0 -or $entry.sValue -ne $wanted){throw 'conflict'}
 return $true
}
$active=Read-PulseLogin
if($env:PULSE_LOGIN_MODE -eq 'enable' -and !$active){
 if($reg.SetStringValue($hkcu,$key,$name,$wanted).ReturnValue -ne 0){throw 'write'}
}elseif($env:PULSE_LOGIN_MODE -eq 'disable' -and $active){
 if($reg.DeleteValue($hkcu,$key,$name).ReturnValue -ne 0){throw 'write'}
}
if(Read-PulseLogin){'ON'}else{'OFF'}
`

func startupEnabled(change *bool) (bool, error) {
	if os.Getenv("PULSE_TEST_DIR") != "" {
		if change != nil && *change {
			return false, errors.New("Автозапуск недоступен в тестовом режиме")
		}
		return false, nil
	}
	exe, e := os.Executable()
	if e != nil {
		return false, e
	}
	dir, e := windows.GetSystemDirectory()
	if e != nil {
		return false, e
	}
	mode := "query"
	if change != nil {
		if *change {
			mode = "enable"
		} else {
			mode = "disable"
		}
	}
	ctx, cancel := context.WithTimeout(context.Background(), 9*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, filepath.Join(dir, "WindowsPowerShell", "v1.0", "powershell.exe"), "-NoLogo", "-NoProfile", "-NonInteractive", "-Command", startupQuery)
	cmd.Dir = dir
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW}
	cmd.Env = append(os.Environ(), "PULSE_LOGIN_EXE="+exe, "PULSE_LOGIN_MODE="+mode)
	out, e := cmd.Output()
	v := strings.TrimSpace(string(out))
	on := v == "ON"
	if e != nil || !on && v != "OFF" || change != nil && on != *change {
		return false, errors.New("Windows не подтвердила настройку автозапуска Pulse")
	}
	return on, nil
}
func (h *healthTracker) startup() {
	h.mu.Lock()
	h.state.StartPending = true
	h.mu.Unlock()
	go func() {
		on, err := startupEnabled(nil)
		h.mu.Lock()
		defer h.mu.Unlock()
		h.state.StartPending = false
		h.state.StartOnLogin = on
		if err != nil {
			h.state.StartError = err.Error()
		}
	}()
}
func (h *healthTracker) settings(s HealthSettings, start bool) error {
	if !s.valid() {
		return errors.New("Проверьте пороги дисков и оперативной памяти")
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.state.StartPending {
		return errors.New("Windows ещё проверяет автозапуск. Повторите сохранение через несколько секунд")
	}
	old := h.state.Settings
	if err := atomicFile(h.path, s); err != nil {
		return errors.New("Не удалось сохранить настройки Pulse")
	}
	if start != h.state.StartOnLogin {
		if _, err := startupEnabled(&start); err != nil {
			if atomicFile(h.path, old) != nil {
				return errors.New("Автозапуск не изменён. Проверьте настройки после перезапуска")
			}
			return err
		}
		h.state.StartError = ""
	}
	if strings.HasPrefix(h.state.StartError, "Не удалось прочитать настройки") || strings.HasPrefix(h.state.StartError, "Не удалось сохранить видимость") {
		h.state.StartError = ""
	}
	h.state.Settings = s
	h.state.Data.Style = s.Style
	h.state.Data.Visible = s.Visible
	h.state.StartOnLogin = start
	h.automatic.Store(s.Auto)
	return nil
}
func (h *healthTracker) visible(on bool) {
	h.mu.Lock()
	defer h.mu.Unlock()
	s := h.state.Settings
	s.Visible = on
	h.state.Settings = s
	h.state.Data.Visible = on
	if atomicFile(h.path, s) != nil {
		h.state.StartError = "Не удалось сохранить видимость виджета"
	}
}
func (m *Monitor) settingsAPI(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Style                               WidgetStyle
		Visible, Alerts, Auto, StartOnLogin *bool
		RAM                                 float64
		Limits                              map[string]float64
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
	dec.DisallowUnknownFields()
	if dec.Decode(&in) != nil || dec.Decode(&struct{}{}) != io.EOF || in.Visible == nil || in.Alerts == nil || in.Auto == nil || in.StartOnLogin == nil {
		http.Error(w, "Нужны все настройки", 400)
		return
	}
	s := HealthSettings{in.Style, *in.Visible, *in.Alerts, *in.Auto, in.RAM, in.Limits}
	if err := m.health.settings(s, *in.StartOnLogin); err != nil {
		http.Error(w, err.Error(), 400)
		return
	}
	json.NewEncoder(w).Encode(m.monitoring())
}
