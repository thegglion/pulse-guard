package main

import (
	"encoding/binary"
	"fmt"
	"golang.org/x/sys/windows"
	"net/netip"
	"strconv"
	"strings"
	"time"
	"unsafe"
)

var (
	lastInput        = uiDLL.NewProc("GetLastInputInfo")
	tickNow          = windows.NewLazySystemDLL("kernel32.dll").NewProc("GetTickCount64")
	tcpTable         = windows.NewLazySystemDLL("iphlpapi.dll").NewProc("GetExtendedTcpTable")
	pdhDLL           = windows.NewLazySystemDLL("pdh.dll")
	clipboardOwner   = uiDLL.NewProc("GetClipboardOwner")
	clipboardText    = uiDLL.NewProc("IsClipboardFormatAvailable")
	windowPID        = uiDLL.NewProc("GetWindowThreadProcessId")
	foregroundWindow = uiDLL.NewProc("GetForegroundWindow")
)

func inputIdle() int64 {
	data := [2]uint32{8, 0}
	if ok, _, _ := lastInput.Call(uintptr(unsafe.Pointer(&data))); ok == 0 {
		return -1
	}
	ticks, _, _ := tickNow.Call()
	elapsed := uint32(ticks) - data[1]
	if elapsed > 0x7fffffff {
		return -1
	}
	return int64(elapsed / 1000)
}

type clipSwitch struct {
	pid, before int
	at          time.Time
	elapsed     int64
}

func ownerPID(h uintptr) int {
	var pid uint32
	if h != 0 {
		windowPID.Call(h, uintptr(unsafe.Pointer(&pid)))
	}
	return int(pid)
}
func clipRisk(old, now clipSwitch, front int) bool {
	return old.pid != 0 && now.pid != 0 && old.pid != now.pid && front == old.pid &&
		now.at.Sub(old.at) >= 0 && now.at.Sub(old.at) < 1500*time.Millisecond
}
func (d *defense) clipChanged() {
	h, _, _ := clipboardOwner.Call()
	txt, _, _ := clipboardText.Call(13) // CF_UNICODETEXT. Never open or read the clipboard.
	if txt == 0 || h == 0 {
		d.clipLast = clipSwitch{}
		return
	}
	front, _, _ := foregroundWindow.Call()
	old := d.clipLast
	c := clipSwitch{pid: ownerPID(h), at: time.Now()}
	d.clipLast = c
	if clipRisk(old, c, ownerPID(front)) {
		c.before = old.pid
		c.elapsed = c.at.Sub(old.at).Milliseconds()
		select {
		case d.clips <- c:
		default:
		}
	}
}

// MIB_TCP[6]ROW_OWNER_PID. Count established connections only, never store
// destinations or packet contents. Endpoints routed via a local proxy can
// only be attributed to the proxy process.
func countTCP(buf []byte, v6 bool, out map[int]int) bool {
	size, state, remote, pid := 24, 0, 12, 20
	if v6 {
		size, state, remote, pid = 56, 48, 24, 52
	}
	if len(buf) < 4 {
		return false
	}
	rows := int(binary.LittleEndian.Uint32(buf))
	if rows > (len(buf)-4)/size {
		return false
	}
	for i := 0; i < rows; i++ {
		row := buf[4+i*size:]
		if binary.LittleEndian.Uint32(row[state:]) != 5 {
			continue
		}
		addr := netip.AddrFrom4([4]byte(row[remote:]))
		if v6 {
			addr = netip.AddrFrom16([16]byte(row[remote:])).Unmap()
		}
		if addr.IsGlobalUnicast() && !addr.IsPrivate() {
			out[int(binary.LittleEndian.Uint32(row[pid:]))]++
		}
	}
	return true
}

func connections() (map[int]int, bool) {
	out := map[int]int{}
	ok := true
	for _, family := range []uintptr{windows.AF_INET, windows.AF_INET6} {
		length := uint32(16384)
		success := false
		for i := 0; i < 3 && length >= 4 && length <= 4<<20; i++ {
			data := make([]byte, length)
			r, _, _ := tcpTable.Call(uintptr(unsafe.Pointer(&data[0])), uintptr(unsafe.Pointer(&length)), 0, family, 5, 0)
			if r == 122 {
				continue
			}
			success = r == 0 && countTCP(data, family == windows.AF_INET6, out)
			break
		}
		ok = ok && success
	}
	return out, ok
}

// PDH returns an array of PDH_FMT_COUNTERVALUE_ITEM_W for the GPU engines.
// Use the busiest engine per PID, never sum percentages across engines.
type engineValue struct {
	Name        *uint16
	Status, Pad uint32
	Value       float64
}
type engineQuery struct{ q, c uintptr }

