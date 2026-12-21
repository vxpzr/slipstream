package github

import (
	"cmp"
	"context"
	"fmt"
	"net/url"
	"slices"
	"strings"
	"time"

	"github.com/vxpzr/slipstream/internal/git"
)

type Person struct {
	Login  string `json:"login"`
	Avatar string `json:"avatar"`
}

// Pull is one row in the list of pull requests.
type Pull struct {
	Number  int       `json:"number"`
	Title   string    `json:"title"`
	Author  Person    `json:"author"`
	State   string    `json:"state"`  // open, draft, merged or closed
	Review  string    `json:"review"` // approved, changes, needed, or empty
	Checks  string    `json:"checks"` // passed, failed, running, or empty
	Updated time.Time `json:"updated"`
}

type PullPage struct {
	Pulls []Pull `json:"pulls"`
	Total int    `json:"total"`
	Next  string `json:"next"` // pass to Pulls for the next page; empty on the last one
}

type PullDetail struct {
	Pull
	URL       string    `json:"url"`
	Body      string    `json:"body"` // HTML, already cleaned by GitHub
	Head      string    `json:"head"`
	Base      string    `json:"base"`
	Created   time.Time `json:"created"`
	Added     int       `json:"added"`
	Deleted   int       `json:"deleted"`
	Files     int       `json:"files"`
	Conflicts bool      `json:"conflicts"`
	CheckRuns []Check   `json:"checkRuns"`
	Events    []Event   `json:"events"`
	// Partial means that there is more conversation or checks than was fetched.
	Partial bool `json:"partial"`

	ID      string `json:"id"`      // what GitHub calls it when changing its state
	HeadSHA string `json:"headSha"` // the commit being looked at
	Mine    bool   `json:"mine"`
	// HeadRepo is where the branch lives, or nil if that repository was deleted.
	HeadRepo   *git.Slug `json:"headRepo"`
	HeadBranch string    `json:"headBranch"`
	Threads    []Thread  `json:"threads"`
	Merge      Merge     `json:"merge"`
}

// Merge is whether and how the signed-in user can merge a pull request.
type Merge struct {
	Allowed bool     `json:"allowed"` // the user may write to the repository
	State   string   `json:"state"`   // ready, unstable, blocked, behind, conflicts, draft or checking
	Methods []string `json:"methods"` // merge, squash and rebase, where the repository allows them
	Default string   `json:"default"`
}

type Check struct {
	Name  string `json:"name"`
	State string `json:"state"` // passed, failed, running or skipped
	URL   string `json:"url"`
}

// Event is a comment or a review. Kind is comment, approved, changes, reviewed or dismissed.
type Event struct {
	Kind     string        `json:"kind"`
	Author   Person        `json:"author"`
	Time     time.Time     `json:"time"`
	Body     string        `json:"body"`
	Comments []LineComment `json:"comments"`
}

// LineComment is a comment on a line of code.
type LineComment struct {
	Path string `json:"path"`
	Line int    `json:"line"` // 0 when the line is no longer in the diff
	Body string `json:"body"`
}

// Thread is a conversation about one line of the diff. Old lines are on the LEFT side.
type Thread struct {
	ID       string  `json:"id"` // of its first comment, which is what replies are attached to
	Path     string  `json:"path"`
	Line     int     `json:"line"` // 0 when the line is no longer in the diff
	Side     string  `json:"side"`
	Resolved bool    `json:"resolved"`
	Comments []Event `json:"comments"`
}

type PullFiles struct {
	Files   []PullFile `json:"files"`
	Partial bool       `json:"partial"`
}

type PullFile struct {
	git.File
	Diff *git.Diff `json:"diff"`
}

const (
	pageSize     = 50
	maxFilePages = 10
)

// These mirror GitHub's own shapes.
type (
	actor struct{ Login, AvatarURL string }

	rollup struct {
		State    string
		Contexts struct {
			TotalCount int
			Nodes      []struct {
				Name, Status, Conclusion, DetailsURL string // check runs
				Context, State, TargetURL            string // older commit statuses
			}
		}
	}

	pullNode struct {
		Number         int
		Title          string
		IsDraft        bool
		State          string
		ReviewDecision string
		UpdatedAt      time.Time
		Author         *actor
		Commits        struct {
			Nodes []struct {
				Commit struct{ StatusCheckRollup *rollup }
			}
		}
	}
)

