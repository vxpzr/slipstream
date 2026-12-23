package app

import (
	"context"
	"errors"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
)

const appFile = "slipstream.exe"

// SetupService is behind the setup window. The Windows installer opens it by running
// this app with --setup, and it then runs that same installer silently to do the work.
type SetupService struct {
	app    *application.App
	remove bool
	runner string // the installer or uninstaller to run
	info   SetupInfo
}

type SetupInfo struct {
	Mode    string `json:"mode"` // install, update or remove
	Folder  string `json:"folder"`
	Version string `json:"version"`
	Now     bool   `json:"now"`   // the user already said yes, so start at once
	Lacks   []Tool `json:"lacks"` // tools that this can install as well
}

// newSetup takes what follows --setup: install or remove, the program that does the
// work, the folder, the version, and "now" to skip the first screen.
func newSetup(args []string) (*SetupService, error) {
	if len(args) < 3 || (args[0] != "install" && args[0] != "remove") {
		return nil, errors.New("--setup is only for the installer")
	}
	s := &SetupService{remove: args[0] == "remove", runner: args[1]}
	s.info = SetupInfo{Mode: args[0], Folder: filepath.Clean(args[2])}
	if len(args) > 3 {
		s.info.Version = args[3]
	}
	s.info.Now = len(args) > 4 && args[4] == "now"
	if !s.remove && exists(filepath.Join(s.info.Folder, appFile)) {
		s.info.Mode = "update"
	}
	return s, nil
}

func exists(path string) bool {
	_, err := os.Stat(path)
	return err == nil
}

func (s *SetupService) Info() SetupInfo {
	s.info.Lacks = []Tool{}
	if s.info.Mode != "install" || !hasProgram("winget") {
		return s.info
	}
	refreshTools()
	for _, t := range knownTools {
		if t.find() == "" {
			s.info.Lacks = append(s.info.Lacks, Tool{ID: t.id, Name: t.name})
		}
	}
	return s.info
}

// Add installs a tool that the user ticked.
func (s *SetupService) Add(ctx context.Context, id string) error {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Minute)
	defer cancel()
	_, err := installTool(ctx, id)
	if err != nil {
		log.Printf("setup: adding %s: %v", id, err)
	}
	return err
}

// ChooseFolder shows the system folder picker. It returns nothing if the user cancels.
func (s *SetupService) ChooseFolder(current string) (string, error) {
	start := current
	for !exists(start) && filepath.Dir(start) != start {
		start = filepath.Dir(start)
	}
	picked, err := s.app.Dialog.OpenFile().
		CanChooseDirectories(true).CanChooseFiles(false).CanCreateDirectories(true).
		SetTitle("Choose where to install Slipstream").SetDirectory(start).PromptForSingleSelection()
	if err != nil || picked == "" {
		return "", err
	}
	return installFolder(picked), nil
}

// installFolder gives the app a folder of its own inside the one the user picked.
func installFolder(picked string) string {
	picked = filepath.Clean(picked)
	if strings.EqualFold(filepath.Base(picked), "Slipstream") {
		return picked
	}
	return filepath.Join(picked, "Slipstream")
}

// Run installs, updates or removes the app. It returns what went wrong in words for
// the user, or nothing if it worked.
func (s *SetupService) Run(folder string, shortcut bool) string {
	var err error
	if s.remove {
		err = s.uninstall()
	} else {
		err = s.install(folder, shortcut)
	}
	if err == nil {
		return ""
	}
	log.Printf("setup: %v", err)
	var exit *exec.ExitError
	if errors.As(err, &exit) && exit.ExitCode() == 5 {
		return "Slipstream is open. Close it, then try again."
	}
	if errors.Is(err, errFolder) {
		return "Slipstream can't be put in that folder. Choose another one."
	}
	return "Something went wrong. Try again, or restart your computer first."
}

var errFolder = errors.New("cannot write to the folder")

