package main

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
)

// Code editors that open a folder given as an argument, by where they are installed.
var editors = []struct{ name, windows, mac string }{
	{"VS Code", `Microsoft VS Code\Code.exe`, "Visual Studio Code"},
	{"Cursor", `cursor\Cursor.exe`, "Cursor"},
	{"Windsurf", `Windsurf\Windsurf.exe`, "Windsurf"},
	{"Zed", `Zed\Zed.exe`, "Zed"},
	{"VSCodium", `VSCodium\VSCodium.exe`, "VSCodium"},
	{"Sublime Text", `Sublime Text\sublime_text.exe`, "Sublime Text"},
}

func findEditor() (name, program string) {
	home, _ := os.UserHomeDir()
	for _, e := range editors {
		places := []string{filepath.Join("/Applications", e.mac+".app"), filepath.Join(home, "Applications", e.mac+".app")}
		if runtime.GOOS == "windows" {
			places = []string{filepath.Join(os.Getenv("LOCALAPPDATA"), "Programs", e.windows), filepath.Join(os.Getenv("ProgramFiles"), e.windows)}
		}
		for _, p := range places {
			if exists(p) {
				return e.name, p
			}
		}
	}
	return "", ""
}

// Editor is the name of the code editor on this computer, or nothing without one.
func (s *RepoService) Editor() string {
	name, _ := findEditor()
	return name
}

// OpenIn opens a listed repository in the code editor, at one of its files if there is
// one, or in a terminal.
func (s *RepoService) OpenIn(repo, file string, terminal bool) error {
	if s.listed(repo) == nil {
		return errors.New("That repository is not on the list.")
	}
	dir := filepath.FromSlash(repo)
	if !exists(dir) {
		return errors.New("That folder is no longer there.")
	}
	if terminal {
		return openTerminal(dir)
	}
	_, program := findEditor()
	if program == "" {
		return errors.New("There is no code editor that Slipstream knows on this computer.")
	}
	args := []string{dir}
	if file != "" {
		if !filepath.IsLocal(filepath.FromSlash(file)) {
			return errors.New("That file isn't in this repository.")
		}
		args = append(args, filepath.Join(dir, filepath.FromSlash(file)))
	}
	if strings.HasSuffix(program, ".app") {
		args, program = append([]string{"-a", program}, args...), "/usr/bin/open"
	}
	return start(exec.Command(program, args...))
}

func openTerminal(dir string) error {
	if runtime.GOOS == "darwin" {
		return start(exec.Command("/usr/bin/open", "-a", "Terminal", dir))
	}
	cmd := newConsole(exec.Command("powershell.exe", "-NoLogo"))
	if wt, err := exec.LookPath("wt.exe"); err == nil {
		// It would take a ; in the folder's name for the start of another command.
		cmd = exec.Command(wt, "-d", ".")
	}
	cmd.Dir = dir
	return start(cmd)
}

// start runs a program that goes on by itself.
func start(cmd *exec.Cmd) error {
	if err := cmd.Start(); err != nil {
		return err
	}
	go cmd.Wait()
	return nil
}

// ShowFile shows one of a listed repository's files in Finder or File Explorer.
func (s *RepoService) ShowFile(repo, file string) error {
	path := filepath.FromSlash(file)
	if s.listed(repo) == nil || !filepath.IsLocal(path) {
		return errors.New("That file isn't in this repository.")
	}
	path = filepath.Join(filepath.FromSlash(repo), path)
	if !exists(path) {
		return errors.New("That file is no longer there.")
	}
	return s.app.Env.OpenFileManager(path, true)
}
