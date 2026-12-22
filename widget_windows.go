package main

import (
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"sync/atomic"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	widgetWidth  = 154
	widgetHeight = 124
	widgetClass  = "Pulse.DesktopWidget"
	widgetTitle  = "Pulse · Виджет"
	widgetPoll   = 2200
)

var (
	widgetGDI      = windows.NewLazySystemDLL("gdi32.dll")
	widgetCallback = windows.NewCallback(widgetProc)
	currentWidget  atomic.Pointer[desktopWidget]
)

type widgetPos struct {
	X, Y   int32
	Pinned bool
}
type widgetPoint struct{ X, Y int32 }
type desktopWidget struct {
	defense                  *defense
	hwnd                     uintptr
	pos                      widgetPos
	dir                      string
	read                     func() WidgetData
	open, hide               func()
	data                     WidgetData
	dpi                      int
	visible, dragging, stale bool
	moved                    bool

	grab widgetPoint
}

// The window is owned by a dedicated message loop. It has no WebView,
// shell injection or global input hook, and never activates on refresh.
func runWidget(dir string, snapshot func() WidgetData, open, hide func(), guards ...*defense) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	dpiContext := uiDLL.NewProc("SetThreadDpiAwarenessContext")
	if previous, _, _ := dpiContext.Call(^uintptr(3)); previous != 0 {
		defer dpiContext.Call(previous)
	}
	var module windows.Handle
	if windows.GetModuleHandleEx(2, nil, &module) != nil {
		return
	}
	cls := uiWindowClass{instance: uintptr(module), proc: widgetCallback, name: windows.StringToUTF16Ptr(widgetClass)}
	cls.size = uint32(unsafe.Sizeof(cls))
	cls.cursor, _, _ = uiDLL.NewProc("LoadCursorW").Call(0, 32512)
	atom, _, _ := uiDLL.NewProc("RegisterClassExW").Call(uintptr(unsafe.Pointer(&cls)))
	if atom == 0 {
		return
	}
	defer uiDLL.NewProc("UnregisterClassW").Call(atom, cls.instance)
	w := &desktopWidget{dir: dir, read: snapshot, open: open, hide: hide, dpi: 96}
	var saved widgetPos
	raw, err := os.ReadFile(w.positionFile())
	hasPos := err == nil && json.Unmarshal(raw, &saved) == nil
	if hasPos {
		w.pos = saved
	}
	// Pick a real work area before creating the first window (a previously
	// connected monitor may not be present anymore).
	area := widgetWorkArea(w.pos)
	w.pos = fitWidget(w.pos, area, 96)
	h, _, _ := uiDLL.NewProc("CreateWindowExW").Call(
		0x08080080, atom, uintptr(unsafe.Pointer(windows.StringToUTF16Ptr(widgetTitle))), // NOACTIVATE | LAYERED | TOOLWINDOW
		0x80000000, uintptr(w.pos.X), uintptr(w.pos.Y), widgetWidth, widgetHeight, 0, 0, cls.instance, 0)
	if h == 0 {
		return
	}
	defer uiDLL.NewProc("DestroyWindow").Call(h)
	w.hwnd = h
	dpi, _, _ := uiDLL.NewProc("GetDpiForWindow").Call(h)
	w.dpi = widgetDPI(int(dpi))
	if !hasPos {
		w.pos = widgetPos{X: area.Right - int32(w.scale(widgetWidth+20)), Y: area.Top + int32(w.scale(24))}
	}
	w.pos = fitWidget(w.pos, area, w.dpi)
	if !currentWidget.CompareAndSwap(nil, w) {
		return
	}
	defer currentWidget.Store(nil)
	if len(guards) > 0 {
		if ok, _, _ := uiDLL.NewProc("AddClipboardFormatListener").Call(h); ok != 0 {
			w.defense = guards[0]
			w.defense.clipReady.Store(true)
			defer w.defense.clipReady.Store(false)
			defer uiDLL.NewProc("RemoveClipboardFormatListener").Call(h)
		}
	}
	if timer, _, _ := uiDLL.NewProc("SetTimer").Call(h, 1, widgetPoll, 0); timer == 0 {
		return
	}
	defer uiDLL.NewProc("KillTimer").Call(h, 1)
	w.refresh()
	var m uiMessage
	get := uiDLL.NewProc("GetMessageW")
	dispatch := uiDLL.NewProc("DispatchMessageW")
	for {
		r, _, _ := get.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(r) <= 0 {
			return
		}
		dispatch.Call(uintptr(unsafe.Pointer(&m)))
	}
}

