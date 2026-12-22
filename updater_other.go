//go:build !darwin

package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
)

// updateFile is the download that updates an installed copy.
func updateFile() string { return "Slipstream-Setup.exe" }

func canUpdate() bool { return uninstaller() != "" }

// putInPlace runs the new version's installer, which swaps the files while the app runs.
func putInPlace(ctx context.Context, setup, _ string) error {
	cmd := command(setup, "/S /UPDATE /D="+filepath.Dir(uninstaller()))
	cmd.Dir = filepath.Dir(setup)
	return cmd.Run()
}

// startNew opens the version that is now in place, which waits for this one to close.
func startNew() error {
	self, err := os.Executable()
	if err != nil {
		return err
	}
	// The installer moved this running copy aside, so the usual name is the new one.
	return exec.Command(filepath.Join(filepath.Dir(self), appFile), "--restarted", strconv.Itoa(os.Getpid())).Start()
}

// clearOldCopies removes what earlier updates moved aside.
func clearOldCopies() {
	if file := uninstaller(); file != "" {
		old, _ := filepath.Glob(filepath.Join(filepath.Dir(file), "slipstream-*.old"))
		for _, f := range old {
			os.Remove(f)
		}
	}
}
