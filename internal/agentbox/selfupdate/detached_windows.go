package selfupdate

import "syscall"

const detachedProcess = 0x00000008

// detached starts the check without a console window.
func detached() *syscall.SysProcAttr {
	return &syscall.SysProcAttr{HideWindow: true, CreationFlags: detachedProcess | syscall.CREATE_NEW_PROCESS_GROUP}
}