func widgetDPI(dpi int) int {
	if dpi < 72 || dpi > 480 {
		return 96
	}
	return dpi
}
func (w *desktopWidget) scale(n int) int { return (n*w.dpi + 48) / 96 }

func widgetWorkArea(p widgetPos) uiRect {
	r := uiRect{Left: p.X, Top: p.Y, Right: p.X + 1, Bottom: p.Y + 1}
	m, _, _ := uiDLL.NewProc("MonitorFromRect").Call(uintptr(unsafe.Pointer(&r)), 2) // MONITOR_DEFAULTTONEAREST
	var info struct {
		Size          uint32
		Monitor, Work uiRect
		Flags         uint32
	}
	info.Size = uint32(unsafe.Sizeof(info))
	if ok, _, _ := uiDLL.NewProc("GetMonitorInfoW").Call(m, uintptr(unsafe.Pointer(&info))); ok != 0 {
		return info.Work
	}
	return uiRect{Right: 1280, Bottom: 800}
}
func fitWidget(p widgetPos, area uiRect, dpi int) widgetPos {
	return fitSize(p, area, int32((widgetWidth*dpi+48)/96), int32((widgetHeight*dpi+48)/96))
}
func (w *desktopWidget) fit() {
	width, height, dpi := w.geometry()
	w.pos = fitSize(w.pos, widgetWorkArea(w.pos), int32((width*dpi+48)/96), int32((height*dpi+48)/96))
}
func fitSize(p widgetPos, area uiRect, width, height int32) widgetPos {
	p.X = max(area.Left, min(p.X, area.Right-width))
	p.Y = max(area.Top, min(p.Y, area.Bottom-height))
	return p
}
func (w *desktopWidget) positionFile() string { return filepath.Join(w.dir, "widget-position.json") }
func (w *desktopWidget) persist()             { _ = atomicFile(w.positionFile(), w.pos) }
func (w *desktopWidget) order() {
	z := uintptr(1) // HWND_BOTTOM
	if w.pos.Pinned {
		z = ^uintptr(0) // HWND_TOPMOST
	}
	uiDLL.NewProc("SetWindowPos").Call(w.hwnd, z, 0, 0, 0, 0, 0x53) // SHOWWINDOW | NOACTIVATE | NOMOVE | NOSIZE
}
func (w *desktopWidget) refresh() {
	d := w.read()
	if !d.Visible {
		if w.visible {
			uiDLL.NewProc("ShowWindow").Call(w.hwnd, 0)
			w.visible = false
		}
		return
	}
	stale := widgetStale(d)
	if w.visible && reflect.DeepEqual(w.data, d) && w.stale == stale {
		return
	}
	w.data = d
	w.fit()
	w.stale = stale
	if !w.draw() {
		w.data = WidgetData{}
	} else if !w.visible {
		w.visible = true
		w.order()
	}
}

func widgetStale(data WidgetData) bool {
	return data.At == 0 || time.Now().Unix()-data.At > 15
}

