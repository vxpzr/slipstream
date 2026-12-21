package github

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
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
	return c.write(ctx, http.MethodPost, repo, fmt.Sprintf("issues/%d/comments", number), map[string]string{"body": body})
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
		map[string]string{"event": event, "commit_id": sha, "body": body})
}

// Merge merges the commit the user was looking at. GitHub refuses if there have been pushes since.
func (c *Client) Merge(ctx context.Context, repo git.Slug, number int, sha, method string) error {
	if sha == "" || (method != "merge" && method != "squash" && method != "rebase") {
		return errors.New("This merge is missing its method or its commit.")
	}
	return c.write(ctx, http.MethodPut, repo, fmt.Sprintf("pulls/%d/merge", number),
		map[string]string{"sha": sha, "merge_method": method})
}

func (c *Client) write(ctx context.Context, method string, repo git.Slug, path string, fields map[string]string) error {
	body, err := json.Marshal(fields)
	if err != nil {
		return err
	}
	var reply struct{}
	return c.call(ctx, method, fmt.Sprintf("/repos/%s/%s/%s", url.PathEscape(repo.Owner), url.PathEscape(repo.Name), path), body, &reply)
}
