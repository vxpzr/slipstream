//go:build !windows

package build

import (
	"context"
	"errors"
)

func Sandbox() SandboxState { return SandboxMissing }

func sandboxFree() error { return nil }

func openSandbox(context.Context, CleanTest, string) (SandboxWindow, error) {
	return nil, errors.New("only Windows has it")
}