const pullFields = `number title isDraft state reviewDecision updatedAt author { login avatarUrl(size: 64) }`

func (a *actor) person() Person {
	if a == nil {
		return Person{Login: "ghost"} // what GitHub shows for deleted accounts
	}
	return Person{Login: a.Login, Avatar: a.AvatarURL}
}

func (n *pullNode) rollup() *rollup {
	if len(n.Commits.Nodes) == 0 {
		return nil
	}
	return n.Commits.Nodes[0].Commit.StatusCheckRollup
}

func (n *pullNode) pull() Pull {
	p := Pull{Number: n.Number, Title: n.Title, Author: n.Author.person(), Updated: n.UpdatedAt}
	switch {
	case n.State == "MERGED":
		p.State = "merged"
	case n.State == "CLOSED":
		p.State = "closed"
	case n.IsDraft:
		p.State = "draft"
	default:
		p.State = "open"
	}
	p.Review = map[string]string{"APPROVED": "approved", "CHANGES_REQUESTED": "changes", "REVIEW_REQUIRED": "needed"}[n.ReviewDecision]
	if r := n.rollup(); r != nil {
		p.Checks = checkState(r.State)
	}
	return p
}

func checkState(s string) string {
	switch s {
	case "SUCCESS":
		return "passed"
	case "FAILURE", "ERROR", "TIMED_OUT", "STARTUP_FAILURE", "ACTION_REQUIRED", "CANCELLED":
		return "failed"
	case "SKIPPED", "NEUTRAL", "STALE":
		return "skipped"
	default:
		return "running"
	}
}

const listQuery = `query($owner: String!, $name: String!, $states: [PullRequestState!], $size: Int!, $after: String) {
  repository(owner: $owner, name: $name) {
    pullRequests(first: $size, after: $after, states: $states, orderBy: {field: UPDATED_AT, direction: DESC}) {
      totalCount
      pageInfo { hasNextPage endCursor }
      nodes { ` + pullFields + ` commits(last: 1) { nodes { commit { statusCheckRollup { state } } } } }
    }
  }
}`

// Pulls lists pull requests, most recently updated first.
func (c *Client) Pulls(ctx context.Context, repo git.Slug, closed bool, after string) (*PullPage, error) {
	vars := map[string]any{"owner": repo.Owner, "name": repo.Name, "size": pageSize, "states": []string{"OPEN"}}
	if closed {
		vars["states"] = []string{"CLOSED", "MERGED"}
	}
	if after != "" {
		vars["after"] = after
	}
	var data struct {
		Repository *struct {
			PullRequests struct {
				TotalCount int
				PageInfo   struct {
					HasNextPage bool
					EndCursor   string
				}
				Nodes []pullNode
			}
		}
	}
	// A repository can hide its checks and still share the rest, so use whatever came back.
	if err := c.query(ctx, listQuery, vars, &data); err != nil && data.Repository == nil {
		return nil, err
	}
	if data.Repository == nil {
		return nil, ErrNoAccess
	}
	list := data.Repository.PullRequests
	page := &PullPage{Pulls: []Pull{}, Total: list.TotalCount}
	for i := range list.Nodes {
		page.Pulls = append(page.Pulls, list.Nodes[i].pull())
	}
	if list.PageInfo.HasNextPage {
		page.Next = list.PageInfo.EndCursor
	}
	return page, nil
}

const detailQuery = `query($owner: String!, $name: String!, $number: Int!) {
  repository(owner: $owner, name: $name) {
    viewerPermission mergeCommitAllowed squashMergeAllowed rebaseMergeAllowed viewerDefaultMergeMethod
    pullRequest(number: $number) {
      ` + pullFields + `
      id url bodyHTML createdAt additions deletions changedFiles mergeable mergeStateStatus baseRefName headRefName headRefOid viewerDidAuthor
      headRepositoryOwner { login } headRepository { name owner { login } }
      reviewThreads(last: 100) { totalCount nodes {
        path line diffSide isResolved
        comments(first: 50) { totalCount nodes { fullDatabaseId bodyHTML createdAt author { login avatarUrl(size: 64) } } }
      } }
      commits(last: 1) { nodes { commit { statusCheckRollup { state contexts(first: 100) {
        totalCount
        nodes {
          ... on CheckRun { name status conclusion detailsUrl }
          ... on StatusContext { context state targetUrl }
        }
      } } } } }
      comments(last: 100) { totalCount nodes { bodyHTML createdAt author { login avatarUrl(size: 64) } } }
      reviews(last: 60) { totalCount nodes {
        state bodyHTML submittedAt author { login avatarUrl(size: 64) }
        comments(first: 30) { totalCount nodes { path line bodyHTML } }
      } }
    }
  }
}`

