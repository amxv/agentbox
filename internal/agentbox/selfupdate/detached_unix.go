//go:build !windows

package selfupdate

import "syscall"

// detached gives the check a session of its own, so closing the terminal or
// stopping the command's process group doesn't matter to it, or it to them.
func detached() *syscall.SysProcAttr { return &syscall.SysProcAttr{Setsid: true} }
