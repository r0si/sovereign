//go:build windows

package winproc

import (
	"os/exec"
	"syscall"
)

// HideConsole prevents a console-subsystem child process launched by the
// windowed desktop console from allocating a visible console window.
// CREATE_NO_WINDOW suppresses the console allocation; HideWindow makes the
// startup show state consistent for processes that ignore the flag.
func HideConsole(cmd *exec.Cmd) {
	if cmd == nil {
		return
	}
	if cmd.SysProcAttr == nil {
		cmd.SysProcAttr = &syscall.SysProcAttr{}
	}
	cmd.SysProcAttr.HideWindow = true
	cmd.SysProcAttr.CreationFlags |= 0x08000000 // CREATE_NO_WINDOW
}
