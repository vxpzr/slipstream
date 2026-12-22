package main

import (
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/vxpzr/slipstream/internal/agent"
)

type agentRig struct {
	*testing.T
	s   *AgentService
	dir string
}

func newAgentRig(t *testing.T) *agentRig {
	t.Setenv("SLIPSTREAM_CONFIG_DIR", t.TempDir())
	settings := NewSettingsService()
	repos := NewRepoService("", func() bool { return false })
	rig := &agentRig{t, NewAgentService(repos, &PullService{repos: repos}, settings), filepath.Join(t.TempDir(), "shop")}
	os.Mkdir(rig.dir, 0o755)
	rig.git("init", "-q", "-b", "main")
	rig.git("config", "user.name", "Test")
	rig.git("config", "user.email", "t@example.com")
	rig.git("config", "commit.gpgsign", "false")
	rig.write("a.txt", "one\n")
	rig.git("add", ".")
	rig.git("commit", "-qm", "First")
	if _, err := repos.OpenRepo(t.Context(), rig.dir); err != nil {
		t.Fatal(err)
	}
	return rig
}

func (r *agentRig) git(args ...string) string {
	r.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = r.dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		r.Fatalf("git %v: %s", args, out)
	}
	return strings.TrimSpace(string(out))
}

func (r *agentRig) write(name, text string) {
	r.Helper()
	if err := os.WriteFile(filepath.Join(r.dir, name), []byte(text), 0o644); err != nil {
		r.Fatal(err)
	}
}

func (r *agentRig) allow(may string) {
	r.s.settings.mu.Lock()
	r.s.settings.current.Agents = may
	r.s.settings.mu.Unlock()
}

func (r *agentRig) call(tool string, args map[string]any) (string, error) {
	if args == nil {
		args = map[string]any{}
	}
	if _, ok := args["repository"]; !ok && tool != "list_repositories" {
		args["repository"] = "shop"
	}
	raw, _ := json.Marshal(args)
	return r.s.handle(r.Context(), agent.Request{Client: "Robot", Tool: tool, Arguments: raw})
}

