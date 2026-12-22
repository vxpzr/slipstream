package main

import (
	"context"
	"errors"
	"fmt"
	"net/url"
	"time"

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

// Find returns where a GitHub repository is on this computer, or nothing. It only
// looks at repositories the user has opened before, the latest first.
func (s *PullService) Find(ctx context.Context, want git.Slug) string {
	for _, known := range s.repos.Recents() {
		r, err := s.repos.load(ctx, known.Path)
		if err != nil {
			continue // moved or deleted since
		}
		if slug, err := r.GitHub(ctx); err == nil && slug != nil && slug.Same(want) {
			return r.Path
		}
	}
	return ""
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

func (s *PullService) CommentOnLine(ctx context.Context, repo git.Slug, number int, sha, path, side string, line int, body string) error {
	return s.github.CommentOnLine(ctx, repo, number, sha, path, side, line, body)
}

func (s *PullService) Reply(ctx context.Context, repo git.Slug, number int, thread, body string) error {
	return s.github.Reply(ctx, repo, number, thread, body)
}

// Checkout switches the local repository to a pull request's branch and returns the branch's name.
func (s *PullService) Checkout(ctx context.Context, path string, repo git.Slug, number int, head *git.Slug, branch string) (string, error) {
	return step(ctx, s.repos, path, "switch", fmt.Sprintf("Switched to pull request #%d", number), func(r *git.Repo) (string, error) { return r.CheckoutPull(ctx, repo, number, head, branch) })
}

// PullStart is what is needed to begin a pull request from the current branch.
type PullStart struct {
	Source  *git.PullSource `json:"source"`
	Default string          `json:"default"`
	Open    int             `json:"open"` // the pull request this branch already has, or 0
}

func (s *PullService) Start(ctx context.Context, path string, repo git.Slug) (*PullStart, error) {
	source, err := with(s.repos, path, func(r *git.Repo) (*git.PullSource, error) { return r.PullSource(ctx, repo) })
	if err != nil {
		return nil, err
	}
	out := &PullStart{Source: source}
	out.Default, out.Open, err = s.github.BranchInfo(ctx, repo, source.Head, source.HeadBranch)
	return out, err
}

// CommitsSince lists what a pull request into base would contain.
func (s *PullService) CommitsSince(ctx context.Context, path, remote, base string) ([]git.Commit, error) {
	return with(s.repos, path, func(r *git.Repo) ([]git.Commit, error) { return r.CommitsSince(ctx, remote, base) })
}

func (s *PullService) Create(ctx context.Context, repo git.Slug, p github.NewPull) (int, error) {
	return s.github.CreatePull(ctx, repo, p)
}

func (s *PullService) Builds(ctx context.Context, repo git.Slug, branch string) ([]github.Build, error) {
	return s.github.Builds(ctx, repo, branch)
}

func (s *PullService) Build(ctx context.Context, repo git.Slug, id int64) (*github.Build, error) {
	return s.github.Build(ctx, repo, id)
}

func (s *PullService) Issue(ctx context.Context, repo git.Slug, number int) (*github.Page, error) {
	return s.github.Issue(ctx, repo, number)
}

func (s *PullService) Release(ctx context.Context, repo git.Slug, tag string, id int64) (*github.Page, error) {
	return s.github.Release(ctx, repo, tag, id)
}

func (s *PullService) Jobs(ctx context.Context, repo git.Slug, build int64) ([]github.Job, error) {
	return s.github.Jobs(ctx, repo, build)
}

func (s *PullService) StepLog(ctx context.Context, repo git.Slug, job int64, step github.JobStep) (*github.StepLog, error) {
	return s.github.StepLog(ctx, repo, job, step)
}

func (s *PullService) Rerun(ctx context.Context, repo git.Slug, build int64, failed bool) error {
	return s.github.Rerun(ctx, repo, build, failed)
}

func (s *PullService) StopBuild(ctx context.Context, repo git.Slug, build int64) error {
	return s.github.StopBuild(ctx, repo, build)
}

func (s *PullService) MarkReady(ctx context.Context, id string) error {
	return s.github.MarkReady(ctx, id)
}

func (s *PullService) Repos(ctx context.Context) ([]github.RepoSummary, error) {
	return s.github.Repos(ctx)
}

func (s *PullService) Inbox(ctx context.Context) (*github.Inbox, error) { return s.github.Inbox(ctx) }

func (s *PullService) MarkRead(ctx context.Context, ids []string) error {
	return s.github.MarkRead(ctx, ids)
}

func (s *PullService) MarkAllRead(ctx context.Context, asOf time.Time) error {
	return s.github.MarkAllRead(ctx, asOf)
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
