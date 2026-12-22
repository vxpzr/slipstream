package main

import (
	"os"
	"slices"
	"strings"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// findTools adds the usual places for Git and its helpers. An app opened from Finder
// doesn't get the PATH that a terminal has, so Homebrew's Git and Git LFS go missing.
func findTools() {
	current := strings.Split(os.Getenv("PATH"), ":")
	var extra []string
	for _, dir := range []string{"/opt/homebrew/bin", "/usr/local/bin", "/opt/local/bin"} {
		if !slices.Contains(current, dir) && exists(dir) {
			extra = append(extra, dir)
		}
	}
	os.Setenv("PATH", strings.Join(append(extra, current...), ":"))
}

// setMenu gives the menu bar only what applies here. Copy, paste and quit need it to
// work on a Mac. The standard one also has Reload and page zoom, which would only confuse.
func setMenu(app *application.App) {
	menu := app.NewMenu()
	menu.AddRole(application.AppMenu)
	menu.AddRole(application.EditMenu)
	menu.AddRole(application.WindowMenu)
	app.Menu.SetApplicationMenu(menu)
}
