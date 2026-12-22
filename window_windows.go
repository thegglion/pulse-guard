package main

import (
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync/atomic"
	"syscall"
	"unsafe"

	"github.com/wailsapp/go-webview2/pkg/combridge"
	"github.com/wailsapp/go-webview2/webviewloader"
	"golang.org/x/sys/windows"
)

// WebView2 owns an STA thread independent of the notification area thread.
// Only the published HWND can be used by another goroutine.
type pulseWindow struct {
	hwnd       atomic.Uintptr
	url        string
	controller *uiCOM
	blocked    *uiCOM
	failure    string
}

var activeWindow atomic.Pointer[pulseWindow]
var (
	uiDLL      = windows.NewLazySystemDLL("user32.dll")
	uiPost     = uiDLL.NewProc("PostMessageW")
	uiDefault  = uiDLL.NewProc("DefWindowProcW")
	uiSize     = uiDLL.NewProc("GetClientRect")
	uiCallback = windows.NewCallback(pulseWindowProc)
	uiCopy     = windows.NewLazySystemDLL("ntdll.dll").NewProc("RtlMoveMemory")
)

const (
	pulsePresent = 0x8001 // WM_APP + 1
	pulseClose   = 0x10   // WM_CLOSE
	pulseTimeout = 1
)

func showWindow(url, dir string) {
	w := &pulseWindow{url: url}
	for !activeWindow.CompareAndSwap(nil, w) {
		if old := activeWindow.Load(); old != nil {
			if h := old.hwnd.Load(); h != 0 {
				uiPost.Call(h, pulsePresent, 0, 0)
			}
			return
		}
	}
	go func() {
		runtime.LockOSThread()
		defer runtime.UnlockOSThread()
		defer activeWindow.Store(nil)
		if err := w.run(dir); err != nil {
			windows.MessageBox(0, windows.StringToUTF16Ptr("Не удалось открыть окно Pulse. "+err.Error()+"\nСбор данных в трее продолжается."), windows.StringToUTF16Ptr("Pulse"), windows.MB_OK|windows.MB_ICONERROR)
		}
	}()
}

// The absolute slots below belong to the base Win32 WebView2 interfaces,
// including IUnknown. Use the x64 ABI directly for the narrow set of methods
// required here. This avoids installing callbacks for unused SDK interfaces.
const (
	uiAddRef              = 1
	uiRelease             = 2
	environmentController = 3
	environmentResponse   = 4
	controllerVisible     = 4
	controllerBounds      = 6 // A 16-byte RECT is passed by reference on Win64.
	controllerFocus       = 12
	controllerMoved       = 23
	controllerClose       = 24
	controllerView        = 25
	viewSettings          = 3
	viewNavigate          = 5
	viewNavigation        = 7
	viewFrameNavigation   = 17
	viewPopup             = 44
	viewRequest           = 55
	viewRequestFilter     = 57
	getResourceRequest    = 3
	putResourceResponse   = 5
	getResourceContext    = 7
	resourceDocument      = 1
	settingWebMessages    = 6
	settingStatusBar      = 10
	settingDevTools       = 12
	settingContextMenus   = 14
	settingHostObjects    = 16
	navigationURI         = 3
	navigationCancel      = 8
	popupHandled          = 6
)

type uiCOM struct{ vtable *[61]uintptr }
type uiRect struct{ Left, Top, Right, Bottom int32 }

//go:uintptrescapes
func (o *uiCOM) call(slot int, args ...uintptr) int32 {
	params := [6]uintptr{uintptr(unsafe.Pointer(o))}
	copy(params[1:], args)
	hr, _, _ := syscall.SyscallN(o.vtable[slot], params[:len(args)+1]...)
	runtime.KeepAlive(o)
	return int32(hr)
}

type uiWindowClass struct {
	size, style                              uint32
	proc                                     uintptr
	classExtra, windowExtra                  int32
	instance, icon, cursor, background, menu uintptr
	name                                     *uint16
	smallIcon                                uintptr
}
type uiMessage struct {
	hwnd           uintptr
	message        uint32
	wparam, lparam uintptr
	time           uint32
	x, y           int32
	private        uint32
}

