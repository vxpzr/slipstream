package main

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/vxpzr/slipstream/internal/github"
)

type heldSignIn struct{ creds *github.Credentials }

func (h *heldSignIn) Load() (*github.Credentials, error) { return h.creds, nil }
func (h *heldSignIn) Save(c *github.Credentials) error   { h.creds = c; return nil }
func (h *heldSignIn) Delete() error                      { h.creds = nil; return nil }

// online gives the rig a pretend GitHub, and returns what was sent to it.
func (r *agentRig) online(answer func(path string) string) (sent func() []string) {
	r.git("remote", "add", "origin", "https://github.com/o/shop.git")
	var got []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		if q.Method != http.MethodGet && q.URL.Path != "/graphql" {
			var body map[string]any
			json.NewDecoder(q.Body).Decode(&body)
			text, _ := json.Marshal(body)
			got = append(got, fmt.Sprintf("%s %s %s", q.Method, q.URL.Path, text))
			fmt.Fprint(w, "{}")
			return
		}
		fmt.Fprint(w, answer(q.URL.Path))
	}))
	r.Cleanup(srv.Close)
	client := github.New(&heldSignIn{&github.Credentials{AccessToken: "made-up", User: github.User{Login: "me"}}})
	client.APIURL = srv.URL
	r.s.pulls.github = client
	return func() []string { out := got; got = nil; return out }
}

// yes calls a tool that has to ask, and allows it.
func (r *agentRig) yes(tool string, args map[string]any, wants string, local bool) string {
	r.Helper()
	wait := r.answering(true, false, func(a AgentAsk) {
		if a.Wants != wants || a.Local != local || a.Label == "" {
			r.Errorf("%s: the user saw %+v", tool, a)
		}
	})
	text, err := r.call(tool, args)
	wait()
	if err != nil {
		r.Fatalf("%s: %v", tool, err)
	}
	return text
}

func (r *agentRig) read(name string) string {
	r.Helper()
	data, err := os.ReadFile(filepath.Join(r.dir, name))
	if err != nil {
		r.Fatal(err)
	}
	return strings.ReplaceAll(string(data), "\r\n", "\n")
}

// save commits one file and returns the commit.
func (r *agentRig) save(name, text, summary string) string {
	r.Helper()
	r.write(name, text)
	r.git("add", "-A")
	r.git("commit", "-qm", summary)
	return r.git("rev-parse", "HEAD")
}

func pullReply(state, merge string) string {
	return `{"data":{"repository":{"viewerPermission":"WRITE","mergeCommitAllowed":true,"squashMergeAllowed":true,"viewerDefaultMergeMethod":"MERGE",
		"pullRequest":{"number":5,"title":"Add carts","state":"` + state + `","mergeable":"MERGEABLE","mergeStateStatus":"` + merge + `","headRefName":"carts","baseRefName":"main",
		"headRefOid":"abc","headRepositoryOwner":{"login":"o"},"author":{"login":"ann"},"bodyHTML":"<p>Lets people <b>buy</b> &amp; pay.</p><ul><li>One</li></ul>","changedFiles":2,"additions":7,"deletions":1,
		"reviewThreads":{"totalCount":1,"nodes":[{"path":"cart.go","line":7,"diffSide":"RIGHT","isResolved":false,"comments":{"totalCount":1,"nodes":[{"fullDatabaseId":"77","bodyHTML":"<p>Why not a map?</p>","author":{"login":"ben"}}]}}]},
		"comments":{"totalCount":1,"nodes":[{"bodyHTML":"<p>Nice</p>","createdAt":"2026-01-02T00:00:00Z","author":{"login":"cat"}}]}}}}}`
}

