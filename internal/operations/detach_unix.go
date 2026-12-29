//go:build unix

package operations

import (
	"os/exec"
	"syscall"
)

// SetDetached arranges for cmd to outlive the terminal: it starts in a new
// session with no controlling terminal, so the hang-up sent when the
// terminal closes never reaches it.
func SetDetached(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
}
