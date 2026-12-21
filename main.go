package main

import (
	"embed"
	"log"

	"github.com/wailsapp/wails/v3/pkg/application"
)

//go:embed all:frontend/dist
var assets embed.FS

func main() {
	repos := NewRepoService()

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

	app.Window.NewWithOptions(application.WebviewWindowOptions{
		Title:            "Slipstream",
		Width:            1280,
		Height:           800,
		MinWidth:         900,
		MinHeight:        560,
		BackgroundColour: application.NewRGB(20, 23, 27),
		URL:              "/",
	})

	if err := app.Run(); err != nil {
		log.Fatal(err)
	}
}