func (s *SetupService) install(folder string, shortcut bool) error {
	if !filepath.IsAbs(folder) {
		return errFolder
	}
	if err := os.MkdirAll(folder, 0o755); err != nil {
		return errors.Join(errFolder, err)
	}
	probe, err := os.CreateTemp(folder, "setup-*.tmp")
	if err != nil {
		return errors.Join(errFolder, err)
	}
	probe.Close()
	os.Remove(probe.Name())

	flags := "/S"
	if shortcut {
		flags += " /DESKTOP"
	}
	closeConnectors(folder)
	// The installer takes the folder last and without quotes, even if it has spaces.
	if err := command(s.runner, flags+" /D="+folder).Run(); err != nil {
		return err
	}
	if !exists(filepath.Join(folder, appFile)) {
		return errors.New("the installer finished but the app is missing")
	}
	s.info.Folder = folder
	return nil
}

func (s *SetupService) uninstall() error {
	closeConnectors(s.info.Folder)
	if s.info.Now {
		waitUntilClosed(filepath.Join(s.info.Folder, appFile))
	}
	// A program can't delete its own file, so a copy of the uninstaller does the work.
	dir, err := os.MkdirTemp("", "slipstream-remove-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	data, err := os.ReadFile(s.runner)
	if err != nil {
		return err
	}
	runner := filepath.Join(dir, "uninstall.exe")
	if err := os.WriteFile(runner, data, 0o700); err != nil {
		return err
	}
	if err := command(runner, "/S _?="+s.info.Folder).Run(); err != nil {
		return err
	}
	if exists(filepath.Join(s.info.Folder, appFile)) {
		return errors.New("the uninstaller finished but the app is still there")
	}
	forgetApps(s.info.Folder)
	return nil
}

// closingFile in the app's folder tells copies that AI apps have started to close. They
// have no window, so the user could not close them.
const closingFile = "closing"

func closeConnectors(folder string) {
	app, sign := filepath.Join(folder, appFile), filepath.Join(folder, closingFile)
	if !inUse(app) || os.WriteFile(sign, nil, 0o600) != nil {
		return
	}
	defer os.Remove(sign)
	for range 15 {
		time.Sleep(200 * time.Millisecond)
		if !inUse(app) {
			return
		}
	}
}

// inUse is whether a program is running. Windows won't open its file for writing then.
func inUse(file string) bool {
	f, err := os.OpenFile(file, os.O_RDWR, 0)
	if err == nil {
		f.Close()
	}
	return err != nil && !os.IsNotExist(err)
}

// waitUntilClosed gives the app a few seconds to finish closing.
func waitUntilClosed(file string) {
	for range 40 {
		if !inUse(file) {
			return
		}
		time.Sleep(200 * time.Millisecond)
	}
}

// Open starts the app that was just installed.
func (s *SetupService) Open() error {
	cmd := exec.Command(filepath.Join(s.info.Folder, appFile))
	cmd.Dir = s.info.Folder
	return cmd.Start()
}

func runSetup(args []string) {
	setup, err := newSetup(args)
	if err != nil {
		log.Fatal(err)
	}
	title := "Slipstream Setup"
	if setup.remove {
		title = "Uninstall Slipstream"
	}
	// The browser part keeps its files beside this copy, which the installer deletes.
	self, _ := os.Executable()
	setup.app = application.New(application.Options{
		Name:     title,
		Services: []application.Service{application.NewService(setup)},
		Assets:   application.AssetOptions{Handler: application.AssetFileServerFS(assets)},
		Windows:  application.WindowsOptions{WebviewUserDataPath: filepath.Join(filepath.Dir(self), "view")},
	})
	height := 480
	if len(setup.Info().Lacks) > 0 { // there is more to choose
		height = 560
	}
	window := setup.app.Window.NewWithOptions(application.WebviewWindowOptions{
		Title:            title,
		Width:            560,
		Height:           height,
		DisableResize:    true,
		Frameless:        true,
		BackgroundColour: application.NewRGB(27, 27, 27),
		URL:              "/?setup",
	})
	window.Focus()
	if err := setup.app.Run(); err != nil {
		log.Fatal(err)
	}
}