func TestAgentPullRequests(t *testing.T) {
	r := newAgentRig(t)
	r.allow("ask")
	state, merge := "OPEN", "CLEAN"
	sent := r.online(func(path string) string {
		if strings.HasSuffix(path, "/files") {
			return `[{"filename":"cart.go","status":"added","additions":1,"patch":"@@ -0,0 +1 @@\n+package cart"}]`
		}
		return pullReply(state, merge)
	})
	five := func(more ...string) map[string]any {
		args := map[string]any{"number": 5}
		for i := 0; i < len(more); i += 2 {
			args[more[i]] = more[i+1]
		}
		return args
	}

	text, err := r.call("pull_request", five())
	for _, want := range []string{"Add carts", "Lets people buy & pay.", "- One", "cat, comment", "Nice", "Conversation 77 about cart.go, line 7, open", "Why not a map?", "Merging: ready"} {
		if err != nil || !strings.Contains(text, want) {
			t.Errorf("no %q in %q %v", want, text, err)
		}
	}
	if text, err := r.call("pull_request_changes", five()); err != nil || !strings.Contains(text, "+package cart") {
		t.Errorf("%q %v", text, err)
	}
	text, err = r.call("pull_request", nil)
	r.refused(text, err, "number")
	text, err = r.call("comment", five("text", " "))
	r.refused(text, err, "Write the comment")
	text, err = r.call("reply_to_review", five("conversation", "1", "text", "Hi"))
	r.refused(text, err, "no such conversation")
	text, err = r.call("merge_pull_request", five("method", "rebase"))
	r.refused(text, err, "only these methods: merge, squash")
	wait := r.answering(false, false, func(a AgentAsk) {
		if a.Text != "Hello" || !slices.Contains(a.Facts, AgentFact{"Posted as", "me"}) || !slices.Contains(a.Facts, AgentFact{"Pull request", "#5 Add carts"}) {
			t.Errorf("the user saw %+v", a)
		}
	})
	text, err = r.call("comment", five("text", "Hello"))
	wait()
	r.refused(text, err, "said no")
	if got := sent(); len(got) != 0 {
		t.Fatalf("sent without a yes: %v", got)
	}

	r.yes("comment", five("text", "Hello"), "comment on a pull request", false)
	r.yes("reply_to_review", five("conversation", "77", "text", "Good idea"), "reply to a review", false)
	r.yes("merge_pull_request", five("method", "squash"), "merge a pull request", false)
	want := []string{`POST /repos/o/shop/issues/5/comments {"body":"Hello"}`, `POST /repos/o/shop/pulls/5/comments/77/replies {"body":"Good idea"}`,
		`PUT /repos/o/shop/pulls/5/merge {"merge_method":"squash","sha":"abc"}`}
	if got := sent(); !slices.Equal(got, want) {
		t.Errorf("sent %q", got)
	}

	for status, why := range map[string]string{"DIRTY": "conflicts", "BLOCKED": "rules", "BEHIND": "up to date", "DRAFT": "draft", "UNKNOWN": "still working"} {
		merge = status
		text, err = r.call("merge_pull_request", five())
		r.refused(text, err, why)
	}
	state = "MERGED"
	text, err = r.call("merge_pull_request", five())
	r.refused(text, err, "already merged")
	if got := sent(); len(got) != 0 {
		t.Errorf("sent %v", got)
	}
}

func TestAgentRerunsBuilds(t *testing.T) {
	r := newAgentRig(t)
	r.allow("ask")
	end := "failure"
	run := func() string {
		return `{"id":9,"name":"Test","run_number":3,"head_branch":"main","status":"completed","conclusion":"` + end + `"}`
	}
	sent := r.online(func(path string) string {
		switch {
		case strings.HasSuffix(path, "/runs"):
			return `{"workflow_runs":[` + run() + `]}`
		case strings.HasSuffix(path, "/jobs"):
			return `{"jobs":[]}`
		}
		return run()
	})
	if text, err := r.call("builds", nil); err != nil || !strings.Contains(text, "id 9") {
		t.Errorf("%q %v", text, err)
	}
	text, err := r.call("rerun_build", nil)
	r.refused(text, err, "build's id")
	r.yes("rerun_build", map[string]any{"build": 9}, "run a build again", false)
	end = "success"
	text, err = r.call("rerun_build", map[string]any{"build": 9})
	r.refused(text, err, "Nothing failed")
	r.yes("rerun_build", map[string]any{"build": 9, "all_jobs": true}, "run a build again", false)
	got := strings.Join(sent(), "\n")
	if got != "POST /repos/o/shop/actions/runs/9/rerun-failed-jobs null\nPOST /repos/o/shop/actions/runs/9/rerun null" {
		t.Errorf("sent %q", got)
	}
}

