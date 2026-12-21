package github

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/vxpzr/slipstream/internal/git"
)

var repo = git.Slug{Owner: "o", Name: "r"}

func signedIn(t *testing.T, h http.HandlerFunc) *Client {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	c := New(&memStore{creds: &Credentials{AccessToken: "a"}})
	c.APIURL = srv.URL
	return c
}

func reply(body string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) { fmt.Fprint(w, body) }
}

func TestPulls(t *testing.T) {
	c := signedIn(t, func(w http.ResponseWriter, r *http.Request) {
		var q struct{ Variables map[string]any }
		json.NewDecoder(r.Body).Decode(&q)
		if fmt.Sprint(q.Variables["states"]) != "[CLOSED MERGED]" || q.Variables["after"] != "cur" {
			t.Errorf("%v", q.Variables)
		}
		// Checks are refused, but the rest is still useful.
		fmt.Fprint(w, `{"errors":[{"type":"FORBIDDEN","message":"no checks"}],"data":{"repository":{"pullRequests":{"totalCount":9,
			"pageInfo":{"hasNextPage":true,"endCursor":"next"},"nodes":[
			{"number":1,"title":"A","state":"MERGED","isDraft":true,"author":null,"commits":{"nodes":[]}},
			{"number":2,"title":"B","state":"OPEN","isDraft":true,"reviewDecision":"CHANGES_REQUESTED","author":{"login":"x","avatarUrl":"u"},
			 "commits":{"nodes":[{"commit":{"statusCheckRollup":{"state":"FAILURE"}}}]}}]}}}}`)
	})
	p, err := c.Pulls(t.Context(), repo, true, "cur")
	if err != nil || p.Total != 9 || p.Next != "next" || len(p.Pulls) != 2 {
		t.Fatalf("%+v %v", p, err)
	}
	if a, b := p.Pulls[0], p.Pulls[1]; a.State != "merged" || a.Author.Login != "ghost" || a.Checks != "" ||
		b.State != "draft" || b.Review != "changes" || b.Checks != "failed" || b.Author.Avatar != "u" {
		t.Fatalf("%+v", p.Pulls)
	}
}

func TestPullsWithoutAccess(t *testing.T) {
	c := signedIn(t, reply(`{"data":{"repository":null},"errors":[{"type":"NOT_FOUND","message":"x"}]}`))
	if _, err := c.Pulls(t.Context(), repo, false, ""); !errors.Is(err, ErrNoAccess) {
		t.Fatalf("got %v", err)
	}
	if _, err := c.Pull(t.Context(), repo, 1); !errors.Is(err, ErrNoAccess) {
		t.Fatalf("got %v", err)
	}
}

func TestPullConversation(t *testing.T) {
	c := signedIn(t, reply(`{"data":{"repository":{"pullRequest":{"number":5,"state":"OPEN","mergeable":"CONFLICTING","headRefName":"fix","baseRefName":"main",
		"headRepositoryOwner":{"login":"fork"},
		"commits":{"nodes":[{"commit":{"statusCheckRollup":{"state":"PENDING","contexts":{"totalCount":3,"nodes":[
			{"name":"ok","status":"COMPLETED","conclusion":"SUCCESS","detailsUrl":"d"},
			{"name":"busy","status":"IN_PROGRESS","conclusion":null},
			{"context":"old","state":"ERROR","targetUrl":"t"}]}}}}]},
		"comments":{"totalCount":1,"nodes":[{"bodyHTML":"<p>hi</p>","createdAt":"2026-01-02T00:00:00Z","author":{"login":"a"}}]},
		"reviews":{"totalCount":4,"nodes":[
			{"state":"APPROVED","submittedAt":"2026-01-03T00:00:00Z","comments":{"nodes":[]}},
			{"state":"PENDING","submittedAt":null,"bodyHTML":"secret","comments":{"nodes":[]}},
			{"state":"COMMENTED","submittedAt":"2026-01-01T00:00:00Z","comments":{"nodes":[]}},
			{"state":"COMMENTED","submittedAt":"2026-01-01T00:00:00Z","comments":{"totalCount":1,"nodes":[{"path":"a.go","line":null,"bodyHTML":"x"}]}}]}}}}}`))
	d, err := c.Pull(t.Context(), repo, 5)
	if err != nil {
		t.Fatal(err)
	}
	var checks, events []string
	for _, x := range d.CheckRuns {
		checks = append(checks, x.Name+"="+x.State)
	}
	for _, x := range d.Events {
		events = append(events, x.Kind)
	}
	if got := strings.Join(checks, " "); got != "old=failed busy=running ok=passed" {
		t.Error(got)
	}
	if got := strings.Join(events, " "); got != "reviewed comment approved" {
		t.Error(got)
	}
	if d.Head != "fork:fix" || !d.Conflicts || d.Partial || d.Checks != "running" {
		t.Errorf("%+v", d)
	}
}

func TestPullFiles(t *testing.T) {
	c := signedIn(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("page") == "1" {
			fmt.Fprint(w, "["+strings.Repeat(`{"filename":"x","status":"added","patch":"@@ -0,0 +1 @@\n+hi","additions":1},`, 99)+
				`{"filename":"new","previous_filename":"old","status":"renamed"}]`)
			return
		}
		fmt.Fprint(w, `[{"filename":"big","status":"modified","additions":9000},{"filename":"pic.png","status":"removed"}]`)
	})
	f, err := c.PullFiles(t.Context(), repo, 5)
	if err != nil || len(f.Files) != 102 || f.Partial {
		t.Fatalf("%v %v", f, err)
	}
	if d := f.Files[0].Diff; len(d.Lines) != 2 || d.Lines[1].Text != "hi" || d.Lines[1].New != 1 {
		t.Fatalf("%+v", d)
	}
	if f.Files[99].Orig != "old" || f.Files[99].Diff.Note != "" || !strings.Contains(f.Files[100].Diff.Note, "large") || f.Files[101].Kind != "deleted" {
		t.Fatalf("%+v", f.Files[99:])
	}
}