func widgetProc(h, msg, wp, lp uintptr) uintptr {
	w := currentWidget.Load()
	if w != nil && w.hwnd == h {
		switch msg {
		case 0x031D: // WM_CLIPBOARDUPDATE, owner metadata only
			if w.defense != nil {
				w.defense.clipChanged()
			}
			return 0
		case 0x0021:
			return 3 // WM_MOUSEACTIVATE / MA_NOACTIVATE
		case 0x0113: // WM_TIMER
			if !w.dragging {
				w.refresh()
			}
			return 0
		case 0x204: // right click pins or unpins
			w.pos.Pinned = !w.pos.Pinned
			w.order()
			w.draw()
			w.persist()
			return 0
		case 0x207:
			uiPost.Call(h, pulseClose, 0, 0)
			return 0
		case 0x201:
			var cur widgetPoint
			if ok, _, _ := uiDLL.NewProc("GetCursorPos").Call(uintptr(unsafe.Pointer(&cur))); ok != 0 {
				w.grab = widgetPoint{cur.X - w.pos.X, cur.Y - w.pos.Y}
				w.dragging = true
				w.moved = false
				uiDLL.NewProc("SetCapture").Call(h)
			}
			return 0
		case 0x200:
			if w.dragging && !w.data.Style.Locked {
				var cur widgetPoint
				if ok, _, _ := uiDLL.NewProc("GetCursorPos").Call(uintptr(unsafe.Pointer(&cur))); ok != 0 {
					x, y := cur.X-w.grab.X, cur.Y-w.grab.Y
					if w.moved || math.Abs(float64(x-w.pos.X))+math.Abs(float64(y-w.pos.Y)) >= 4 {
						w.moved = true
						w.pos.X, w.pos.Y = x, y
						uiDLL.NewProc("SetWindowPos").Call(h, 0, uintptr(x), uintptr(y), 0, 0, 0x15)
					}
				}
			}
			return 0
		case 0x202:
			if !w.dragging {
				return 0
			}
			w.dragging = false
			uiDLL.NewProc("ReleaseCapture").Call()
			if w.moved {
				w.fit()
				w.draw()
				w.persist()
			} else {
				go w.open()
			}
			return 0
		case 0x0215: // WM_CAPTURECHANGED
			w.dragging = false
			return 0
		case 0x2e0: // WM_DPICHANGED
			w.dpi = widgetDPI(int(wp & 0xffff))
			if lp != 0 {
				var r uiRect
				uiCopy.Call(uintptr(unsafe.Pointer(&r)), lp, unsafe.Sizeof(r))
				w.pos.X, w.pos.Y = r.Left, r.Top
			}
			w.fit()
			if w.visible {
				w.draw()
			}
			return 0
		case 0x007e, 0x001a: // WM_DISPLAYCHANGE / WM_SETTINGCHANGE
			w.fit()
			if w.visible {
				w.draw()
			}
			return 0
		case pulseClose:
			uiDLL.NewProc("ShowWindow").Call(h, 0)
			w.visible = false
			w.hide()
			return 0
		case 0x0002:
			uiDLL.NewProc("PostQuitMessage").Call(0)
			return 0
		}
	}
	r, _, _ := uiDefault.Call(h, msg, wp, lp)
	return r
}

func (w *desktopWidget) draw() bool {
	ok := false
	w.render(func(dc uintptr, width, height int, pixels []uint32) {
		at := widgetPoint{w.pos.X, w.pos.Y}
		size := widgetPoint{int32(width), int32(height)}
		var origin widgetPoint
		opacity := w.data.Style.Opacity
		if opacity == 0 {
			opacity = 100
		}
		blend := [4]byte{0, 0, byte(opacity * 255 / 100), 1}
		result, _, _ := uiDLL.NewProc("UpdateLayeredWindow").Call(
			w.hwnd, 0, uintptr(unsafe.Pointer(&at)), uintptr(unsafe.Pointer(&size)), dc, uintptr(unsafe.Pointer(&origin)), 0,
			uintptr(unsafe.Pointer(&blend)), 2)
		ok = result != 0
	})
	return ok
}

