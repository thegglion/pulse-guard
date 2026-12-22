package desktop

import (
	"golang.org/x/sys/unix"
	"html"
	"os"
	"path/filepath"
	"strings"
)

func loginPath() string {
	home, e := os.UserHomeDir()
	if e != nil {
		return ""
	}
	b, _ := os.ReadFile(filepath.Join(home, "Library", "LaunchAgents", "com.github.thegglion.pulse-guard.plist"))
	_, tail, ok := strings.Cut(string(b), "<array><string>")
	if !ok {
		return ""
	}
	p, _, ok := strings.Cut(tail, "</string><string>--background</string>")
	if !ok {
		return ""
	}
	return html.UnescapeString(p)
}
func swap(t *change, next string) error {
	t.backup = next
	if unix.RenamexNp(t.target, next, unix.RENAME_SWAP) != nil {
		return noWrite
	}
	return nil
}
func swapBack(t *change) error { return unix.RenamexNp(t.target, t.backup, unix.RENAME_SWAP) }
