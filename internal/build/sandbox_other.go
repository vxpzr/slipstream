//go:build !windows

package build

import "errors"

func Sandbox() SandboxState { return SandboxMissing }

func sandboxFree() error { return nil }

func openSandbox(CleanTest, string) error { return errors.New("only Windows has it") }
