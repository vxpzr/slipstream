package github

import (
	"context"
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
