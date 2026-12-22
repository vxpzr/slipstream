package main

import (
	_ "embed"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
)

//go:embed build/windows/info.json
var versionFile []byte

// AboutService tells the user what they are running, and removes it if they ask.
type AboutService struct {
	app *application.App
}

type About struct {
	Version string `json:"version"`
	// Installed is whether the Windows installer put it here, so there is an uninstaller.
	Installed bool `json:"installed"`
	// Updates is whether this copy can put new versions in place by itself.
	Updates bool `json:"updates"`
}

func (s *AboutService) Get() About {
	return About{Version: appVersion(), Installed: uninstaller() != "", Updates: canUpdate()}
}

func appVersion() string {
	if testVersion != "" {
		return testVersion
	}
	var info struct {
		Fixed struct {
			Version string `json:"product_version"`
		} `json:"fixed"`
	}
	json.Unmarshal(versionFile, &info)
	return info.Fixed.Version
}

// uninstaller is the one the installer put beside this app, if it did.
func uninstaller() string {
	self, err := os.Executable()
	if err != nil {
		return ""
	}
	file := filepath.Join(filepath.Dir(self), "uninstall.exe")
	if !exists(file) {
		return ""
	}
	return file
}

// Uninstall opens the uninstaller, which starts at once, and closes the app for it.
func (s *AboutService) Uninstall() error {
	file := uninstaller()
	if file == "" {
		return errors.New("This copy of Slipstream wasn't installed, so just delete its file.")
	}
	cmd := exec.Command(file, "/NOW")
	cmd.Dir = os.TempDir() // it can't delete a folder it is running in
	if err := cmd.Start(); err != nil {
		return errors.New("The uninstaller couldn't open. Try removing Slipstream from Windows Settings.")
	}
	// Stay until its window is about to show, so the screen is never empty between them.
	time.Sleep(1700 * time.Millisecond)
	s.app.Quit()
	return nil
}