func (w *pulseWindow) run(dir string) error {
	if err := ensureWebView(); err != nil {
		return err
	}
	dpiContext := uiDLL.NewProc("SetThreadDpiAwarenessContext")
	if previous, _, _ := dpiContext.Call(^uintptr(3)); previous != 0 {
		defer dpiContext.Call(previous)
	}
	if err := windows.CoInitializeEx(0, windows.COINIT_APARTMENTTHREADED); err != nil && err != syscall.Errno(windows.S_FALSE) {
		return fmt.Errorf("Ошибка инициализации COM.")
	}
	defer windows.CoUninitialize()
	var module windows.Handle
	if err := windows.GetModuleHandleEx(2, nil, &module); err != nil {
		return err
	}
	cls := uiWindowClass{instance: uintptr(module), proc: uiCallback, name: windows.StringToUTF16Ptr("Pulse.LocalMonitor"), background: 6}
	cls.size = uint32(unsafe.Sizeof(cls))
	cls.cursor, _, _ = uiDLL.NewProc("LoadCursorW").Call(0, 32512)
	if exe, err := os.Executable(); err == nil {
		extract := windows.NewLazySystemDLL("shell32.dll").NewProc("ExtractIconExW")
		extract.Call(uintptr(unsafe.Pointer(windows.StringToUTF16Ptr(exe))), 0, uintptr(unsafe.Pointer(&cls.icon)), uintptr(unsafe.Pointer(&cls.smallIcon)), 1)
		for _, ic := range []uintptr{cls.icon, cls.smallIcon} {
			if ic != 0 {
				defer uiDLL.NewProc("DestroyIcon").Call(ic)
			}
		}
	}
	atom, _, err := uiDLL.NewProc("RegisterClassExW").Call(uintptr(unsafe.Pointer(&cls)))
	if atom == 0 {
		return err
	}
	defer uiDLL.NewProc("UnregisterClassW").Call(atom, cls.instance)
	var area uiRect
	if ok, _, _ := uiDLL.NewProc("SystemParametersInfoW").Call(48, 0, uintptr(unsafe.Pointer(&area)), 0); ok == 0 {
		area.Right, area.Bottom = 1280, 800
	}
	dpi, _, _ := uiDLL.NewProc("GetDpiForSystem").Call()
	if dpi == 0 {
		dpi = 96
	}
	width := min(1400*int32(dpi)/96, area.Right-area.Left)
	height := min(940*int32(dpi)/96, area.Bottom-area.Top)
	left, top := (area.Left+area.Right-width)/2, (area.Top+area.Bottom-height)/2
	h, _, err := uiDLL.NewProc("CreateWindowExW").Call(0x40000, atom, uintptr(unsafe.Pointer(windows.StringToUTF16Ptr("Pulse"))),
		0x02CF0000, // WS_CLIPCHILDREN | WS_OVERLAPPEDWINDOW
		uintptr(left), uintptr(top), uintptr(width), uintptr(height), 0, 0, cls.instance, 0)
	if h == 0 {
		return err
	}
	w.hwnd.Store(h)
	defer func() {
		if w.hwnd.Load() != 0 {
			uiDLL.NewProc("DestroyWindow").Call(h)
		}
	}()
	uiDLL.NewProc("SetTimer").Call(h, pulseTimeout, 30000, 0)
	err = webviewloader.CreateCoreWebView2EnvironmentWithOptions(w,
		webviewloader.WithUserDataFolder(filepath.Join(dir, "WebView2")),
		webviewloader.WithAdditionalBrowserArguments("--disable-extensions --disable-background-networking --disable-sync --no-first-run"),
	)
	if err != nil {
		return fmt.Errorf("Проверьте установку Microsoft Edge WebView2 Runtime.")
	}
	get := uiDLL.NewProc("GetMessageW")
	translate := uiDLL.NewProc("TranslateMessage")
	dispatch := uiDLL.NewProc("DispatchMessageW")
	var m uiMessage
	for {
		r, _, err := get.Call(uintptr(unsafe.Pointer(&m)), 0, 0, 0)
		if int32(r) == -1 {
			return err
		}
		if r == 0 {
			break
		}
		translate.Call(uintptr(unsafe.Pointer(&m)))
		dispatch.Call(uintptr(unsafe.Pointer(&m)))
	}
	if w.failure != "" {
		return fmt.Errorf("%s", w.failure)
	}
	return nil
}

