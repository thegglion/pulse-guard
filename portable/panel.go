//go:build darwin || linux

package main

import (
	"fmt"
	"net"
	"net/http"
	"os"
	"pulse/internal/desktop"
	"sync"
	"sync/atomic"
)

// Only authenticated, fixed commands can reach the UI thread. The window URLs
// are derived from the current instance, never from a browser request.
var panelEvents = make(chan int, 8)
var panelClosed atomic.Bool
var panelLoaded = make(chan struct{})
var panelOnce sync.Once

func nativeCommand(w http.ResponseWriter, path string) bool {
	var n int
	switch path {
	case "/show":
		n = 1
	case "/widget":
		n = 2
	case "/panel-ready":
		panelOnce.Do(func() { close(panelLoaded) })
	case "/widget-ready":
		if os.Getenv("PULSE_TEST_DIR") != "" {
			fmt.Fprintln(os.Stderr, "pulse-widget-ready")
		}
	default:
		return false
	}
	if n != 0 {
		select {
		case panelEvents <- n:
		default:
			http.Error(w, "busy", 429)
			return true
		}
	}
	w.Header().Set("Content-Type", "application/json")
	fmt.Fprint(w, "{}")
	return true
}
func servePanel(srv *http.Server, ln net.Listener, ep endpoint, flag string, quit func()) error {
	done := make(chan error, 1)
	go func() {
		err := srv.Serve(ln)
		if err == http.ErrServerClosed {
			err = nil
		}
		panelClosed.Store(true)
		done <- err
	}()
	url := ep.url() + "/#" + ep.Key
	if desktop.IsHeadless(flag) {
		if flag == "--updated-headless" {
			if _, ok := existing(); ok {
				desktop.Ready(flag)
			}
		} else {
			fmt.Println(url)
		}
		return <-done
	}
	if flag == "--background" {
		select {
		case <-panelEvents:
		case err := <-done:
			return err
		}
	}
	go func() {
		<-panelLoaded
		if os.Getenv("PULSE_TEST_DIR") != "" {
			fmt.Fprintln(os.Stderr, "pulse-window-ready")
		}
		desktop.Ready(flag)
	}()
	err := nativePanel(url, ep.url()+"/?mini=1#"+ep.Key)
	quit()
	if serverErr := <-done; serverErr != nil {
		return serverErr
	}
	return err
}