// fork leaves main and side with different changes to a.txt, on main.
func (r *agentRig) fork() {
	r.git("switch", "-qc", "side")
	r.save("a.txt", "side\n", "Side")
	r.git("switch", "-q", "main")
	r.save("a.txt", "main\n", "Main")
}

func TestAgentMerges(t *testing.T) {
	r := newAgentRig(t)
	r.allow("ask")
	r.fork()
	before := r.git("rev-parse", "HEAD")
	name := map[string]any{"name": "side"}
	for _, tool := range []string{"finish_merge", "stop_merge", "resolve_conflict"} {
		text, err := r.call(tool, nil)
		r.refused(text, err, "Nothing is in progress")
	}
	text, err := r.call("merge_branch", map[string]any{"name": "gone"})
	r.refused(text, err, "no branch called")

	if text := r.yes("merge_branch", name, "merge a branch", true); !strings.Contains(text, "stopped at conflicts in:\na.txt") {
		t.Error(text)
	}
	text, err = r.call("conflicts", nil)
	if err != nil || !strings.Contains(text, "ours is main, theirs is side") || !strings.Contains(text, "< main") || !strings.Contains(text, "> side") {
		t.Errorf("%q %v", text, err)
	}
	text, err = r.call("merge_branch", name)
	r.refused(text, err, "in progress")
	text, err = r.call("finish_merge", nil)
	r.refused(text, err, "still have conflicts: a.txt")
	r.yes("stop_merge", nil, "stop a merge", false)
	if r.git("rev-parse", "HEAD") != before || r.read("a.txt") != "main\n" {
		t.Error("stopping didn't put it back")
	}

	r.yes("merge_branch", name, "merge a branch", true)
	path := func(choices ...string) map[string]any { return map[string]any{"path": "a.txt", "choices": choices} }
	text, err = r.call("resolve_conflict", path())
	r.refused(text, err, "needs 1 choice")
	text, err = r.call("resolve_conflict", path("mine"))
	r.refused(text, err, "isn't a choice")
	wait := r.answering(true, false, func(AgentAsk) { r.write("a.txt", "<<<<<<< HEAD\nx\n=======\ny\n>>>>>>> side\n") })
	text, err = r.call("resolve_conflict", path("ours"))
	wait()
	r.refused(text, err, "changed since")
	r.yes("resolve_conflict", path("flipped"), "resolve conflicts", true)
	if r.read("a.txt") != "y\nx\n" {
		t.Errorf("%q", r.read("a.txt"))
	}
	r.yes("finish_merge", nil, "finish a merge", true)
	if n := r.git("rev-list", "--count", "HEAD"); n != "4" {
		t.Errorf("%s commits", n)
	}
	if text, _ := r.call("timeline", nil); !strings.Contains(text, "Finished a merge  (by Robot)") {
		t.Error(text)
	}
	text, err = r.call("merge_branch", name)
	r.refused(text, err, "already here")
}

func TestAgentRebases(t *testing.T) {
	r := newAgentRig(t)
	r.allow("ask")
	r.fork()
	r.yes("rebase_branch", map[string]any{"name": "side"}, "rebase a branch", true)
	text, err := r.call("conflicts", nil)
	if err != nil || !strings.Contains(text, "ours is the branch it is moving onto, theirs is main") {
		t.Errorf("%q %v", text, err)
	}
	// The app settles it by editing the file.
	r.write("a.txt", "both\n")
	r.yes("resolve_conflict", map[string]any{"path": "a.txt"}, "resolve conflicts", true)
	r.yes("finish_merge", nil, "finish a rebase", true)
	if r.read("a.txt") != "both\n" || r.git("log", "--format=%s") != "Main\nSide\nFirst" {
		t.Error(r.git("log", "--format=%s"))
	}

	origin := t.TempDir()
	r.git("init", "-q", "--bare", origin)
	r.git("remote", "add", "origin", origin)
	r.git("push", "-qu", "origin", "main")
	r.git("switch", "-q", "side")
	r.save("c.txt", "c\n", "More")
	r.git("switch", "-q", "main")
	text, err = r.call("rebase_branch", map[string]any{"name": "side"})
	r.refused(text, err, "already pushed")
}

