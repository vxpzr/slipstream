//go:build !windows

package main

import (
	"os/exec"
	"strings"
)

func newConsole(cmd *exec.Cmd) *exec.Cmd { return cmd }

// Only Windows has an installer. This is here so the app builds elsewhere.
func command(program, args string) *exec.Cmd {
	return exec.Command(program, strings.Fields(args)...)
}
