package github

import (
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/vxpzr/slipstream/internal/git"
)

const inboxReply = `{"data":{"reviews":{"issueCount":1,"nodes":[{"number":7,"title":"Look","state":"OPEN","mergeable":"CONFLICTING","repository":{"name":"app","owner":{"login":"them"}}},{}]},"mine":{"issueCount":0,"nodes":[]}}}`

func TestInbox(t *testing.T) {
	c := signedIn(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/graphql" {
			fmt.Fprint(w, inboxReply)
			return
		}
		item := func(id, kind, title, url string) string {
			return fmt.Sprintf(`{"id":%q,"reason":"mention","updated_at":"2026-01-02T00:00:00Z","subject":{"title":%q,"type":%q,"url":%s},"repository":{"name":"app","owner":{"login":"them"}}}`, id, title, kind, url)
		}
		fmt.Fprint(w, "["+strings.Join([]string{
			item("1", "CheckSuite", "CI failed", "null"), item("2", "PullRequest", "Look", `"https://api.github.com/repos/them/app/pulls/7"`),
			item("3", "CheckSuite", "CI failed", "null"), item("4", "CheckSuite", "Deploy failed", "null"),
			item("5", "Issue", "Bug", `"https://api.github.com/repos/them/app/issues/9"`),
			item("6", "SomethingNew", "?", "null"),
		}, ",")+"]")
	})
	c.WebURL = "https://github.com"
	box, err := c.Inbox(t.Context())
	if err != nil || box.Problem != "" || box.More || box.AsOf.Format(time.DateTime) != "2026-01-02 00:00:01" {
		t.Fatalf("%+v %v", box, err)
	}
	if len(box.Reviews) != 1 || box.Reviews[0].Repo.Owner != "them" || !box.Reviews[0].Conflicts || len(box.Mine) != 0 {
		t.Errorf("%+v", box)
	}
	var got []string
	for _, n := range box.Notices {
		got = append(got, fmt.Sprintf("%s %d %s", strings.Join(n.IDs, "+"), n.Number, strings.TrimPrefix(n.URL, "https://github.com/them/app")))
	}
	if s := strings.Join(got, "\n"); s != "1+3 0 /actions\n2 7 /pull/7\n4 0 /actions\n5 9 /issues/9\n6 0 " {
		t.Errorf("got:\n%s", s)
	}
}

func TestInboxKeepsTheHalfThatWorked(t *testing.T) {
	c := signedIn(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/graphql" {
			fmt.Fprint(w, inboxReply)
			return
		}
		http.Error(w, `{"message":"no notifications for you"}`, http.StatusForbidden)
	})
	box, err := c.Inbox(t.Context())
	if err != nil || len(box.Reviews) != 1 || !strings.Contains(box.Problem, "no notifications for you") {
		t.Fatalf("%+v %v", box, err)
	}
	c = signedIn(t, func(w http.ResponseWriter, _ *http.Request) { http.Error(w, `{}`, http.StatusBadGateway) })
	if _, err := c.Inbox(t.Context()); err == nil {
		t.Error("both halves failed without an error")
	}
}

func TestMarkRead(t *testing.T) {
	var got []string
	c := signedIn(t, func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		got = append(got, r.Method+" "+r.URL.Path+" "+string(body))
		if r.URL.Path == "/graphql" {
			fmt.Fprint(w, `{"data":{}}`)
			return
		}
		w.WriteHeader(http.StatusResetContent) // GitHub sends no body
	})
	for _, err := range []error{
		c.MarkRead(t.Context(), []string{"1", "2"}),
		c.MarkAllRead(t.Context(), time.Date(2026, 1, 2, 3, 4, 5, 6, time.UTC)),
		c.MarkReady(t.Context(), "PR_x"),
	} {
		if err != nil {
			t.Error(err)
		}
	}
	if len(got) != 4 || got[1] != "PATCH /notifications/threads/2 " || got[2] != `PUT /notifications {"last_read_at":"2026-01-02T03:04:05Z"}` || !strings.Contains(got[3], `"PR_x"`) {
		t.Errorf("sent %q", got)
	}
	if c.MarkRead(t.Context(), []string{"../../user"}) == nil || c.MarkAllRead(t.Context(), time.Time{}) == nil || len(got) != 4 {
		t.Error("sent something it should not have")
	}
}

func TestPages(t *testing.T) {
	replies := map[string]string{
		"issueOrPullRequest": `{"data":{"repository":{"issueOrPullRequest":{"__typename":"Issue","title":"Bug","state":"CLOSED","url":"u","bodyHTML":"<p>x</p>","author":null,"comments":{"totalCount":3,"nodes":[{"bodyHTML":"<p>y</p>","author":{"login":"them"}}]}}}}}`,
		"release(":           `{"data":{"repository":{"release":{"name":"","tagName":"v2","descriptionHTML":"<p>notes</p>","createdAt":"2026-01-02T00:00:00Z","publishedAt":null}}}}`,
	}
	c := signedIn(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/repos/them/app/releases/5" {
			fmt.Fprint(w, `{"tag_name":"v2"}`)
			return
		}
		body, _ := io.ReadAll(r.Body)
		for part, reply := range replies {
			if strings.Contains(string(body), part) {
				fmt.Fprint(w, reply)
			}
		}
	})
	repo := git.Slug{Owner: "them", Name: "app"}
	p, err := c.Issue(t.Context(), repo, 9)
	if err != nil || p.State != "closed" || !p.Partial || len(p.Events) != 1 || p.Events[0].Author.Login != "them" {
		t.Errorf("%+v %v", p, err)
	}
	p, err = c.Release(t.Context(), repo, "", 5)
	if err != nil || p.Title != "v2" || p.Body != "<p>notes</p>" || p.Created.Year() != 2026 {
		t.Errorf("%+v %v", p, err)
	}
	replies["issueOrPullRequest"] = `{"data":{"repository":{"issueOrPullRequest":{"__typename":"PullRequest"}}}}`
	if p, err = c.Issue(t.Context(), repo, 9); err != nil || !p.Pull {
		t.Errorf("%+v %v", p, err)
	}
	replies["issueOrPullRequest"] = `{"data":{"repository":{"issueOrPullRequest":null}}}`
	if _, err = c.Issue(t.Context(), repo, 9); err == nil {
		t.Error("a missing issue was found")
	}
}
