package github

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/vxpzr/slipstream/internal/git"
)

// Page is an issue or a release, to read without leaving the app.
type Page struct {
	Title   string    `json:"title"`
	State   string    `json:"state"` // open or closed, or empty for a release
	URL     string    `json:"url"`
	Author  Person    `json:"author"`
	Created time.Time `json:"created"`
	Body    string    `json:"body"`
	Events  []Event   `json:"events"`
	Partial bool      `json:"partial"` // there are older comments than these
	Pull    bool      `json:"pull"`    // the number is a pull request's, so nothing else is filled in
}

const issueQuery = `query($owner: String!, $name: String!, $number: Int!) {
  repository(owner: $owner, name: $name) { issueOrPullRequest(number: $number) {
    __typename
    ... on Issue {
      title state url bodyHTML createdAt author { login avatarUrl }
      comments(last: 100) { totalCount nodes { bodyHTML createdAt author { login avatarUrl } } }
    }
  } }
}`

const releaseQuery = `query($owner: String!, $name: String!, $tag: String!) {
  repository(owner: $owner, name: $name) { release(tagName: $tag) {
    name tagName url descriptionHTML publishedAt createdAt author { login avatarUrl }
  } }
}`

// Issue fetches one issue with its conversation.
func (c *Client) Issue(ctx context.Context, repo git.Slug, number int) (*Page, error) {
	var data struct {
		Repository *struct {
			IssueOrPullRequest *struct {
				Typename                    string `json:"__typename"`
				Title, State, URL, BodyHTML string
				CreatedAt                   time.Time
				Author                      *actor
				Comments                    struct {
					TotalCount int
					Nodes      []struct {
						BodyHTML  string
						CreatedAt time.Time
						Author    *actor
					}
				}
			}
		}
	}
	err := c.query(ctx, issueQuery, map[string]any{"owner": repo.Owner, "name": repo.Name, "number": number}, &data)
	if data.Repository == nil || data.Repository.IssueOrPullRequest == nil {
		return nil, cmp.Or(err, ErrNoAccess)
	}
	n := data.Repository.IssueOrPullRequest
	if n.Typename == "PullRequest" {
		return &Page{Pull: true, Events: []Event{}}, nil
	}
	p := &Page{Title: n.Title, State: "open", URL: n.URL, Author: n.Author.person(), Created: n.CreatedAt, Body: n.BodyHTML,
		Events: []Event{}, Partial: n.Comments.TotalCount > len(n.Comments.Nodes)}
	if n.State == "CLOSED" {
		p.State = "closed"
	}
	for _, x := range n.Comments.Nodes {
		p.Events = append(p.Events, Event{Kind: "comment", Author: x.Author.person(), Time: x.CreatedAt, Body: x.BodyHTML, Comments: []LineComment{}})
	}
	return p, nil
}

// Release fetches the notes of a release by its tag, or by its ID if the tag isn't known.
func (c *Client) Release(ctx context.Context, repo git.Slug, tag string, id int64) (*Page, error) {
	if tag == "" {
		var found struct {
			Tag string `json:"tag_name"`
		}
		if err := c.Get(ctx, fmt.Sprintf("%s/releases/%d", repoPath(repo), id), &found); err != nil {
			return nil, err
		}
		if tag = found.Tag; tag == "" {
			return nil, errors.New("That release isn't there any more.")
		}
	}
	var data struct {
		Repository *struct {
			Release *struct {
				Name, TagName, URL, DescriptionHTML string
				PublishedAt, CreatedAt              time.Time
				Author                              *actor
			}
		}
	}
	err := c.query(ctx, releaseQuery, map[string]any{"owner": repo.Owner, "name": repo.Name, "tag": tag}, &data)
	if data.Repository == nil || data.Repository.Release == nil {
		return nil, cmp.Or(err, ErrNoAccess)
	}
	n := data.Repository.Release
	p := &Page{Title: cmp.Or(n.Name, n.TagName), URL: n.URL, Author: n.Author.person(), Created: n.PublishedAt, Body: n.DescriptionHTML, Events: []Event{}}
	if p.Created.IsZero() {
		p.Created = n.CreatedAt
	}
	return p, nil
}
