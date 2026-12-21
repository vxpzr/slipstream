package main

import (
	"embed"
	"log"
	"os"

	"github.com/wailsapp/wails/v3/pkg/application"
)

//go:embed all:frontend/dist
var assets embed.FS

func main() {
	initial := ""
	if len(os.Args) > 1 {
		initial = os.Args[1]
	}
	repos := NewRepoService(initial)

	app := application.New(application.Options{
		Name:        "Slipstream",
		Description: "A fast, modern Git and GitHub client",
		Services: []application.Service{
			application.NewService(repos),
		},
		Assets: application.AssetOptions{
			Handler: application.AssetFileServerFS(assets),
		},
		Mac: application.MacOptions{
			ApplicationShouldTerminateAfterLastWindowClosed: true,
		},
	})
	repos.app = app

	// Match the page behind it, so the window does not flash as it opens.
	background := application.NewRGB(255, 255, 255)
	if app.Env.IsDarkMode() {
		background = application.NewRGB(20, 23, 27)
	}

	app.Window.NewWithOptions(application.WebviewWindowOptions{
		Title:            "Slipstream",
		Width:            1280,
		Height:           800,
		MinWidth:         900,
		MinHeight:        560,
		BackgroundColour: background,
		URL:              "/",
	})

	if err := app.Run(); err != nil {
		log.Fatal(err)
	}
}
