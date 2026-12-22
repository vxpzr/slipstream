package github

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/vxpzr/slipstream/internal/git"
)

// Inbox is what needs the user's attention across every repository.
type Inbox struct {
	Reviews []InboxPull `json:"reviews"` // waiting for the user's review
	Mine    []InboxPull `json:"mine"`    // the user's own open pull requests
	Notices []Notice    `json:"notices"` // unread notifications
	More    bool        `json:"more"`    // there is more of something than was fetched
	Problem string      `json:"problem"` // why part of it is missing, if it is
	AsOf    time.Time   `json:"asOf"`    // just after the newest notification, by GitHub's clock
}

type InboxPull struct {
	Pull
	Repo      git.Slug `json:"repo"`
	Conflicts bool     `json:"conflicts"`
}

// Notice is a notification, or several about the same workflow.
type Notice struct {
	IDs     []string  `json:"ids"`
	Repo    git.Slug  `json:"repo"`
	Type    string    `json:"type"`   // GitHub's name for it, such as PullRequest or CheckSuite
	Reason  string    `json:"reason"` // why GitHub sent it, such as mention
	Title   string    `json:"title"`
	Number  int       `json:"number"`  // of the pull request or issue, or 0
	Release int64     `json:"release"` // the ID of the release, or 0
	URL     string    `json:"url"`
	Updated time.Time `json:"updated"`
}

const (
	inboxPulls   = 50
	inboxNotices = 50 // the most GitHub gives at once
)

const inboxQuery = `query($size: Int!) {
  reviews: search(type: ISSUE, first: $size, query: "is:open is:pr archived:false draft:false review-requested:@me sort:updated-desc") { ...found }
  mine: search(type: ISSUE, first: $size, query: "is:open is:pr archived:false author:@me sort:updated-desc") { ...found }
}
fragment found on SearchResultItemConnection {
  issueCount
  nodes { ... on PullRequest {
    ` + pullFields + ` mergeable repository { name owner { login } }
    commits(last: 1) { nodes { commit { statusCheckRollup { state } } } }
  } }
}`

// Inbox fetches everything at once. If only one half can be had, it returns that half.
func (c *Client) Inbox(ctx context.Context) (*Inbox, error) {
	box := &Inbox{Reviews: []InboxPull{}, Mine: []InboxPull{}, Notices: []Notice{}}
	var pullsErr, noticesErr error
	var more bool
	var wg sync.WaitGroup
	wg.Go(func() { more, pullsErr = c.inboxPulls(ctx, box) })
	wg.Go(func() { noticesErr = c.notices(ctx, box) })
	wg.Wait()
	box.More = box.More || more
	if pullsErr != nil && noticesErr != nil && len(box.Reviews)+len(box.Mine) == 0 {
		return nil, pullsErr
	}
	if err := errors.Join(pullsErr, noticesErr); err != nil {
		box.Problem = err.Error()
	}
	return box, nil
}

func (c *Client) inboxPulls(ctx context.Context, box *Inbox) (more bool, err error) {
	type found struct {
		IssueCount int
		Nodes      []struct {
			pullNode
			Mergeable  string
			Repository struct {
				Name  string
				Owner struct{ Login string }
			}
		}
	}
	var data struct{ Reviews, Mine *found }
	// Organisations can hide their results and still leave the rest.
	err = c.query(ctx, inboxQuery, map[string]any{"size": inboxPulls}, &data)
	collect := func(f *found) []InboxPull {
		out := []InboxPull{}
		if f == nil {
			return out
		}
		more = more || f.IssueCount > len(f.Nodes)
		for _, n := range f.Nodes {
			if n.Number == 0 {
				continue
			}
			out = append(out, InboxPull{Pull: n.pull(), Repo: git.Slug{Owner: n.Repository.Owner.Login, Name: n.Repository.Name}, Conflicts: n.Mergeable == "CONFLICTING"})
		}
		return out
	}
	box.Reviews, box.Mine = collect(data.Reviews), collect(data.Mine)
	return more, err
}

