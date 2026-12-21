package main

import (
	"os/exec"
	"syscall"
)

// command runs a program with its arguments exactly as written, with no quotes added.
func command(program, args string) *exec.Cmd {
	cmd := exec.Command(program)
	cmd.SysProcAttr = &syscall.SysProcAttr{CmdLine: `"` + program + `" ` + args}
	return cmd
}