func pulseWindowProc(h, msg, wp, lp uintptr) uintptr {
	w := activeWindow.Load()
	if w != nil && h == w.hwnd.Load() {
		switch msg {
		case pulsePresent:
			if w.controller == nil || w.failure != "" {
				return 0
			}
			uiDLL.NewProc("KillTimer").Call(h, pulseTimeout)
			if iconic, _, _ := uiDLL.NewProc("IsIconic").Call(h); iconic != 0 {
				uiDLL.NewProc("ShowWindow").Call(h, 9) // SW_RESTORE
			}
			uiDLL.NewProc("ShowWindow").Call(h, 5) // SW_SHOW
			if visible, _, _ := uiDLL.NewProc("IsWindowVisible").Call(h); visible == 0 {
				// A hidden STARTUPINFO may have overridden the first ShowWindow.
				uiDLL.NewProc("ShowWindow").Call(h, 5)
			}
			uiDLL.NewProc("SetForegroundWindow").Call(h)
			w.controller.call(controllerFocus, 0)
			return 0
		case 0x0005: // WM_SIZE
			if c := w.controller; c != nil {
				if wp == 1 {
					c.call(controllerVisible, 0)
				} else {
					w.resize()
					c.call(controllerVisible, 1)
				}
			}
			return 0
		case 0x0003: // WM_MOVE
			if w.controller != nil {
				w.controller.call(controllerMoved)
			}
		case 0x0007: // WM_SETFOCUS
			if w.controller != nil {
				w.controller.call(controllerFocus, 0)
			}
			return 0
		case 0x02e0: // WM_DPICHANGED, use the suggested monitor rectangle.
			var r uiRect
			if lp != 0 {
				uiCopy.Call(uintptr(unsafe.Pointer(&r)), lp, unsafe.Sizeof(r))
				uiDLL.NewProc("SetWindowPos").Call(h, 0, uintptr(r.Left), uintptr(r.Top), uintptr(r.Right-r.Left), uintptr(r.Bottom-r.Top), 0x14)
			}
			return 0
		case 0x113: // WM_TIMER
			if wp == pulseTimeout {
				w.fail("Превышено время запуска WebView2.")
			}
			return 0
		case pulseClose:
			uiDLL.NewProc("DestroyWindow").Call(h)
			return 0
		case 0x0002: // WM_DESTROY
			w.hwnd.Store(0)
			if c := w.controller; c != nil {
				w.controller = nil
				c.call(controllerClose)
				c.call(uiRelease)
			}
			if w.blocked != nil {
				w.blocked.call(uiRelease)
				w.blocked = nil
			}
			uiDLL.NewProc("PostQuitMessage").Call(0)
			return 0
		}
	}
	ret, _, _ := uiDefault.Call(h, msg, wp, lp)
	return ret
}
func (w *pulseWindow) resize() {
	var r uiRect
	if ok, _, _ := uiSize.Call(w.hwnd.Load(), uintptr(unsafe.Pointer(&r))); ok != 0 && r.Right > 0 && r.Bottom > 0 {
		w.controller.call(controllerBounds, uintptr(unsafe.Pointer(&r)))
	}
}
func (w *pulseWindow) fail(reason string) {
	if h := w.hwnd.Load(); h != 0 && w.failure == "" {
		w.failure = reason
		uiPost.Call(h, pulseClose, 0, 0)
	}
}

// These are the WebView2 SDK callback IIDs. combridge owns their IUnknown
// lifetimes, including callbacks arriving after the native window is closed.
type controllerReady interface{ ready(int32, *uiCOM) }
type pageNavigation interface{ navigation(*uiCOM) }
type popupRequest interface{ popup(*uiCOM) }
type resourceRequest interface{ resource(*uiCOM) }

