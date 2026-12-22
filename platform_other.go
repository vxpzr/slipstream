//go:build !darwin

package main

import "github.com/wailsapp/wails/v3/pkg/application"

// Only macOS needs these. See platform_darwin.go.
func findTools()                 {}
func setMenu(_ *application.App) {}