// answering replies to the next question, once see has looked at it.
func (r *agentRig) answering(allow, always bool, see func(AgentAsk)) (wait func()) {
	done := make(chan bool)
	go func() {
		defer close(done)
		for range 400 {
			if asks := r.s.State().Asks; len(asks) > 0 {
				if see != nil {
					see(asks[0])
				}
				r.s.Answer(asks[0].ID, allow, always)
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
		r.Error("the user was never asked")
	}()
	return func() { <-done }
}

func (r *agentRig) refused(text string, err error, want string) {
	r.Helper()
	if err == nil || !strings.Contains(err.Error(), want) {
		r.Errorf("wanted an error about %q, got %q %v", want, text, err)
	}
}

func TestEveryToolIsThere(t *testing.T) {
	for _, tool := range agent.Tools {
		if agentTools[tool.Name] == nil {
			t.Errorf("%s does nothing", tool.Name)
		}
	}
	if len(agentTools) != len(agent.Tools) {
		t.Errorf("%d tools, but %d are listed", len(agentTools), len(agent.Tools))
	}
}

func TestAgentLooks(t *testing.T) {
	r := newAgentRig(t)
	text, err := r.call("status", nil)
	r.refused(text, err, "turned off")
	r.allow("read")
	r.write("a.txt", "two\n")
	head := r.git("rev-parse", "HEAD")
	for tool, want := range map[string]string{
		"list_repositories": "shop", "status": "modified a.txt", "diff": "+two", "log": "First",
		"branches": "main  (current)", "timeline": "", "line_history": "not committed yet", "show_commit": "+one",
	} {
		args := map[string]any{}
		switch tool {
		case "line_history":
			args["path"] = "a.txt"
		case "show_commit":
			args["commit"] = head
		}
		if text, err := r.call(tool, args); err != nil || !strings.Contains(text, want) {
			t.Errorf("%s gave %q %v", tool, text, err)
		}
	}
	text, err = r.call("line_history", map[string]any{"path": "../../secret"})
	r.refused(text, err, "inside the repository")
	text, err = r.call("status", map[string]any{"repository": filepath.Dir(r.dir)})
	r.refused(text, err, "isn't in Slipstream's list")
	if _, err := r.call("status", map[string]any{"repository": filepath.Join(r.dir, "sub", "folder")}); err != nil {
		t.Errorf("a folder inside it: %v", err)
	}
	text, err = r.call("status", map[string]any{"force": true})
	r.refused(text, err, "arguments")
	text, err = r.call("commit", map[string]any{"files": []string{"a.txt"}, "summary": "Hi"})
	r.refused(text, err, "only lets AI apps look")
	if r.git("rev-parse", "HEAD") != head {
		t.Error("it changed something")
	}
}

func TestAgentCommits(t *testing.T) {
	r := newAgentRig(t)
	r.allow("ask")
	r.write("a.txt", "two\n")
	r.write("b.txt", "new\n")
	first := r.git("rev-parse", "HEAD")
	args := func(files ...string) map[string]any {
		return map[string]any{"files": files, "summary": "Second", "description": "Why"}
	}

	wait := r.answering(false, false, func(a AgentAsk) {
		if a.Client != "Robot" || a.Wants != "commit 1 file" || a.Text != "Second\n\nWhy" || !slices.Equal(a.Items, []string{"b.txt"}) || !a.Local {
			t.Errorf("the user saw %+v", a)
		}
	})
	text, err := r.call("commit", args("b.txt"))
	wait()
	r.refused(text, err, "said no")
	if r.git("diff", "--cached", "--name-only") != "" {
		t.Error("a refused commit was staged")
	}

	r.git("add", "a.txt")
	text, err = r.call("commit", args("b.txt"))
	r.refused(text, err, "already staged a.txt")
	r.git("reset", "-q")
	text, err = r.call("commit", args("gone.txt"))
	r.refused(text, err, "no changes")

	wait = r.answering(true, false, func(AgentAsk) { r.git("commit", "-q", "--allow-empty", "-m", "Meanwhile") })
	text, err = r.call("commit", args("b.txt"))
	wait()
	r.refused(text, err, "changed while")
	r.git("reset", "-q", "--soft", first)

	r.write("key.txt", "token = \"ghp_"+strings.Repeat("a1B2c3", 6)+"\"\n")
	wait = r.answering(true, false, nil)
	text, err = r.call("commit", args("key.txt"))
	wait()
	r.refused(text, err, "key.txt, line 1")
	if r.git("diff", "--cached", "--name-only") != "" || r.git("rev-parse", "HEAD") != first {
		t.Error("a secret was left staged or committed")
	}

	wait = r.answering(true, true, nil)
	if _, err := r.call("commit", args("b.txt")); err != nil {
		t.Fatal(err)
	}
	wait()
	if got := r.git("show", "--name-only", "--format=%B", "HEAD"); got != "Second\n\nWhy\n\n\nb.txt" && !strings.HasSuffix(got, "b.txt") {
		t.Errorf("committed %q", got)
	}
	steps, _ := r.s.repos.Timeline(t.Context(), r.repoPath())
	if len(steps) == 0 || steps[0].By != "Robot" {
		t.Fatalf("the timeline says %+v", steps)
	}
	// The user chose not to be asked again, so this goes straight through.
	if _, err := r.call("go_back", map[string]any{"step": steps[0].ID}); err != nil || r.git("rev-parse", "HEAD") != first {
		t.Errorf("going back: %v", err)
	}
	if _, err := r.call("create_branch", map[string]any{"name": "side"}); err != nil || r.git("branch", "--show-current") != "side" {
		t.Errorf("a new branch: %v", err)
	}
	if _, err := r.call("switch_branch", map[string]any{"name": "main"}); err != nil || r.git("branch", "--show-current") != "main" {
		t.Errorf("switching: %v", err)
	}
}

func (r *agentRig) repoPath() string { return r.s.repos.Recents()[0].Path }

func TestAgentPushAlwaysAsks(t *testing.T) {
	r := newAgentRig(t)
	r.allow("ask")
	text, err := r.call("push", nil)
	r.refused(text, err, "no remote")
	origin := t.TempDir()
	r.git("init", "-q", "--bare", origin)
	r.git("remote", "add", "origin", origin)
	r.git("push", "-qu", "origin", "main")
	text, err = r.call("push", nil)
	r.refused(text, err, "already pushed")
	for _, name := range []string{"Second", "Third"} {
		r.git("commit", "-q", "--allow-empty", "-m", name)
		wait := r.answering(true, true, func(a AgentAsk) {
			if a.Local || a.Wants != "push 1 commit" || !slices.Equal(a.Items, []string{name}) {
				t.Errorf("the user saw %+v", a)
			}
		})
		if _, err := r.call("push", nil); err != nil {
			t.Fatal(err)
		}
		wait()
	}
	if r.git("rev-parse", "HEAD") != r.git("ls-remote", "origin", "refs/heads/main")[:40] {
		t.Error("it wasn't pushed")
	}
}

func TestAgentAskEnds(t *testing.T) {
	r := newAgentRig(t)
	r.allow("ask")
	r.write("b.txt", "new\n")
	raw := json.RawMessage(`{"repository":"shop","files":["b.txt"],"summary":"Hi"}`)
	ctx, cancel := context.WithTimeout(t.Context(), 1500*time.Millisecond)
	defer cancel()
	text, err := r.s.handle(ctx, agent.Request{Client: "Robot", Tool: "commit", Arguments: raw})
	r.refused(text, err, "cancelled")
	if asks := r.s.State().Asks; len(asks) != 0 {
		t.Errorf("still asking %+v", asks)
	}
	// Turning AI apps off answers no to whatever is being asked.
	result := make(chan error, 1)
	go func() {
		_, err := r.call("commit", map[string]any{"files": []string{"b.txt"}, "summary": "Hi"})
		result <- err
	}()
	for range 300 {
		if len(r.s.State().Asks) > 0 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	next := r.s.settings.Get()
	next.Agents = "off"
	if err := r.s.settings.Save(next); err != nil {
		t.Fatal(err)
	}
	if err := <-result; err != errRefused {
		t.Errorf("got %v", err)
	}
}

func TestConnectorsClose(t *testing.T) {
	dir := t.TempDir()
	os.WriteFile(filepath.Join(dir, appFile), nil, 0o644)
	closeConnectors(dir)
	if exists(filepath.Join(dir, closingFile)) {
		t.Error("left its sign behind")
	}
}