func init() {
	combridge.RegisterVTable[combridge.IUnknown, controllerReady]("{6C4819F3-C9B7-4260-8127-C9F5BDE7F68C}",
		func(this uintptr, code int32, controller *uiCOM) uintptr {
			combridge.Resolve[controllerReady](this).ready(code, controller)
			return 0
		})
	combridge.RegisterVTable[combridge.IUnknown, pageNavigation]("{9ADBE429-F36D-432B-9DDC-F8881FBD76E3}",
		func(this, _ uintptr, args *uiCOM) uintptr {
			combridge.Resolve[pageNavigation](this).navigation(args)
			return 0
		})
	combridge.RegisterVTable[combridge.IUnknown, popupRequest]("{D4C185FE-C81C-4989-97AF-2D3FA7AB5651}",
		func(this, _ uintptr, args *uiCOM) uintptr {
			combridge.Resolve[popupRequest](this).popup(args)
			return 0
		})
	combridge.RegisterVTable[combridge.IUnknown, resourceRequest]("{AB00B74C-15F1-4646-80E8-E76341D25D71}",
		func(this, _ uintptr, args *uiCOM) uintptr {
			combridge.Resolve[resourceRequest](this).resource(args)
			return 0
		})
}
func (w *pulseWindow) EnvironmentCompleted(code webviewloader.HRESULT, env *webviewloader.ICoreWebView2Environment) webviewloader.HRESULT {
	if w.hwnd.Load() == 0 {
		return 0
	}
	if code < 0 || env == nil {
		w.fail("Не удалось создать среду WebView2.")
		return 0
	}
	handler := combridge.New[controllerReady](w)
	defer handler.Close()
	native := (*uiCOM)(unsafe.Pointer(env))
	var blocked *uiCOM
	if native.call(environmentResponse, 0, 403, uintptr(unsafe.Pointer(windows.StringToUTF16Ptr("Forbidden"))), 0, uintptr(unsafe.Pointer(&blocked))) < 0 || blocked == nil {
		w.fail("Не удалось ограничить сетевые запросы.")
		return 0
	}
	w.blocked = blocked
	hr := native.call(environmentController, w.hwnd.Load(), handler.Ref())
	if hr < 0 {
		w.fail("Не удалось создать контроллер WebView2.")
	}
	return 0
}
func (w *pulseWindow) ready(code int32, c *uiCOM) {
	if w.hwnd.Load() == 0 {
		return
	}
	if code < 0 || c == nil {
		w.fail("Не удалось создать контроллер WebView2.")
		return
	}
	c.call(uiAddRef)
	w.controller = c
	var view, settings *uiCOM
	if c.call(controllerView, uintptr(unsafe.Pointer(&view))) < 0 || view == nil {
		w.fail("Ошибка при создании панели.")
		return
	}
	defer view.call(uiRelease)
	if view.call(viewSettings, uintptr(unsafe.Pointer(&settings))) < 0 || settings == nil {
		w.fail("Настройки WebView2 недоступны.")
		return
	}
	defer settings.call(uiRelease)
	for _, disable := range []int{settingDevTools, settingContextMenus, settingStatusBar, settingWebMessages, settingHostObjects} {
		if settings.call(disable, 0) < 0 {
			w.fail("Не удалось настроить WebView2.")
			return
		}
	}
	nav := combridge.New[pageNavigation](w)
	defer nav.Close()
	popup := combridge.New[popupRequest](w)
	defer popup.Close()
	requests := combridge.New[resourceRequest](w)
	defer requests.Close()
	if view.call(viewRequestFilter, uintptr(unsafe.Pointer(windows.StringToUTF16Ptr("*"))), 0) < 0 {
		w.fail("Не удалось ограничить сетевые запросы.")
		return
	}
	var token int64
	for _, item := range []struct {
		fn  int
		ref uintptr
	}{
		{viewNavigation, nav.Ref()},
		{viewFrameNavigation, nav.Ref()},
		{viewPopup, popup.Ref()},
		{viewRequest, requests.Ref()},
	} {
		hr := view.call(item.fn, item.ref, uintptr(unsafe.Pointer(&token)))
		if hr < 0 {
			w.fail("Не удалось ограничить переходы WebView2.")
			return
		}
	}
	w.resize()
	if view.call(viewNavigate, uintptr(unsafe.Pointer(windows.StringToUTF16Ptr(w.url)))) < 0 {
		w.fail("Не удалось загрузить локальную панель.")
		return
	}
	uiPost.Call(w.hwnd.Load(), pulsePresent, 0, 0)
}

// Both ICoreWebView2NavigationStartingEventArgs and ICoreWebView2WebResourceRequest
// have get_Uri as their first operation after IUnknown.
func (args *uiCOM) uri() string {
	var ptr *uint16
	hr := args.call(navigationURI, uintptr(unsafe.Pointer(&ptr)))
	if ptr != nil {
		defer windows.CoTaskMemFree(unsafe.Pointer(ptr))
	}
	if hr >= 0 && ptr != nil {
		return windows.UTF16PtrToString(ptr)
	}
	return ""
}
func (w *pulseWindow) navigation(args *uiCOM) {
	requested := args.uri()
	local, _, _ := strings.Cut(w.url, "#")
	if requested != w.url && requested != local {
		args.call(navigationCancel, 1)
	}
}

// Check every resource before WebView2 starts a speculative network request.
func (w *pulseWindow) resource(args *uiCOM) {
	var request *uiCOM
	var context int32
	if args.call(getResourceRequest, uintptr(unsafe.Pointer(&request))) >= 0 && request != nil {
		defer request.call(uiRelease)
		local, _, _ := strings.Cut(w.url, "#")
		uri := request.uri()
		if args.call(getResourceContext, uintptr(unsafe.Pointer(&context))) >= 0 {
			if uri == w.url || uri == local || (context != resourceDocument && strings.HasPrefix(uri, local)) {
				return
			}
		}
	}
	if w.blocked != nil {
		args.call(putResourceResponse, uintptr(unsafe.Pointer(w.blocked)))
	}
}
func (w *pulseWindow) popup(args *uiCOM) {
	args.call(popupHandled, 1)
}
