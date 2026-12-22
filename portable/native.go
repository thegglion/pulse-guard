//go:build (darwin || linux) && cgo

package main

/*
#cgo darwin LDFLAGS: -framework Cocoa -framework WebKit
#cgo linux pkg-config: gtk+-3.0
#cgo linux LDFLAGS: -ldl
#include <stdlib.h>
int pulseRun(const char *url, const char *widget);
*/
import "C"
import (
	"errors"
	"unsafe"
)

//export pulseCommand
func pulseCommand() C.int {
	if panelClosed.Load() {
		return -1
	}
	select {
	case n := <-panelEvents:
		return C.int(n)
	default:
		return 0
	}
}
func nativePanel(url, widget string) error {
	u, w := C.CString(url), C.CString(widget)
	defer C.free(unsafe.Pointer(u))
	defer C.free(unsafe.Pointer(w))
	if C.pulseRun(u, w) != 0 {
		return errors.New("Не удалось открыть окно Pulse. Проверь графическую сессию и наличие WebKitGTK 4.1 в Linux.")
	}
	return nil
}