func (c *Client) notices(ctx context.Context, box *Inbox) error {
	var list []struct {
		ID         string
		Reason     string
		UpdatedAt  time.Time `json:"updated_at"`
		Subject    struct{ Title, URL, Type string }
		Repository struct {
			Name  string
			Owner struct{ Login string }
		}
	}
	if err := c.Get(ctx, fmt.Sprintf("/notifications?per_page=%d", inboxNotices), &list); err != nil {
		return err
	}
	box.More = len(list) == inboxNotices
	if len(list) > 0 {
		// They come newest first. GitHub counts in whole seconds and leaves out the last one.
		box.AsOf = list[0].UpdatedAt.Add(time.Second)
	}
	same := map[string]int{}
	for _, x := range list {
		n := Notice{IDs: []string{x.ID}, Repo: git.Slug{Owner: x.Repository.Owner.Login, Name: x.Repository.Name},
			Type: x.Subject.Type, Reason: x.Reason, Title: x.Subject.Title, Updated: x.UpdatedAt}
		n.Number, n.URL = c.subjectPage(n.Repo, n.Type, x.Subject.URL)
		if n.Type == "Release" {
			n.Release, _ = strconv.ParseInt(x.Subject.URL[strings.LastIndex(x.Subject.URL, "/")+1:], 10, 64)
		}
		// Every run of a failing workflow sends its own, so they are folded into one.
		if n.Type == "CheckSuite" {
			key := n.Repo.Owner + "/" + n.Repo.Name + "\n" + n.Title
			if at, ok := same[key]; ok {
				box.Notices[at].IDs = append(box.Notices[at].IDs, x.ID)
				continue
			}
			same[key] = len(box.Notices)
		}
		box.Notices = append(box.Notices, n)
	}
	return nil
}

// subjectPage turns what a notification is about into a page a person can open.
// GitHub only gives an API address, and for some types not even that.
func (c *Client) subjectPage(repo git.Slug, kind, api string) (int, string) {
	home := c.WebURL + "/" + url.PathEscape(repo.Owner) + "/" + url.PathEscape(repo.Name)
	last := api[strings.LastIndex(api, "/")+1:]
	number, _ := strconv.Atoi(last)
	switch kind {
	case "PullRequest":
		if number > 0 {
			return number, fmt.Sprintf("%s/pull/%d", home, number)
		}
	case "Issue":
		if number > 0 {
			return number, fmt.Sprintf("%s/issues/%d", home, number)
		}
	case "Commit":
		if last != "" {
			return 0, home + "/commit/" + url.PathEscape(last)
		}
	case "CheckSuite":
		return 0, home + "/actions"
	case "Release":
		return 0, home + "/releases"
	case "Discussion":
		return 0, home + "/discussions"
	case "RepositoryInvitation":
		return 0, home + "/invitations"
	case "RepositoryVulnerabilityAlert", "RepositoryDependabotAlertsThread":
		return 0, home + "/security/dependabot"
	}
	return 0, home
}

// MarkRead marks notifications as read. They stay in the inbox on github.com.
func (c *Client) MarkRead(ctx context.Context, ids []string) error {
	for _, id := range ids {
		if _, err := strconv.ParseUint(id, 10, 64); err != nil {
			return errors.New("That notification can't be marked as read.")
		}
		if err := c.call(ctx, http.MethodPatch, "/notifications/threads/"+id, nil, nil); err != nil {
			return err
		}
	}
	return nil
}

// MarkAllRead marks every notification up to a moment as read, so nothing that
// arrived after the user last looked is lost.
func (c *Client) MarkAllRead(ctx context.Context, asOf time.Time) error {
	if asOf.IsZero() {
		return errors.New("The inbox has not loaded yet.")
	}
	body := fmt.Sprintf(`{"last_read_at":%q}`, asOf.UTC().Format(time.RFC3339))
	return c.call(ctx, http.MethodPut, "/notifications", []byte(body), nil)
}

// MarkReady takes a pull request out of draft.
func (c *Client) MarkReady(ctx context.Context, id string) error {
	var done struct{}
	return c.query(ctx, `mutation($id: ID!) { markPullRequestReadyForReview(input: {pullRequestId: $id}) { clientMutationId } }`,
		map[string]any{"id": id}, &done)
}
