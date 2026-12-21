package main

import "github.com/wailsapp/wails/v3/pkg/application"

// RepoService is everything the interface can ask the Go side to do.
type RepoService struct {
	app *application.App
}

func NewRepoService() *RepoService { return &RepoService{} }
