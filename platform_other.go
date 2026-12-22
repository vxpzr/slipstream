//go:build !darwin

package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// findTools adds the usual place for Git if it is missing. An app that was open while
// Git was installed doesn't get the new PATH.
func findTools() {
	if runtime.GOOS != "windows" {
		return
	}
	if _, err := exec.LookPath("git"); err == nil {
		return
	}
	for _, folder := range []string{os.Getenv("ProgramFiles"), filepath.Join(os.Getenv("LocalAppData"), "Programs")} {
		if dir := filepath.Join(folder, "Git", "cmd"); folder != "" && exists(filepath.Join(dir, "git.exe")) {
			os.Setenv("PATH", os.Getenv("PATH")+string(os.PathListSeparator)+dir)
			return
		}
	}
}

// Only macOS has a menu bar. See platform_darwin.go.
func setMenu(_ *application.App) {}
