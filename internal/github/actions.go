package github

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"github.com/vxpzr/slipstream/internal/git"
)

// mergeState says in one word what stands between a pull request and merging.
func mergeState(status, mergeable string) string {
	switch {
	case status == "DRAFT":
		return "draft"
	case status == "DIRTY" || mergeable == "CONFLICTING":
		return "conflicts"
	case status == "CLEAN" || status == "HAS_HOOKS":
		return "ready"
	case status == "UNSTABLE":
		return "unstable" // mergeable, but a check that is not required has not passed
	case status == "BEHIND":
		return "behind"
	case status == "BLOCKED":
		return "blocked"
	default:
		return "checking" // GitHub works this out in the background after each push
	}
}

// Comment adds to the conversation.
func (c *Client) Comment(ctx context.Context, repo git.Slug, number int, body string) error {
	if strings.TrimSpace(body) == "" {
		return errors.New("Write a comment first.")
	}
	return c.write(ctx, http.MethodPost, repo, fmt.Sprintf("issues/%d/comments", number), map[string]any{"body": body}, nil)
}

// CommentOnLine starts a conversation about one line of the commit the user was looking at.
func (c *Client) CommentOnLine(ctx context.Context, repo git.Slug, number int, sha, path, side string, line int, body string) error {
	if strings.TrimSpace(body) == "" {
		return errors.New("Write a comment first.")
	}
	if sha == "" || path == "" || line < 1 || (side != "LEFT" && side != "RIGHT") {
		return errors.New("This comment is missing its line or its commit.")
	}
	return c.write(ctx, http.MethodPost, repo, fmt.Sprintf("pulls/%d/comments", number),
		map[string]any{"body": body, "commit_id": sha, "path": path, "side": side, "line": line}, nil)
}

// Reply adds to a conversation about a line. The thread is named by its first comment.
func (c *Client) Reply(ctx context.Context, repo git.Slug, number int, thread, body string) error {
	if strings.TrimSpace(body) == "" {
		return errors.New("Write a comment first.")
	}
	id, err := strconv.ParseInt(thread, 10, 64)
	if err != nil {
		return errors.New("This conversation can't be replied to.")
	}
	return c.write(ctx, http.MethodPost, repo, fmt.Sprintf("pulls/%d/comments/%d/replies", number, id), map[string]any{"body": body}, nil)
}

// NewPull is a pull request that has not been opened yet.
type NewPull struct {
	Title string `json:"title"`
	Body  string `json:"body"`
	Head  string `json:"head"` // owner:branch
	Base  string `json:"base"`
	Draft bool   `json:"draft"`
}

// CreatePull opens a pull request and returns its number.
func (c *Client) CreatePull(ctx context.Context, repo git.Slug, p NewPull) (int, error) {
	if strings.TrimSpace(p.Title) == "" {
		return 0, errors.New("Give the pull request a title first.")
	}
	var made struct{ Number int }
	err := c.write(ctx, http.MethodPost, repo, "pulls",
		map[string]any{"title": strings.TrimSpace(p.Title), "body": p.Body, "head": p.Head, "base": p.Base, "draft": p.Draft}, &made)
	return made.Number, err
}

// BranchInfo gives the repository's default branch, and the number of the pull
// request already open for a branch, or 0.
func (c *Client) BranchInfo(ctx context.Context, repo, head git.Slug, branch string) (string, int, error) {
	var data struct {
		Repository *struct {
			DefaultBranchRef *struct{ Name string }
			PullRequests     struct {
				Nodes []struct {
					Number              int
					HeadRepositoryOwner *struct{ Login string }
				}
			}
		}
	}
	err := c.query(ctx, `query($owner: String!, $name: String!, $branch: String!) {
  repository(owner: $owner, name: $name) {
    defaultBranchRef { name }
    pullRequests(first: 30, headRefName: $branch, states: [OPEN]) { nodes { number headRepositoryOwner { login } } }
  }
}`, map[string]any{"owner": repo.Owner, "name": repo.Name, "branch": branch}, &data)
	if err != nil {
		return "", 0, err
	}
	if data.Repository == nil {
		return "", 0, ErrNoAccess
	}
	name := ""
	if d := data.Repository.DefaultBranchRef; d != nil {
		name = d.Name
	}
	for _, p := range data.Repository.PullRequests.Nodes {
		// Other people's forks can use the same branch name.
		if o := p.HeadRepositoryOwner; o != nil && strings.EqualFold(o.Login, head.Owner) {
			return name, p.Number, nil
		}
	}
	return name, 0, nil
}

// Review sends a verdict, approve or changes, on the commit the user was looking at.
func (c *Client) Review(ctx context.Context, repo git.Slug, number int, sha, verdict, body string) error {
	event := map[string]string{"approve": "APPROVE", "changes": "REQUEST_CHANGES"}[verdict]
	if event == "" || sha == "" {
		return errors.New("This review is missing its verdict or its commit.")
	}
	if verdict == "changes" && strings.TrimSpace(body) == "" {
		return errors.New("Say what should change first.")
	}
	return c.write(ctx, http.MethodPost, repo, fmt.Sprintf("pulls/%d/reviews", number),
		map[string]any{"event": event, "commit_id": sha, "body": body}, nil)
}

// Merge merges the commit the user was looking at. GitHub refuses if there have been pushes since.
func (c *Client) Merge(ctx context.Context, repo git.Slug, number int, sha, method string) error {
	if sha == "" || (method != "merge" && method != "squash" && method != "rebase") {
		return errors.New("This merge is missing its method or its commit.")
	}
	return c.write(ctx, http.MethodPut, repo, fmt.Sprintf("pulls/%d/merge", number),
		map[string]any{"sha": sha, "merge_method": method}, nil)
}

func (c *Client) write(ctx context.Context, method string, repo git.Slug, path string, fields map[string]any, out any) error {
	body, err := json.Marshal(fields)
	if err != nil {
		return err
	}
	if out == nil {
		out = &struct{}{}
	}
	return c.call(ctx, method, fmt.Sprintf("/repos/%s/%s/%s", url.PathEscape(repo.Owner), url.PathEscape(repo.Name), path), body, out)
}
