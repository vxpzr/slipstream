package git

import (
	"os/exec"
	"syscall"
)

const createNoWindow = 0x08000000

// hideWindow stops a console from flashing up for every Git command.
func hideWindow(cmd *exec.Cmd) {
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: createNoWindow}
}
