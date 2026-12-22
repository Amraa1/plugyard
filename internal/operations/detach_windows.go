package operations

import (
	"os/exec"
	"syscall"

	"golang.org/x/sys/windows"
)

// SetDetached arranges for cmd to outlive the terminal: it starts with no
// console attached and in its own process group, so closing the console
// window or pressing Ctrl+C in it does not reach it.
func SetDetached(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: windows.DETACHED_PROCESS | windows.CREATE_NEW_PROCESS_GROUP,
	}
}
