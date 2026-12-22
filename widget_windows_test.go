package main

import (
	"encoding/json"
	"image"
	"image/color"
	"image/png"
	"os"
	"runtime"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func TestWidgetPlacement(t *testing.T) {
	for _, test := range []struct {
		dpi         int
		bounds      uiRect
		start, want widgetPos
	}{
		{96, uiRect{0, 0, 1920, 1040}, widgetPos{2000, 1100, false}, widgetPos{1766, 916, false}},
		{144, uiRect{-1920, 0, 0, 1080}, widgetPos{-1800, 700, true}, widgetPos{-1800, 700, true}},
		{192, uiRect{-1920, -1080, 0, 0}, widgetPos{80, -2000, false}, widgetPos{-308, -1080, false}},
		{192, uiRect{50, 50, 180, 180}, widgetPos{-1800, 900, true}, widgetPos{50, 50, true}},
	} {
		if got := fitWidget(test.start, test.bounds, test.dpi); got != test.want {
			t.Fatalf("%+v => %+v", test, got)
		}
	}
	d := sampleWidget()
	d.GPUReady = false
	rows := widgetRows(d)
	if len(rows) != 5 || rows[0].percent < 65 || rows[0].percent > 66 || rows[4].ok {
		t.Fatal(rows)
	}
	d.Style = WidgetStyle{Hidden: []string{"F:"}, Order: []string{"F:", "GPU", "X:", "RAM"}, Scale: 125, Horizontal: true}
	d.GPUReady = true
	d.GPU = 38
	rows = widgetRows(d)
	if len(rows) != 4 || rows[0].label != "GPU" || rows[0].percent != 38 || rows[1].label != "RAM" {
		t.Fatal(rows)
	}
	if (WidgetStyle{Opacity: 20}).valid() || (WidgetStyle{Order: []string{"CPU", "CPU"}}).valid() {
		t.Fatal("invalid widget settings")
	}
}

// Exercise the real message loop only on request, with isolated state and
// no dashboard callback. The popup appears below other windows briefly.
func TestWidgetWindow(t *testing.T) {
	if os.Getenv("PULSE_TEST_WIDGET_WINDOW") != "1" {
		t.Skip("set PULSE_TEST_WIDGET_WINDOW=1 to test the native window")
	}
	dir := t.TempDir()
	var visible atomic.Bool
	done := make(chan struct{})
	defer func() {
		if w := currentWidget.Load(); w != nil {
			uiPost.Call(w.hwnd, 0x12, 0, 0) // WM_QUIT, delivered only to this window's thread.
		}
		select {
		case <-done:
		case <-time.After(5 * time.Second):
			t.Error("window did not exit")
		}
	}()
	go func() {
		defer close(done)
		runWidget(dir, func() WidgetData {
			data := sampleWidget()
			data.Visible = visible.Load()
			return data
		}, func() {}, func() { visible.Store(false) })
	}()
	wait := func(check func() bool) {
		t.Helper()
		deadline := time.Now().Add(6 * time.Second)
		for time.Now().Before(deadline) {
			select {
			case <-done:
				t.Fatal("message loop exited unexpectedly")
			default:
			}
			if check() {
				return
			}
			time.Sleep(20 * time.Millisecond)
		}
		t.Fatal("widget transition timed out")
	}
	wait(func() bool { return currentWidget.Load() != nil })
	h := currentWidget.Load().hwnd
	seen := func() bool { r, _, _ := uiDLL.NewProc("IsWindowVisible").Call(h); return r != 0 }
	if seen() {
		t.Fatal("hidden widget visible")
	}
	for range 2 {
		visible.Store(true)
		uiPost.Call(h, 0x113, 1, 0) // WM_TIMER
		wait(seen)
		uiPost.Call(h, pulseClose, 0, 0)
		wait(func() bool { return !seen() && !visible.Load() })
	}
}
func TestWidgetAmounts(t *testing.T) {
	for _, value := range []struct {
		free, total     uint64
		digit, capacity string
		fraction        float64
	}{
		{0, 0, "—", "", 0},
		{5, 2, "—", "", 0},
		{0, 24 << 30, "0,0 ГиБ", "24,0", 0},
		{9 << 30, 24 << 30, "9,0 ГиБ", "24,0", .375},
		{512 << 20, 2 << 30, "512 МиБ", "2,0", .25},
	} {
		digit, capacity, fraction := widgetAmount(value.free, value.total)
		if digit != value.digit || capacity != value.capacity || fraction != value.fraction {
			t.Fatalf("%q %q %v", digit, capacity, fraction)
		}
	}
}
func sampleWidget() WidgetData {
	return WidgetData{CPUReady: true, GPUReady: true, CPU: 23, GPU: 38, Visible: true, At: time.Now().Unix(), RAMFree: 5432 << 20, RAMTotal: 24 << 30, Disks: []DiskReserve{{Drive: "F:", Free: 320 << 30, Total: 931 << 30, Limit: 50}, {Drive: "Q:", Free: 134 << 30, Total: 465 << 30, Limit: 20}}, Message: "Запас в норме"}
}
func TestWidgetRendering(t *testing.T) {
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	for _, dpi := range []int{96, 120, 144, 192} {
		sample := sampleWidget()
		w := desktopWidget{dpi: dpi, data: sample}
		count := 0
		w.render(func(_ uintptr, width, height int, pixels []uint32) {
			count++
			if width != w.scale(widgetWidth) || height != w.scale(widgetHeight) || pixels[0]>>24 != 0 || pixels[(height/2)*width+width/2]>>24 != 255 {
				t.Fatal("incorrect dimensions or alpha")
			}
			hasMint, hasWhite := false, false
			for _, pixel := range pixels {
				if pixel&0xffffff == 0x75ffe1 {
					hasMint = true
				}
				if pixel&0xffffff == 0xf6f7ff {
					hasWhite = true
				}
			}
			if !hasWhite || !hasMint {
				t.Errorf("missing widget foreground at DPI %d", dpi)
			}
		})
		if count != 1 {
			t.Fatal("failed to create frame")
		}
	}
}

// Opt-in offline preview. It renders a widget from supplied metrics without
// exposing the local API, capturing the screen or displaying any windows.
func TestWidgetPreview(t *testing.T) {
	path := os.Getenv("PULSE_WIDGET_PREVIEW")
	if path == "" {
		t.Skip("set PULSE_WIDGET_PREVIEW to a new PNG path")
	}
	if !strings.HasSuffix(strings.ToLower(path), ".png") {
		t.Fatal("expected a PNG destination")
	}
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	d := sampleWidget()
	if raw := os.Getenv("PULSE_WIDGET_DATA"); raw != "" {
		d = WidgetData{}
		if err := json.Unmarshal([]byte(raw), &d); err != nil {
			t.Fatal(err)
		}
	}
	w := desktopWidget{dpi: 144, data: d}
	var img *image.RGBA
	w.render(func(_ uintptr, width, height int, pixels []uint32) {
		img = image.NewRGBA(image.Rect(0, 0, width, height))
		for i, p := range pixels {
			img.SetRGBA(i%width, i/width, color.RGBA{R: uint8(p >> 16), G: uint8(p >> 8), B: uint8(p), A: uint8(p >> 24)})
		}
	})
	if img == nil {
		t.Fatal("no widget frame")
	}
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0600)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	if err = png.Encode(f, img); err != nil {
		t.Fatal(err)
	}
}
