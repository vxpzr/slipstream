package github

import (
	"fmt"
	"io"
	"net/http"
	"strings"
	"testing"

	"github.com/vxpzr/slipstream/internal/git"
)

func TestActions(t *testing.T) {
	var got []string
	c := signedIn(t, func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		got = append(got, r.Method+" "+r.URL.Path+" "+string(body))
		fmt.Fprint(w, `{"id":1}`)
	})
	ctx := t.Context()
	for _, err := range []error{
		c.Comment(ctx, repo, 5, "hi"),
		c.Review(ctx, repo, 5, "abc", "approve", ""),
		c.Review(ctx, repo, 5, "abc", "changes", "fix it"),
		c.Merge(ctx, repo, 5, "abc", "squash"),
		c.CommentOnLine(ctx, repo, 5, "abc", "a b.go", "LEFT", 7, "why?"),
		c.Reply(ctx, repo, 5, "4981164032", "because"),
	} {
		if err != nil {
			t.Error(err)
		}
	}
	want := []string{
		`POST /repos/o/r/issues/5/comments {"body":"hi"}`,
		`POST /repos/o/r/pulls/5/reviews {"body":"","commit_id":"abc","event":"APPROVE"}`,
		`POST /repos/o/r/pulls/5/reviews {"body":"fix it","commit_id":"abc","event":"REQUEST_CHANGES"}`,
		`PUT /repos/o/r/pulls/5/merge {"merge_method":"squash","sha":"abc"}`,
		`POST /repos/o/r/pulls/5/comments {"body":"why?","commit_id":"abc","line":7,"path":"a b.go","side":"LEFT"}`,
		`POST /repos/o/r/pulls/5/comments/4981164032/replies {"body":"because"}`,
	}
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("got:\n%s", strings.Join(got, "\n"))
	}

	// None of these may reach GitHub.
	got = nil
	for name, err := range map[string]error{
		"blank comment":    c.Comment(ctx, repo, 5, " \n"),
		"unexplained":      c.Review(ctx, repo, 5, "abc", "changes", " "),
		"unknown verdict":  c.Review(ctx, repo, 5, "abc", "x", "y"),
		"no commit":        c.Merge(ctx, repo, 5, "", "merge"),
		"unknown method":   c.Merge(ctx, repo, 5, "abc", "octopus"),
		"no line":          c.CommentOnLine(ctx, repo, 5, "abc", "a", "LEFT", 0, "x"),
		"no side":          c.CommentOnLine(ctx, repo, 5, "abc", "a", "", 1, "x"),
		"bad thread":       c.Reply(ctx, repo, 5, "../1", "x"),
		"review no commit": c.Review(ctx, repo, 5, "", "approve", ""),
	} {
		if err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
	if got != nil {
		t.Errorf("sent %v", got)
	}
}

func TestRefusalsAreExplainedAndNotRepeated(t *testing.T) {
	for reply, want := range map[string]string{
		`{"message":"Unprocessable Entity","errors":["Can not approve your own pull request"]}`: "your own pull request",
		`{"message":"Validation Failed","errors":[{"message":"Body is too long"}]}`:             "too long",
		`{"message":"Head branch was modified. Review and try the merge again."}`:               "Head branch was modified",
	} {
		calls := 0
		c := signedIn(t, func(w http.ResponseWriter, _ *http.Request) {
			calls++
			http.Error(w, reply, http.StatusUnprocessableEntity)
		})
		if err := c.Comment(t.Context(), repo, 5, "hi"); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("got %v", err)
		}
		if calls != 1 {
			t.Errorf("sent %d times", calls)
		}
	}
}

func TestMergeOptions(t *testing.T) {
	c := signedIn(t, reply(`{"data":{"repository":{"viewerPermission":"WRITE","squashMergeAllowed":true,"rebaseMergeAllowed":true,
		"viewerDefaultMergeMethod":"SQUASH","pullRequest":{"number":5,"state":"OPEN","mergeable":"MERGEABLE","mergeStateStatus":"UNSTABLE",
		"headRefOid":"abc","viewerDidAuthor":true}}}}`))
	d, err := c.Pull(t.Context(), repo, 5)
	if err != nil {
		t.Fatal(err)
	}
	if m := d.Merge; !m.Allowed || m.State != "unstable" || strings.Join(m.Methods, " ") != "squash rebase" || m.Default != "squash" || d.HeadSHA != "abc" || !d.Mine {
		t.Fatalf("%+v", d)
	}
	c = signedIn(t, reply(`{"data":{"repository":{"viewerPermission":"READ","pullRequest":{"number":5,"state":"OPEN","mergeStateStatus":"UNKNOWN"}}}}`))
	if d, _ := c.Pull(t.Context(), repo, 5); d.Merge.Allowed || d.Merge.State != "checking" {
		t.Fatalf("%+v", d.Merge)
	}
}

func TestCreatePull(t *testing.T) {
	c := signedIn(t, func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		if r.URL.Path == "/graphql" {
			fmt.Fprint(w, `{"data":{"repository":{"defaultBranchRef":{"name":"trunk"},"pullRequests":{"nodes":[
				{"number":3,"headRepositoryOwner":{"login":"stranger"}},{"number":4,"headRepositoryOwner":{"login":"Me"}}]}}}}`)
			return
		}
		if want := `{"base":"main","body":"b","draft":true,"head":"me:fix","title":"T"}`; string(body) != want {
			t.Errorf("sent %s", body)
		}
		fmt.Fprint(w, `{"number":12}`)
	})
	n, err := c.CreatePull(t.Context(), repo, NewPull{Title: " T ", Body: "b", Head: "me:fix", Base: "main", Draft: true})
	if err != nil || n != 12 {
		t.Fatalf("%d %v", n, err)
	}
	if _, err := c.CreatePull(t.Context(), repo, NewPull{Title: " "}); err == nil {
		t.Error("accepted a blank title")
	}
	base, open, err := c.BranchInfo(t.Context(), repo, git.Slug{Owner: "me"}, "fix")
	if err != nil || base != "trunk" || open != 4 {
		t.Fatalf("%s %d %v", base, open, err)
	}
}

func TestThreads(t *testing.T) {
	c := signedIn(t, reply(`{"data":{"repository":{"pullRequest":{"number":5,"state":"OPEN","headRefName":"fix",
		"headRepository":{"name":"r","owner":{"login":"fork"}},"reviewThreads":{"totalCount":2,"nodes":[
		{"path":"a.go","line":7,"diffSide":"LEFT","isResolved":true,"comments":{"totalCount":1,"nodes":[{"fullDatabaseId":"4981164032","bodyHTML":"hi"}]}},
		{"path":"b.go","line":null,"diffSide":"RIGHT","comments":{"nodes":[]}}]}}}}}`))
	d, err := c.Pull(t.Context(), repo, 5)
	if err != nil || len(d.Threads) != 1 || d.HeadRepo.Owner != "fork" || d.HeadBranch != "fix" {
		t.Fatalf("%+v %v", d, err)
	}
	if x := d.Threads[0]; x.ID != "4981164032" || x.Line != 7 || x.Side != "LEFT" || !x.Resolved || x.Comments[0].Body != "hi" {
		t.Fatalf("%+v", x)
	}
}