// Render a premultiplied BGRA frame into a 32-bit top-down DIB. All GDI
// handles are local to this frame, including the temporary font selections.
type widgetCanvas struct {
	dc            uintptr
	width, height int
	dpi           int
	pixels        []uint32
}

func (w *desktopWidget) render(show func(uintptr, int, int, []uint32)) {
	x, y, dpi := w.geometry()
	width, height := (x*dpi+48)/96, (y*dpi+48)/96
	dc, _, _ := widgetGDI.NewProc("CreateCompatibleDC").Call(0)
	if dc == 0 {
		return
	}
	defer widgetGDI.NewProc("DeleteDC").Call(dc)
	// BITMAPINFOHEADER, biPlanes=1 and biBitCount=32.
	header := [11]uint32{40, uint32(width), uint32(-height), 32<<16 | 1}
	var ptr unsafe.Pointer
	bmp, _, _ := widgetGDI.NewProc("CreateDIBSection").Call(dc, uintptr(unsafe.Pointer(&header)), 0, uintptr(unsafe.Pointer(&ptr)), 0, 0)
	if bmp == 0 {
		return
	}
	defer widgetGDI.NewProc("DeleteObject").Call(bmp)
	selectObj := widgetGDI.NewProc("SelectObject")
	old, _, _ := selectObj.Call(dc, bmp)
	if ptr == nil || old == 0 || old == ^uintptr(0) {
		return
	}
	defer selectObj.Call(dc, old)
	widgetGDI.NewProc("SetBkMode").Call(dc, 1)
	c := widgetCanvas{dc, width, height, dpi, unsafe.Slice((*uint32)(ptr), width*height)}
	c.panel(w.data, w.pos.Pinned)
	widgetGDI.NewProc("GdiFlush").Call()
	// GDI DrawTextW clears alpha. Text is entirely inside the opaque interior.
	for y := c.px(5); y < height-c.px(5); y++ {
		row := c.pixels[y*width : (y+1)*width]
		for x := c.px(7); x < width-c.px(7); x++ {
			row[x] |= 0xff000000
		}
	}
	show(dc, width, height, c.pixels)
}
func (c widgetCanvas) px(n int) int { return (n*c.dpi + 48) / 96 }
func widgetMix(a, b uint32, f float64) uint32 {
	k := uint32(min(1., max(0., f)) * 256)
	r := ((a>>16&255)*(256-k) + (b>>16&255)*k) >> 8
	g := ((a>>8&255)*(256-k) + (b>>8&255)*k) >> 8
	blue := ((a&255)*(256-k) + (b&255)*k) >> 8
	return 0xff000000 | r<<16 | g<<8 | blue
}
func (c widgetCanvas) background() {
	scale := float64(c.dpi) / 96
	halfX, halfY := float64(c.width)/2, float64(c.height)/2
	radius := 13 * scale
	for y := 0; y < c.height; y++ {
		fy := float64(y) / float64(c.height)
		row := c.pixels[y*c.width : (y+1)*c.width]
		dy := math.Max(0, math.Abs(float64(y)+0.5-halfY)-halfY+radius)
		for x := range row {
			fx := float64(x) / float64(c.width)
			dx := math.Max(0, math.Abs(float64(x)+0.5-halfX)-halfX+radius)
			edge := math.Min(math.Min(halfX-math.Abs(float64(x)+.5-halfX), halfY-math.Abs(float64(y)+.5-halfY)), radius-math.Sqrt(dx*dx+dy*dy))
			if edge <= -.5 {
				row[x] = 0
				continue
			}
			// Radial light pools over a navy background.
			p := widgetMix(0x171a35, 0x101329, fy)
			p = widgetMix(p, 0x235267, math.Max(0, 1.0-fx*fx*4-fy*fy*5)*.42)
			p = widgetMix(p, 0x4f3788, math.Max(0, 1.0-(fx-1)*(fx-1)*2-(fy-.15)*(fy-.15)*3)*.40)
			p = widgetMix(p, 0x334991, math.Max(0, 1.0-(fx-.05)*(fx-.05)*2-(fy-1.25)*(fy-1.25)*4)*.36)
			if edge < scale+0.5 {
				p = widgetMix(p, 0xe3edff, (scale+.5-edge)*.28)
			}
			if edge < .5 {
				coverage := edge + .5
				p = widgetMix(0, p, coverage)&0x00ffffff | uint32(coverage*255)<<24
			}
			row[x] = p
		}
	}
}

