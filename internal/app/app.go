// Package app is Slipstream itself: its window, and the services the interface calls.
package app

import (
	"io/fs"
	"log"
	"os"
	"runtime"

	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/vxpzr/slipstream/internal/git"
)

// Files are built into the program. They are outside this folder, so main hands them over.
type Files struct {
	Assets    fs.FS  // the interface
	Changelog string // CHANGELOG.md
	Version   []byte // build/windows/info.json
}

var (
	assets      fs.FS
	changelog   string
	versionFile []byte
)

// Run does what the command line asks for, which is to open the window if it says nothing.
func Run(files Files) {
	assets, changelog, versionFile = files.Assets, files.Changelog, files.Version
	if len(os.Args) > 1 && os.Args[1] == "--setup" {
		runSetup(os.Args[2:])
		return
	}
	if len(os.Args) > 1 && os.Args[1] == "--mcp" {
		runConnector()
		return
	}
	findTools()
	initial := ""
	var resumed *Handoff
	if len(os.Args) > 2 && os.Args[1] == "--restarted" {
		resumed = takeHandoff(os.Args[2])
		initial = resumed.Repo
	} else if len(os.Args) > 1 {
		initial = os.Args[1]
	}
	go clearOldCopies()
	go clearOldBuilds()
	settings := NewSettingsService()
	repos := NewRepoService(initial, func() bool { return settings.Get().ReopenLast })
	accounts := NewAccountService()
	git.GitHubToken = accounts.github.Token
	pulls := &PullService{repos: repos, github: accounts.github}
	releases := &ReleaseService{repos: repos, github: accounts.github, jobs: map[string]*buildJob{}}
	emit := func(name string, data any) { releases.app.Event.Emit(name, data) }
	releases.emit = emit
	computers := &ComputerService{emit: emit, heard: releases.heard, gone: releases.gone}
	releases.others = computers
	about := &AboutService{}
	updates := &UpdateService{resumed: resumed}
	fixes := &FixService{accounts: accounts}
	agents := NewAgentService(repos, pulls, settings)

	app := application.New(application.Options{
		Name:        "Slipstream",
		Description: "A fast, modern Git and GitHub client",
		Services: []application.Service{
			application.NewService(repos),
			application.NewService(accounts),
			application.NewService(pulls),
			application.NewService(releases),
			application.NewService(computers),
			application.NewService(settings),
			application.NewService(about),
			application.NewService(updates),
			application.NewService(fixes),
			application.NewService(agents),
		},
		Assets: application.AssetOptions{
			Handler: application.AssetFileServerFS(assets),
		},
		Mac: application.MacOptions{
			ApplicationShouldTerminateAfterLastWindowClosed: true,
		},
	})
	repos.app, accounts.app, pulls.app, releases.app, about.app, updates.app, agents.app = app, app, app, app, app, app, app

	setMenu(app)

	// Match the page behind it, so the window does not flash as it opens.
	background := application.NewRGB(255, 255, 255)
	if theme := settings.Get().Theme; theme == "dark" || (theme != "light" && app.Env.IsDarkMode()) {
		background = application.NewRGB(27, 27, 27)
	}

	// The app draws its own top row in place of a title bar. macOS keeps its
	// traffic lights, so there the title bar is made invisible instead.
	options := application.WebviewWindowOptions{
		Title:            "Slipstream",
		Width:            1280,
		Height:           800,
		MinWidth:         900,
		MinHeight:        560,
		BackgroundColour: background,
		URL:              "/",
		Frameless:        runtime.GOOS != "darwin",
		Mac: application.MacWindow{
			TitleBar: application.MacTitleBarHiddenInset,
		},
	}
	if resumed != nil && resumed.Maximised {
		options.StartState = application.WindowStateMaximised
	} else if resumed != nil && resumed.Width > 0 {
		options.InitialPosition = application.WindowXY
		options.X, options.Y, options.Width, options.Height = resumed.X, resumed.Y, resumed.Width, resumed.Height
	}
	updates.window = app.Window.NewWithOptions(options)
	agents.window, releases.window = updates.window, updates.window

	if err := app.Run(); err != nil {
		log.Fatal(err)
	}
}