// Pull fetches one pull request with its checks and conversation.
func (c *Client) Pull(ctx context.Context, repo git.Slug, number int) (*PullDetail, error) {
	var data struct {
		Repository *struct {
			ViewerPermission         string
			MergeCommitAllowed       bool
			SquashMergeAllowed       bool
			RebaseMergeAllowed       bool
			ViewerDefaultMergeMethod string
			PullRequest              *struct {
				pullNode
				ID                       string
				MergeStateStatus         string
				HeadRefOid               string
				ViewerDidAuthor          bool
				URL                      string
				BodyHTML                 string
				CreatedAt                time.Time
				Additions, Deletions     int
				ChangedFiles             int
				Mergeable                string
				BaseRefName, HeadRefName string
				HeadRepositoryOwner      *struct{ Login string }
				HeadRepository           *struct {
					Name  string
					Owner struct{ Login string }
				}
				ReviewThreads struct {
					TotalCount int
					Nodes      []struct {
						Path, DiffSide string
						Line           int
						IsResolved     bool
						Comments       struct {
							TotalCount int
							Nodes      []struct {
								FullDatabaseID string
								BodyHTML       string
								CreatedAt      time.Time
								Author         *actor
							}
						}
					}
				}
				Comments struct {
					TotalCount int
					Nodes      []struct {
						BodyHTML  string
						CreatedAt time.Time
						Author    *actor
					}
				}
				Reviews struct {
					TotalCount int
					Nodes      []struct {
						State, BodyHTML string
						SubmittedAt     time.Time
						Author          *actor
						Comments        struct {
							TotalCount int
							Nodes      []struct {
								Path     string
								Line     int
								BodyHTML string
							}
						}
					}
				}
			}
		}
	}
	err := c.query(ctx, detailQuery, map[string]any{"owner": repo.Owner, "name": repo.Name, "number": number}, &data)
	if data.Repository == nil || data.Repository.PullRequest == nil {
		return nil, cmp.Or(err, ErrNoAccess)
	}
	n := data.Repository.PullRequest
	d := &PullDetail{
		Pull: n.pull(), URL: n.URL, Body: n.BodyHTML, Head: n.HeadRefName, Base: n.BaseRefName, Created: n.CreatedAt,
		Added: n.Additions, Deleted: n.Deletions, Files: n.ChangedFiles, Conflicts: n.Mergeable == "CONFLICTING",
		CheckRuns: []Check{}, Events: []Event{},
		Partial: n.Comments.TotalCount > len(n.Comments.Nodes) || n.Reviews.TotalCount > len(n.Reviews.Nodes),
	}
	d.ID = n.ID
	d.HeadSHA, d.Mine, d.HeadBranch = n.HeadRefOid, n.ViewerDidAuthor, n.HeadRefName
	if h := n.HeadRepository; h != nil {
		d.HeadRepo = &git.Slug{Owner: h.Owner.Login, Name: h.Name}
	}
	d.Threads = []Thread{}
	d.Partial = d.Partial || n.ReviewThreads.TotalCount > len(n.ReviewThreads.Nodes)
	for _, x := range n.ReviewThreads.Nodes {
		if len(x.Comments.Nodes) == 0 {
			continue
		}
		t := Thread{ID: x.Comments.Nodes[0].FullDatabaseID, Path: x.Path, Line: x.Line, Side: x.DiffSide, Resolved: x.IsResolved}
		for _, c := range x.Comments.Nodes {
			t.Comments = append(t.Comments, Event{Kind: "comment", Author: c.Author.person(), Time: c.CreatedAt, Body: c.BodyHTML, Comments: []LineComment{}})
		}
		d.Partial = d.Partial || x.Comments.TotalCount > len(x.Comments.Nodes)
		d.Threads = append(d.Threads, t)
	}
	r := data.Repository
	d.Merge = Merge{
		Allowed: slices.Contains([]string{"ADMIN", "MAINTAIN", "WRITE"}, r.ViewerPermission),
		State:   mergeState(n.MergeStateStatus, n.Mergeable),
		Methods: []string{},
		Default: strings.ToLower(r.ViewerDefaultMergeMethod),
	}
	for _, m := range []struct {
		name string
		ok   bool
	}{{"merge", r.MergeCommitAllowed}, {"squash", r.SquashMergeAllowed}, {"rebase", r.RebaseMergeAllowed}} {
		if m.ok {
			d.Merge.Methods = append(d.Merge.Methods, m.name)
		}
	}
	if o := n.HeadRepositoryOwner; o != nil && o.Login != repo.Owner {
		d.Head = o.Login + ":" + d.Head
	}
	if r := n.rollup(); r != nil {
		d.Partial = d.Partial || r.Contexts.TotalCount > len(r.Contexts.Nodes)
		for _, x := range r.Contexts.Nodes {
			check := Check{Name: cmp.Or(x.Name, x.Context), URL: cmp.Or(x.DetailsURL, x.TargetURL)}
			// A check run has no conclusion until it finishes.
			check.State = checkState(cmp.Or(x.Conclusion, x.State, x.Status))
			d.CheckRuns = append(d.CheckRuns, check)
		}
		order := []string{"failed", "running", "passed", "skipped"}
		slices.SortStableFunc(d.CheckRuns, func(a, b Check) int {
			return cmp.Or(cmp.Compare(slices.Index(order, a.State), slices.Index(order, b.State)), cmp.Compare(a.Name, b.Name))
		})
	}
	for _, x := range n.Comments.Nodes {
		d.Events = append(d.Events, Event{Kind: "comment", Author: x.Author.person(), Time: x.CreatedAt, Body: x.BodyHTML, Comments: []LineComment{}})
	}
	for _, x := range n.Reviews.Nodes {
		e := Event{Author: x.Author.person(), Time: x.SubmittedAt, Body: x.BodyHTML, Comments: []LineComment{}}
		switch x.State {
		case "PENDING":
			continue // the user's own unsent review
		case "APPROVED":
			e.Kind = "approved"
		case "CHANGES_REQUESTED":
			e.Kind = "changes"
		case "DISMISSED":
			e.Kind = "dismissed"
		default:
			e.Kind = "reviewed"
		}
		for _, l := range x.Comments.Nodes {
			e.Comments = append(e.Comments, LineComment{Path: l.Path, Line: l.Line, Body: l.BodyHTML})
		}
		d.Partial = d.Partial || x.Comments.TotalCount > len(x.Comments.Nodes)
		if e.Kind == "reviewed" && e.Body == "" && len(e.Comments) == 0 {
			continue
		}
		d.Events = append(d.Events, e)
	}
	slices.SortStableFunc(d.Events, func(a, b Event) int { return a.Time.Compare(b.Time) })
	return d, nil
}

