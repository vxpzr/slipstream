//go:build !darwin

package app

import "github.com/wailsapp/wails/v3/pkg/application"

// Only macOS has a menu bar. See platform_darwin.go.
func setMenu(_ *application.App) {}
