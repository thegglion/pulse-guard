package desktop

import (
	"golang.org/x/sys/windows/registry"
	"os"
	"path/filepath"
	"strings"
)

func loginPath() string {
	k, e := registry.OpenKey(registry.CURRENT_USER, `Software\Microsoft\Windows\CurrentVersion\Run`, registry.QUERY_VALUE)
	if e != nil {
		return ""
	}
	defer k.Close()
	v, _, _ := k.GetStringValue("PulseCodexMonitor")
	if !strings.HasPrefix(v, `"`) || !strings.HasSuffix(v, `" --background`) {
		return ""
	}
	return strings.TrimSuffix(v[1:], `" --background`)
}
func swap(t *change, next string) error {
	t.backup = filepath.Join(t.folder, "Pulse-previous.exe")
	if os.Rename(t.target, t.backup) != nil {
		return noWrite
	}
	if os.Rename(next, t.target) != nil {
		_ = os.Rename(t.backup, t.target)
		return noWrite
	}
	return nil
}
func swapBack(t *change) error {
	failed := filepath.Join(t.folder, "Pulse-failed.exe")
	if e := os.Rename(t.target, failed); e != nil {
		return e
	}
	if e := os.Rename(t.backup, t.target); e != nil {
		_ = os.Rename(failed, t.target)
		return e
	}
	return nil
}