// A segment with rounded ends. Used for the bars, icons and status dot.
func (c widgetCanvas) stroke(x0, y0, x1, y1, d float64, a, b uint32) {
	scale := float64(c.dpi) / 96
	x0, y0, x1, y1 = x0*scale, y0*scale, x1*scale, y1*scale
	r := d*scale/2 + .5
	vx, vy := x1-x0, y1-y0
	length2 := max(.0001, vx*vx+vy*vy)
	for y := max(0, int(min(y0, y1)-r)); y < min(c.height, int(max(y0, y1)+r+1)); y++ {
		for x := max(0, int(min(x0, x1)-r)); x < min(c.width, int(max(x0, x1)+r+1)); x++ {
			dx, dy := float64(x)+.5-x0, float64(y)+.5-y0
			t := min(1., max(0., (vx*dx+vy*dy)/length2))
			dx, dy = dx-vx*t, dy-vy*t
			alpha := r - math.Sqrt(dx*dx+dy*dy)
			if alpha > 0 {
				i := y*c.width + x
				c.pixels[i] = widgetMix(c.pixels[i], widgetMix(a, b, t), alpha)
			}
		}
	}
}
func (c widgetCanvas) text(x, y, right, bottom, height, weight int, color uint32, alignRight bool, value string) {
	// DT_NOPREFIX | DT_SINGLELINE | DT_VCENTER | DT_END_ELLIPSIS.
	flags := uintptr(0x8824)
	if alignRight {
		flags |= 2
	}
	face := windows.StringToUTF16Ptr("Segoe UI")
	font, _, _ := widgetGDI.NewProc("CreateFontW").Call(uintptr(-c.px(height)), 0, 0, 0, uintptr(weight), 0, 0, 0, 1, 0, 0, 4, 0, uintptr(unsafe.Pointer(face)))
	if font == 0 {
		return
	}
	defer widgetGDI.NewProc("DeleteObject").Call(font)
	selectObj := widgetGDI.NewProc("SelectObject")
	old, _, _ := selectObj.Call(c.dc, font)
	if old == 0 || old == ^uintptr(0) {
		return
	}
	defer selectObj.Call(c.dc, old)
	bgr := (color&255)<<16 | (color & 0xff00) | color>>16&255
	widgetGDI.NewProc("SetTextColor").Call(c.dc, uintptr(bgr))
	rect := uiRect{int32(c.px(x)), int32(c.px(y)), int32(c.px(right)), int32(c.px(bottom))}
	s, err := windows.UTF16PtrFromString(value)
	if err == nil {
		uiDLL.NewProc("DrawTextW").Call(c.dc, uintptr(unsafe.Pointer(s)), ^uintptr(0), uintptr(unsafe.Pointer(&rect)), flags)
	}
}
func widgetNumber(n uint64) string {
	return strings.Replace(fmt.Sprintf("%.1f", float64(n)/(1<<30)), ".", ",", 1)
}
func widgetAmount(free, total uint64) (string, string, float64) {
	if total == 0 || free > total {
		return "—", "", 0
	}
	ratio := float64(free) / float64(total)
	if free > 0 && free < 1<<30 {
		return fmt.Sprintf("%d МиБ", free>>20), widgetNumber(total), ratio
	}
	return widgetNumber(free) + " ГиБ", widgetNumber(total), ratio
}

type meterRow struct {
	label   string
	percent float64
	ok      bool
	accent  uint32
}

