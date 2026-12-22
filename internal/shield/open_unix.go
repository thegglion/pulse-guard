//go:build darwin || linux

package shield

import (
	"os"
	"os/exec"
	"runtime"
)

func openFolder(path string) error {
	opener := "/usr/bin/xdg-open"
	if runtime.GOOS == "darwin" {
		opener = "/usr/bin/open"
	}
	cmd := exec.Command(opener, path)
	if err := cmd.Start(); err != nil {
		return err
	}
	go cmd.Wait()
	return nil
}

func openManager(path, manager string) bool {
	if os.Geteuid() == 0 {
		return false
	}
	cmd := exec.Command(path, manager)
	if err := cmd.Start(); err != nil {
		return false
	}
	go cmd.Wait()
	return true
}