func TestAgentCleansUp(t *testing.T) {
	r := newAgentRig(t)
	r.allow("ask")
	b := r.save("b.txt", "b\n", "Add b")
	r.git("branch", "other", "HEAD~1")
	r.yes("copy_commit", map[string]any{"commit": b, "branch": "other"}, "copy a commit", true)
	if r.git("log", "-1", "--format=%s", "other") != "Add b" || r.git("branch", "--show-current") != "main" {
		t.Error("it wasn't copied there")
	}
	r.yes("revert_commit", map[string]any{"commit": b}, "revert a commit", true)
	if _, err := os.Stat(filepath.Join(r.dir, "b.txt")); err == nil {
		t.Error("it wasn't reverted")
	}
	r.yes("copy_commit", map[string]any{"commit": b}, "copy a commit", true)
	if r.read("b.txt") != "b\n" {
		t.Error("it wasn't copied here")
	}

	text, err := r.call("stash", nil)
	r.refused(text, err, "no changes")
	r.write("a.txt", "stashed\n")
	r.write("new.txt", "new\n")
	r.yes("stash", map[string]any{"message": "Later"}, "stash your changes", true)
	if r.git("status", "--porcelain") != "" {
		t.Error("changes are still there")
	}
	text, err = r.call("stashes", nil)
	if err != nil || !strings.Contains(text, "Later") || !strings.Contains(text, "new.txt") {
		t.Fatalf("%q %v", text, err)
	}
	id := map[string]any{"stash": strings.Fields(text)[0]}
	r.save("a.txt", "other\n", "Other")
	if text := r.yes("restore_stash", id, "restore a stash", true); !strings.Contains(text, "conflict") {
		t.Error(text)
	}
	text, err = r.call("conflicts", nil)
	if err != nil || !strings.Contains(text, "theirs is the stash") {
		t.Errorf("%q %v", text, err)
	}
	text, err = r.call("stop_merge", nil)
	r.refused(text, err, "came from a stash")
	r.yes("resolve_conflict", map[string]any{"path": "a.txt", "choices": []string{"theirs"}}, "resolve conflicts", true)
	if r.read("a.txt") != "stashed\n" {
		t.Error(r.read("a.txt"))
	}
}

func TestAgentTidies(t *testing.T) {
	r := newAgentRig(t)
	r.allow("ask")
	b, c, d := r.save("b.txt", "1\n", "Add b"), r.save("c.txt", "c\n", "Add c"), r.save("b.txt", "2\n", "Fix b")
	text, err := r.call("unpushed_commits", nil)
	if err != nil || strings.Index(text, b) > strings.Index(text, d) {
		t.Fatalf("%q %v", text, err)
	}
	group := func(summary string, commits ...string) map[string]any {
		return map[string]any{"commits": commits, "summary": summary}
	}
	result := func(groups ...map[string]any) map[string]any { return map[string]any{"result": groups} }
	text, err = r.call("tidy_commits", result(group("", b)))
	r.refused(text, err, "changed since")
	text, err = r.call("tidy_commits", result(group("", d), group("", b), group("", c)))
	r.refused(text, err, "doesn't fit there")

	tree := r.git("rev-parse", "HEAD^{tree}")
	wait := r.answering(true, false, func(a AgentAsk) {
		if !slices.Equal(a.Items, []string{"“Add c”", "“Add and fix b”, from “Add b” and “Fix b”"}) {
			t.Errorf("the user saw %q", a.Items)
		}
	})
	if _, err = r.call("tidy_commits", result(group("", c), group("Add and fix b", b, d))); err != nil {
		t.Fatal(err)
	}
	wait()
	if got := r.git("log", "--format=%s"); got != "Add and fix b\nAdd c\nFirst" || r.git("rev-parse", "HEAD^{tree}") != tree {
		t.Error(got)
	}
}

func TestAgentDuringASearch(t *testing.T) {
	r := newAgentRig(t)
	r.allow("ask")
	r.fork()
	r.git("bisect", "start", "HEAD", "HEAD~1")
	text, err := r.call("status", nil)
	if err != nil || !strings.Contains(text, "looking for the commit that broke something") || !strings.Contains(text, "It found ") {
		t.Errorf("%q %v", text, err)
	}
	for tool, args := range map[string]map[string]any{"merge_branch": {"name": "side"}, "stop_merge": nil, "finish_merge": nil} {
		text, err := r.call(tool, args)
		r.refused(text, err, "finish that in Slipstream first")
	}
}
