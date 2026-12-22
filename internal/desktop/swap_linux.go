package desktop

import (
	"golang.org/x/sys/unix"
	"os"
	"path/filepath"
	"strings"
)

func loginPath() string {
	base, e := os.UserConfigDir()
	if e != nil {
		return ""
	}
	b, _ := os.ReadFile(filepath.Join(base, "autostart", "pulse-guard.desktop"))
	for _, line := range strings.Split(string(b), "\n") {
		if strings.HasPrefix(line, `Exec="`) && strings.HasSuffix(line, `" --background`) {
			return strings.TrimSuffix(line[6:], `" --background`)
		}
	}
	return ""
}
func swap(t *change, next string) error {
	t.backup = next
	if unix.Renameat2(unix.AT_FDCWD, next, unix.AT_FDCWD, t.target, unix.RENAME_EXCHANGE) == nil {
		return nil
	}
	if os.Link(t.target, next+".old") != nil {
		return noWrite
	}
	t.backup = next + ".old"
	if os.Rename(next, t.target) != nil {
		return noWrite
	}
	return nil
}
func swapBack(t *change) error { return os.Rename(t.backup, t.target) }