// PullFiles fetches what a pull request changes.
func (c *Client) PullFiles(ctx context.Context, repo git.Slug, number int) (*PullFiles, error) {
	const perPage = 100
	out := &PullFiles{Files: []PullFile{}}
	for page := 1; ; page++ {
		if page > maxFilePages {
			out.Partial = true
			return out, nil
		}
		var files []struct {
			Filename         string
			PreviousFilename string `json:"previous_filename"`
			Status           string
			Additions        int
			Deletions        int
			Patch            string
		}
		path := fmt.Sprintf("/repos/%s/%s/pulls/%d/files?per_page=%d&page=%d",
			url.PathEscape(repo.Owner), url.PathEscape(repo.Name), number, perPage, page)
		if err := c.Get(ctx, path, &files); err != nil {
			return nil, err
		}
		for _, f := range files {
			kind := map[string]string{"added": "added", "removed": "deleted", "renamed": "renamed", "copied": "copied"}[f.Status]
			file := PullFile{File: git.File{Path: f.Filename, Orig: f.PreviousFilename, Kind: cmp.Or(kind, "modified")}}
			file.Diff = git.ParsePatch(f.Patch)
			file.Diff.Added, file.Diff.Deleted = f.Additions, f.Deletions
			if f.Patch == "" && f.Additions+f.Deletions > 0 {
				file.Diff.Note = "GitHub doesn't send changes this large. Open the pull request on GitHub to see them."
			} else if f.Patch == "" && f.Status != "renamed" {
				file.Diff.Note = "This file is empty or isn't text, so there are no lines to compare."
			}
			out.Files = append(out.Files, file)
		}
		if len(files) < perPage {
			return out, nil
		}
	}
}
