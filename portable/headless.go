//go:build (darwin || linux) && !cgo

package main

import "errors"

func nativePanel(url, widget string) error {
	return errors.New("Для окон Pulse пересобери с CGO_ENABLED=1. Для сервера используй --headless.")
}
