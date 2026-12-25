package app

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/vxpzr/slipstream/internal/build"
	"github.com/vxpzr/slipstream/internal/git"
	"github.com/vxpzr/slipstream/internal/github"
)

type buildRig struct {
	*agentRig
	s      *ReleaseService
	path   string
	commit string
	repo   git.Slug

	mu     sync.Mutex
	draft  map[string]any
	files  []map[string]any
	sent   []string
	refuse bool // uploads
	// actions answers for GitHub Actions.
	actions func(http.ResponseWriter, *http.Request)
	output  []string
	done    chan BuildState
}

func newBuildRig(t *testing.T, commands ...string) *buildRig {
	b := &buildRig{agentRig: newAgentRig(t), repo: git.Slug{Owner: "o", Name: "r"}, done: make(chan BuildState, 1)}
	b.path = b.agentRig.s.repos.Recents()[0].Path
	os.Mkdir(filepath.Join(b.dir, ".slipstream"), 0o755)
	b.recipe(commands...)
	b.write("secret.txt", "only on this computer")
	b.git("remote", "add", "origin", "https://github.com/o/r")
	b.release()
	srv := httptest.NewServer(http.HandlerFunc(b.serve))
	t.Cleanup(srv.Close)
	client := github.New(&heldSignIn{&github.Credentials{AccessToken: "made-up"}})
	client.APIURL, client.UploadURL = srv.URL, srv.URL
	b.s = &ReleaseService{repos: b.agentRig.s.repos, github: client, jobs: map[string]*buildJob{}, emit: func(name string, data any) {
		b.mu.Lock()
		defer b.mu.Unlock()
		switch d := data.(type) {
		case BuildOutput:
			b.output = append(b.output, d.Lines...)
		case BuildState:
			if d.State != "running" {
				b.done <- d
			}
		}
	}}
	t.Cleanup(func() { b.s.ServiceShutdown() })
	return b
}

func (b *buildRig) recipe(commands ...string) {
	data, _ := json.Marshal(map[string]build.Recipe{build.Here(): {Build: commands, Files: map[string]string{"out.txt": "App-{version}.txt"}}})
	b.write(".slipstream/release.json", string(data))
	b.git("add", ".slipstream")
	b.git("commit", "-qm", "Release file")
}

// release pushes what there is, and makes the draft be about it.
func (b *buildRig) release() {
	b.commit = b.git("rev-parse", "HEAD")
	b.git("update-ref", "refs/remotes/origin/main", b.commit)
	b.mu.Lock()
	defer b.mu.Unlock()
	b.draft = map[string]any{"id": 3, "tag_name": "v1.2.0", "draft": true, "target_commitish": b.commit}
}

func (b *buildRig) serve(w http.ResponseWriter, r *http.Request) {
	data, _ := io.ReadAll(r.Body) // before the lock, because sending it reports how far it is
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.actions != nil && (strings.Contains(r.URL.Path, "/actions/") || strings.Contains(r.URL.Path, "/commits/")) {
		b.actions(w, r)
		return
	}
	switch r.Method {
	case "POST":
		if b.refuse {
			w.WriteHeader(500)
			return
		}
		name := r.URL.Query().Get("name")
		b.sent = append(b.sent, name+"="+strings.TrimSpace(string(data)))
		b.files = append(b.files, map[string]any{"id": len(b.sent), "name": name, "state": "uploaded"})
		w.WriteHeader(201)
		fmt.Fprintf(w, `{"id":%d,"size":%d}`, len(b.sent), len(data))
	case "DELETE":
		b.files = nil
		w.WriteHeader(204)
	default:
		b.draft["assets"] = b.files
		json.NewEncoder(w).Encode(b.draft)
	}
}

func (b *buildRig) plan() *BuildPlan {
	b.Helper()
	plan, err := b.s.Plan(b.Context(), b.path, b.repo, b.commit)
	if err != nil {
		b.Fatal(err)
	}
	return plan
}

func (b *buildRig) build(key string) error {
	return b.s.Build(b.Context(), b.path, b.repo, 3, b.s.system(), key)
}

func (b *buildRig) wait(want string) BuildState {
	b.Helper()
	select {
	case state := <-b.done:
		<-b.s.jobs[b.s.system()].done
		if state.State != want {
			b.Fatalf("%+v", state)
		}
		return state
	case <-time.After(20 * time.Second):
		b.Fatal("it never ended")
		return BuildState{}
	}
}

