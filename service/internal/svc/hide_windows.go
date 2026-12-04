//go:build windows

package svc

import "syscall"

// hideWindow keeps schtasks/child processes off the user's screen.
func hideWindow() *syscall.SysProcAttr {
	return &syscall.SysProcAttr{HideWindow: true, CreationFlags: 0x0800_0000}
}