func widgetRows(d WidgetData) []meterRow {
	rows := []meterRow{}
	hidden := map[string]bool{}
	for _, k := range d.Style.Hidden {
		hidden[k] = true
	}
	add := func(key string, value float64, ready bool, col uint32) {
		if hidden[key] {
			return
		}
		if d.Style.Theme == "mint" {
			col = 0x75ffe1
		} else if d.Style.Theme == "mono" {
			col = 0xd4ddf7
		}
		rows = append(rows, meterRow{key, min(100, max(0, value)), ready && !widgetStale(d), col})
	}
	used := func(name string, free, total uint64, col uint32) {
		if total == 0 || free > total {
			add(name, 0, false, col)
			return
		}
		add(name, 100*(1-float64(free)/float64(total)), true, col)
	}
	for i, v := range d.Disks {
		used(v.Drive, v.Free, v.Total, []uint32{0x75ffe1, 0x79cfff, 0xbdaaff}[i%3])
	}
	used("RAM", d.RAMFree, d.RAMTotal, 0xc0adff)
	add("CPU", d.CPU, d.CPUReady, 0xffcb82)
	add("GPU", d.GPU, d.GPUReady, 0xff92bd)
	if len(rows) == 0 {
		return []meterRow{{"Pulse", 0, false, 0x75ffe1}}
	}
	n := 0
	for _, k := range d.Style.Order {
		if n >= len(rows) {
			break
		}
		for i := n; i < len(rows); i++ {
			if rows[i].label == k {
				r := rows[i]
				copy(rows[n+1:i+1], rows[n:i])
				rows[n] = r
				n++
				break
			}
		}
	}
	return rows
}
func shape(style WidgetStyle, n int) (int, int, int) {
	cell := widgetWidth
	if style.NoBars {
		cell = 100
	}
	cols := (n + 9) / 10
	if style.Horizontal {
		cols = min(5, n)
	}
	return cell * cols, 14 + 22*((n+cols-1)/cols), cols
}
func (w *desktopWidget) geometry() (int, int, int) {
	x, y, _ := shape(w.data.Style, len(widgetRows(w.data)))
	zoom := w.data.Style.Scale
	if zoom == 0 {
		zoom = 100
	}
	return x, y, max(1, (w.dpi*zoom+50)/100)
}
func (c widgetCanvas) panel(d WidgetData, pinned bool) {
	c.background()
	rows := widgetRows(d)
	width, height, cols := shape(d.Style, len(rows))
	cell := width / cols
	if pinned {
		c.stroke(float64(width/2-5), 3, float64(width/2+5), 3, 2, 0x75ffe1, 0x75ffe1)
	}
	for i, r := range rows {
		col, row := i/((height-14)/22), i%((height-14)/22)
		if d.Style.Horizontal {
			col, row = i%cols, i/cols
		}
		x, y := col*cell, 7+row*22
		c.text(x+11, y, x+52, y+22, 12, 650, r.accent, false, r.label)
		v := "—"
		if r.ok {
			v = fmt.Sprintf("%.0f%%", r.percent)
		}
		c.text(x+cell-54, y, x+cell-10, y+22, 13, 650, 0xf6f7ff, true, v)
		if d.Style.NoBars {
			continue
		}
		left, right, mid := float64(x+51), float64(x+cell-57), float64(y+11)
		c.stroke(left, mid, right, mid, 4, 0x3c4260, 0x3c4260)
		if r.ok && r.percent > 0 {
			c.stroke(left, mid, left+(right-left)*r.percent/100, mid, 4, r.accent, r.accent)
		}
	}
}

func widgetDisks(disks []DiskReserve) (all, low DiskReserve) {
	for _, d := range disks {
		if d.Total == 0 {
			continue
		}
		all.Total += d.Total
		all.Free += d.Free
		if low.Total == 0 || float64(d.Free)*low.Limit < float64(low.Free)*d.Limit {
			low = d
		}
	}
	return
}
