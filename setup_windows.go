package main

import (
	"os/exec"
	"syscall"
)

// newConsole gives a program a window of its own to print in.
func newConsole(cmd *exec.Cmd) *exec.Cmd {
	const createNewConsole = 0x10
	cmd.SysProcAttr = &syscall.SysProcAttr{CreationFlags: createNewConsole}
	return cmd
}

// command runs a program with its arguments exactly as written, with no quotes added.
func command(program, args string) *exec.Cmd {
	cmd := exec.Command(program)
	cmd.SysProcAttr = &syscall.SysProcAttr{CmdLine: `"` + program + `" ` + args}
	return cmd
}
