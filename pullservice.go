package main

import (
	"context"
	"errors"
	"net/url"

	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/vxpzr/slipstream/internal/git"
	"github.com/vxpzr/slipstream/internal/github"
)

// PullService reads pull requests from GitHub.
type PullService struct {
	app    *application.App
	repos  *RepoService
	github *github.Client
}

// Slug is where a local repository lives on GitHub, or nil if it is not there.
func (s *PullService) Slug(ctx context.Context, repo string) (*git.Slug, error) {
	return with(s.repos, repo, func(r *git.Repo) (*git.Slug, error) { return r.GitHub(ctx) })
}

func (s *PullService) List(ctx context.Context, repo git.Slug, closed bool, after string) (*github.PullPage, error) {
	return s.github.Pulls(ctx, repo, closed, after)
}

func (s *PullService) Detail(ctx context.Context, repo git.Slug, number int) (*github.PullDetail, error) {
	return s.github.Pull(ctx, repo, number)
}

func (s *PullService) Files(ctx context.Context, repo git.Slug, number int) (*github.PullFiles, error) {
	return s.github.PullFiles(ctx, repo, number)
}

func (s *PullService) Comment(ctx context.Context, repo git.Slug, number int, body string) error {
	return s.github.Comment(ctx, repo, number, body)
}

func (s *PullService) Review(ctx context.Context, repo git.Slug, number int, sha, verdict, body string) error {
	return s.github.Review(ctx, repo, number, sha, verdict, body)
}

func (s *PullService) Merge(ctx context.Context, repo git.Slug, number int, sha, method string) error {
	return s.github.Merge(ctx, repo, number, sha, method)
}

// OpenLink opens a web page in the user's browser. Links come from other people's
// comments, so nothing that could start a program is allowed.
func (s *PullService) OpenLink(link string) error {
	u, err := url.Parse(link)
	if err != nil || (u.Scheme != "https" && u.Scheme != "http") || u.Host == "" {
		return errors.New("Slipstream can only open web links.")
	}
	return s.app.Browser.OpenURL(u.String())
}