func onWindows(windows, other string) string {
	if runtime.GOOS == "windows" {
		return windows
	}
	return other
}

func TestReleaseBuild(t *testing.T) {
	b := newBuildRig(t, onWindows("dir /b", "ls"), onWindows("echo %SLIPSTREAM_VERSION%> out.txt", "echo $SLIPSTREAM_VERSION > out.txt"))
	plan := b.plan()
	if plan.Allowed || plan.Missing || plan.Problem != "" || len(plan.Systems) != 1 || !plan.Systems[0].Here || plan.Newest != nil {
		t.Fatalf("%+v", plan)
	}
	if err := b.build("something else"); err == nil || !strings.Contains(err.Error(), "have changed") {
		t.Error(err)
	}
	if b.plan().Allowed {
		t.Error("allowed without a yes")
	}
	if err := b.build(plan.Key); err != nil {
		t.Fatal(err)
	}
	b.wait("passed")
	if got := strings.Join(b.sent, " "); got != "App-1.2.0.txt=1.2.0" {
		t.Error(got)
	}
	if out := strings.Join(b.output, " "); !strings.Contains(out, "a.txt") || strings.Contains(out, "secret.txt") {
		t.Error("not a fresh copy:", out)
	}
	if left, _ := os.ReadDir(buildsFolder()); len(left) != 0 {
		t.Error("left behind:", left)
	}
	if !b.plan().Allowed {
		t.Error("it asks again")
	}
	// Building again takes the place of the old file.
	if err := b.build(plan.Key); err != nil {
		t.Fatal(err)
	}
	b.wait("passed")
	if len(b.files) != 1 || len(b.sent) != 2 {
		t.Error(b.files, b.sent)
	}
	// Other commands need another yes.
	b.recipe("echo other")
	b.release()
	if b.plan().Allowed {
		t.Error("changed commands are still allowed")
	}
	if err := b.build(plan.Key); err == nil {
		t.Error("ran commands that nobody saw")
	}
}

func TestReleaseBuildFails(t *testing.T) {
	b := newBuildRig(t, "exit 4")
	if err := b.build(b.plan().Key); err != nil {
		t.Fatal(err)
	}
	if state := b.wait("failed"); !strings.Contains(state.Error, "code 4") || state.Ready || state.Steps[1].State != "failed" || state.Steps[2].State != "skipped" {
		t.Errorf("%+v", state)
	}
	b.recipe(onWindows("ping -n 60 127.0.0.1", "sleep 60"))
	b.release()
	if err := b.build(b.plan().Key); err != nil {
		t.Fatal(err)
	}
	if err := b.build(b.plan().Key); err == nil || !strings.Contains(err.Error(), "still being built") {
		t.Error(err)
	}
	for what, err := range map[string]error{"publish": b.s.Publish(t.Context(), b.repo, github.Release{ID: 3}), "delete": b.s.DeleteDraft(t.Context(), b.repo, 3)} {
		if err == nil || !strings.Contains(err.Error(), "Wait until") {
			t.Error(what, err)
		}
	}
	b.s.StopBuild(b.s.system())
	b.wait("stopped")

	// What is built already isn't built again only because it couldn't be sent.
	b.recipe("echo x> out.txt")
	b.release()
	b.refuse = true
	key := b.plan().Key
	if err := b.build(key); err != nil {
		t.Fatal(err)
	}
	if state := b.wait("failed"); !state.Ready {
		t.Errorf("%+v", state)
	}
	b.refuse, b.output = false, nil
	if err := b.build(key); err != nil {
		t.Fatal(err)
	}
	b.wait("passed")
	if len(b.sent) != 1 || strings.Join(b.output, "|") != "Sending App-1.2.0.txt" {
		t.Error(b.sent, b.output)
	}
}