func (g *engineQuery) close() {
	if g.q != 0 {
		pdhDLL.NewProc("PdhCloseQuery").Call(g.q)
		g.q = 0
		g.c = 0
	}
}
func (g *engineQuery) read() (map[int]float64, bool) {
	first := g.q == 0
	if first {
		if r, _, _ := pdhDLL.NewProc("PdhOpenQueryW").Call(0, 0, uintptr(unsafe.Pointer(&g.q))); r != 0 {
			return nil, false
		}
		path := windows.StringToUTF16Ptr(`\GPU Engine(*)\Utilization Percentage`)
		if r, _, _ := pdhDLL.NewProc("PdhAddEnglishCounterW").Call(g.q, uintptr(unsafe.Pointer(path)), 0, uintptr(unsafe.Pointer(&g.c))); r != 0 {
			g.close()
			return nil, false
		}
	}
	if r, _, _ := pdhDLL.NewProc("PdhCollectQueryData").Call(g.q); r != 0 {
		g.close()
		return nil, false
	}
	if first {
		return nil, false
	}
	proc := pdhDLL.NewProc("PdhGetFormattedCounterArrayW")
	var n, count uint32
	proc.Call(g.c, 0x200, uintptr(unsafe.Pointer(&n)), uintptr(unsafe.Pointer(&count)), 0)
	if n == 0 || n > 4<<20 {
		return nil, false
	}
	buf := make([]byte, n)
	r, _, _ := proc.Call(g.c, 0x200, uintptr(unsafe.Pointer(&n)), uintptr(unsafe.Pointer(&count)), uintptr(unsafe.Pointer(&buf[0])))
	if r != 0 || int(count) > len(buf)/int(unsafe.Sizeof(engineValue{})) {
		return nil, false
	}
	out := map[int]float64{}
	byEngine := map[string]float64{}
	valid := false
	for _, item := range unsafe.Slice((*engineValue)(unsafe.Pointer(&buf[0])), count) {
		if item.Status > 1 || item.Name == nil {
			continue
		}
		valid = true
		if !(item.Value > 0 && item.Value <= 100) {
			continue
		}
		s := windows.UTF16PtrToString(item.Name)
		if !strings.HasPrefix(s, "pid_") {
			continue
		}
		pid, engine, _ := strings.Cut(s[4:], "_")
		byEngine[engine] += item.Value
		if n, err := strconv.Atoi(pid); err == nil {
			out[n] = max(out[n], item.Value)
		}
	}
	for _, v := range byEngine {
		out[-1] = max(out[-1], min(100, v))
	}
	return out, valid
}

func (d *defense) metrics() {
	var engines engineQuery
	defer engines.close()
	tick := time.NewTicker(12 * time.Second)
	defer tick.Stop()
	for {
		tcp, netOK := connections()
		gpu, gpuOK := engines.read()
		d.mu.Lock()
		d.engineTotal = gpu[-1]
		delete(gpu, -1)
		d.updateMetrics(time.Now().Unix(), tcp, netOK, gpu, gpuOK)
		d.mu.Unlock()
		<-tick.C
	}
}

func (d *defense) updateMetrics(at int64, tcp map[int]int, netOK bool, gpu map[int]float64, gpuOK bool) {
	v := &d.view
	v.Network = netOK
	v.NetAt = at
	d.net = tcp
	v.TCP = 0
	for _, n := range tcp {
		v.TCP += n
	}
	v.GPU = gpuOK
	v.GPUAt = at
	d.gpu = gpu
	v.GPUUse = 0
	for _, x := range gpu {
		v.GPUUse = max(v.GPUUse, x)
	}
	for _, b := range d.tracks {
		x := gpu[b.pid]
		if !gpuOK || v.Idle < awayAfter {
			if gpuOK && v.Idle >= 0 && v.Idle < 30 && v.AwaySince == 0 {
				b.activeGPU = .7*b.activeGPU + .3*x
			}
			b.highGPU = 0
			continue
		}
		b.peakGPU = max(b.peakGPU, x)
		if x >= max(40, b.activeGPU+25) {
			b.highGPU++
		} else {
			b.highGPU = 0
		}
		if b.highGPU >= 2 {
			b.lastHot = at
			if !b.raised {
				b.raised = true
				d.add(at, 0, "load", "Рост GPU в простое", fmt.Sprintf("Пик движка GPU %.1f%%, до простоя %.1f%%", b.peakGPU, b.activeGPU), b)
			}
			if b.highGPU == 5 {
				d.add(at, 1, "sustained", "GPU занят в простое", fmt.Sprintf("Примерно минуту, пик %.1f%%. Проверьте фоновые вычисления.", b.peakGPU), b)
			}
		}
	}
}
