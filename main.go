// Slipstream is a Git and GitHub client. Its code is in internal/app.
package main

import (
	"embed"

	"github.com/vxpzr/slipstream/internal/app"
)

// Go can only build in files that are beside or below the code that asks for them.
var (
	//go:embed all:frontend/dist
	assets embed.FS
	//go:embed CHANGELOG.md
	changelog string
	//go:embed build/windows/info.json
	version []byte
)

func main() {
	app.Run(app.Files{Assets: assets, Changelog: changelog, Version: version})
}