func TestReleaseBuildRefuses(t *testing.T) {
	b := newBuildRig(t, onWindows("ping -n 2 127.0.0.1", "sleep 1"), "echo x> out.txt")
	key := b.plan().Key
	if err := b.build(key); err != nil {
		t.Fatal(err)
	}
	b.mu.Lock()
	b.draft["target_commitish"] = strings.Repeat("a", 40)
	b.mu.Unlock()
	if state := b.wait("failed"); !strings.Contains(state.Error, "changed while") || len(b.sent) != 0 {
		t.Errorf("%+v", state)
	}
	if err := b.build(key); err == nil || !strings.Contains(err.Error(), "doesn't have that commit") {
		t.Error(err)
	}
	// A commit that is only here isn't in the repository on GitHub.
	b.write("a.txt", "mine")
	b.git("commit", "-qam", "Not pushed")
	b.commit = b.git("rev-parse", "HEAD")
	if plan := b.plan(); !strings.Contains(plan.Problem, "doesn't have that commit") {
		t.Errorf("%+v", plan)
	}
	b.commit = "main"
	if plan := b.plan(); !strings.Contains(plan.Problem, "can move") {
		t.Errorf("%+v", plan)
	}
	b.draft["draft"] = false
	if err := b.build(key); err == nil || !strings.Contains(err.Error(), "already published") {
		t.Error(err)
	}
}

func TestWriteRecipe(t *testing.T) {
	b := newBuildRig(t, "echo mine")
	if _, err := b.s.WriteRecipe(b.path); err != nil {
		t.Fatal(err)
	}
	if b.git("status", "--porcelain", ".slipstream") != "" {
		t.Error("it wrote over the user's own file")
	}
	b.git("rm", "-q", "-r", ".slipstream")
	b.git("config", "branch.main.remote", "origin")
	b.git("config", "branch.main.merge", "refs/heads/main")
	b.git("commit", "-qm", "None")
	old := b.commit
	b.release()
	if plan := b.plan(); !plan.Missing || plan.Written {
		t.Errorf("%+v", plan)
	}
	if name, err := b.s.WriteRecipe(b.path); err != nil || !b.plan().Written {
		t.Error(name, err)
	}
	newest := b.commit
	b.commit = old
	if plan := b.plan(); plan.Newest == nil || plan.Newest.Commit != newest {
		t.Errorf("%+v", plan)
	}
}

// Somebody who allows a clean test has to know if it can use the network.
func TestCleanNetworkIsShown(t *testing.T) {
	for _, network := range []bool{true, false} {
		b := newBuildRig(t, "echo x")
		b.s.here = "windows"
		recipe := build.Recipe{Build: []string{"echo x> out.txt"}, Files: map[string]string{"out.txt": "App.txt"}, CleanTest: []string{"dir"}, CleanNetwork: network}
		data, _ := json.Marshal(map[string]build.Recipe{"windows": recipe})
		b.write(".slipstream/release.json", string(data))
		b.git("add", ".slipstream")
		b.git("commit", "-qm", "Clean")
		b.release()
		if plan := b.plan(); len(plan.Systems) != 1 || len(plan.Systems[0].Clean) != 1 || plan.Systems[0].Network != network {
			t.Errorf("%+v", plan)
		}

		f := newFarRig(t, "echo x")
		f.mac.here, f.pc.other.System = "windows", "windows"
		f.b().here = "mac"
		f.write(".slipstream/release.json", string(data))
		f.git("add", ".slipstream")
		f.git("commit", "-qm", "Clean")
		f.git("push", "-q", "web", "HEAD:refs/heads/main")
		f.release()
		if err := f.b().Build(f.Context(), f.path, f.repo, 3, "windows", ""); err != nil {
			t.Fatal(err)
		}
		if g := f.guest(asks); len(g.Clean) != 1 || g.Network != network {
			t.Errorf("%+v", g)
		}
	}
}

type pretendSandbox struct{ shown bool }

func (p *pretendSandbox) Show(show bool) { p.shown = show }
func (p *pretendSandbox) Close()         {}

func TestShowSandbox(t *testing.T) {
	var last BuildState
	job := &buildJob{state: func(state BuildState) { last = state }}
	s := &ReleaseService{jobs: map[string]*buildJob{build.Here(): job}}
	s.ShowSandbox(true) // there is none
	if last.Sandbox != "" {
		t.Error(last.Sandbox)
	}
	window := &pretendSandbox{}
	job.sandbox, job.Sandbox = window, "hidden"
	s.ShowSandbox(true)
	if !window.shown || last.Sandbox != "shown" {
		t.Error(window.shown, last.Sandbox)
	}
	s.ShowSandbox(false)
	if window.shown || last.Sandbox != "hidden" {
		t.Error(window.shown, last.Sandbox)
	}
}
