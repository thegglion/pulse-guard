//go:build darwin || linux

package desktop

import "os/exec"

func hide(c *exec.Cmd) {}
