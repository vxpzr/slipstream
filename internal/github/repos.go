package github

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"time"

	"github.com/vxpzr/slipstream/internal/git"
)

// RepoSummary is a repository the user could clone.
type RepoSummary struct {
	Slug    git.Slug  `json:"slug"`
	Private bool      `json:"private"`
	Fork    bool      `json:"fork"`
	About   string    `json:"about"`
	Pushed  time.Time `json:"pushed"`
}

// Repos lists the user's hundred most recently updated repositories, including
// ones they can only contribute to.
func (c *Client) Repos(ctx context.Context) ([]RepoSummary, error) {
	var list []struct {
		Name        string
		Owner       struct{ Login string }
		Private     bool
		Fork        bool
		Description string
		PushedAt    time.Time `json:"pushed_at"`
	}
	if err := c.Get(ctx, "/user/repos?sort=pushed&per_page=100", &list); err != nil {
		return nil, err
	}
	out := []RepoSummary{}
	for _, x := range list {
		out = append(out, RepoSummary{Slug: git.Slug{Owner: x.Owner.Login, Name: x.Name}, Private: x.Private, Fork: x.Fork, About: x.Description, Pushed: x.PushedAt})
	}
	return out, nil
}

// Fork copies a repository to the user's account and waits until it can be used.
// If they already have a fork, GitHub returns that one.
func (c *Client) Fork(ctx context.Context, repo git.Slug) (*git.Slug, error) {
	var made struct {
		Name  string
		Owner struct{ Login string }
	}
	if err := c.write(ctx, http.MethodPost, repo, "forks", map[string]any{}, &made); err != nil {
		return nil, err
	}
	fork := &git.Slug{Owner: made.Owner.Login, Name: made.Name}
	if fork.Owner == "" || fork.Name == "" || fork.Same(repo) {
		return nil, errors.New("GitHub did not make a fork.")
	}
	// GitHub answers before it has copied anything.
	for range 40 {
		var branches []struct{ Name string }
		if err := c.Get(ctx, repoPath(*fork)+"/branches?per_page=1", &branches); err == nil && len(branches) > 0 {
			return fork, nil
		}
		if err := c.wait(ctx, 1500*time.Millisecond); err != nil {
			return nil, err
		}
	}
	return nil, errors.New("GitHub is still making your fork. Try again in a minute.")
}

// Parent is the repository that a fork was made from, or nil if it is not a fork.
func (c *Client) Parent(ctx context.Context, repo git.Slug) (*git.Slug, error) {
	var found struct {
		Parent *struct {
			Name  string
			Owner struct{ Login string }
		}
	}
	if err := c.Get(ctx, repoPath(repo), &found); err != nil || found.Parent == nil {
		return nil, err
	}
	return &git.Slug{Owner: found.Parent.Owner.Login, Name: found.Parent.Name}, nil
}

func repoPath(repo git.Slug) string {
	return "/repos/" + url.PathEscape(repo.Owner) + "/" + url.PathEscape(repo.Name)
}
