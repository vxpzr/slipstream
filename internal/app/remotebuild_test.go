package app

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/vxpzr/slipstream/internal/build"
	"github.com/vxpzr/slipstream/internal/git"
	"github.com/vxpzr/slipstream/internal/github"
	"github.com/vxpzr/slipstream/internal/pair"
)

// wire is a connection to a paired computer that stays inside the test.
type wire struct {
	other  pair.Peer // as this side sees it
	self   string
	to     *ReleaseService
	queue  chan func()
	mu     sync.Mutex
	cut    bool
	gone   bool // unpaired
	change func(what string, body []byte) []byte
}

func (w *wire) peers() []pair.Peer {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.gone {
		return nil
	}
	p := w.other
	p.Online = !w.cut
	return []pair.Peer{p}
}

func (w *wire) send(id, what string, body any) error {
	data, _ := json.Marshal(body)
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.cut || id != w.other.ID {
		return pair.ErrGone
	}
	if w.change != nil {
		data = w.change(what, data)
	}
	w.queue <- func() { w.to.heard(pair.Peer{ID: w.self, Name: "Desk", System: "windows"}, what, data) }
	return nil
}

type farRig struct {
	*buildRig
	mac    *ReleaseService
	pc     *wire // from the PC to the Mac
	back   *wire
	guests chan GuestState
	system string
}

// newFarRig has a PC, which is the build rig, and a Mac that gets the code from a folder.
func newFarRig(t *testing.T, commands ...string) *farRig {
	b := newBuildRig(t, "echo here")
	f := &farRig{buildRig: b, guests: make(chan GuestState, 1000), system: "mac"}
	web := t.TempDir()
	was := git.GitHubURL
	git.GitHubURL = filepath.ToSlash(web) + "/"
	t.Cleanup(func() { git.GitHubURL = was })
	b.git("init", "-q", "--bare", filepath.Join(web, "o", "r"))
	b.git("remote", "add", "web", filepath.Join(web, "o", "r"))
	f.commands(commands...)

	f.mac = &ReleaseService{here: "mac", jobs: map[string]*buildJob{}, emit: func(name string, data any) {
		if g, ok := data.(GuestState); ok {
			f.guests <- g
		}
	}}
	f.b().here = "windows"
	f.pc = &wire{other: pair.Peer{ID: "the-mac", Name: "Studio", System: "mac"}, self: "the-pc", to: f.mac, queue: make(chan func(), 10000)}
	f.back = &wire{other: pair.Peer{ID: "the-pc", Name: "Desk", System: "windows"}, self: "the-mac", to: b.s, queue: make(chan func(), 10000)}
	b.s.others, f.mac.others = f.pc, f.back
	for _, w := range []*wire{f.pc, f.back} {
		go func() {
			for do := range w.queue {
				do()
			}
		}()
	}
	t.Cleanup(func() { f.mac.ServiceShutdown() })
	return f
}

func (f *farRig) b() *ReleaseService { return f.buildRig.s }

func (f *farRig) commands(commands ...string) {
	recipe := build.Recipe{Build: commands, Files: map[string]string{"out.txt": "App.txt"}}
	data, _ := json.Marshal(map[string]build.Recipe{"windows": recipe, "mac": recipe})
	f.write(".slipstream/release.json", string(data))
	f.git("add", ".slipstream")
	f.git("commit", "-qm", "Release file")
	f.git("push", "-q", "web", "HEAD:refs/heads/main")
	f.release()
}

func (f *farRig) start() {
	f.Helper()
	if err := f.b().Build(f.Context(), f.path, f.repo, 3, "mac", ""); err != nil {
		f.Fatal(err)
	}
}

func (f *farRig) ends(want string) BuildState {
	f.Helper()
	select {
	case state := <-f.done:
		<-f.b().jobs["mac"].done
		if state.State != want {
			f.Fatalf("%+v", state)
		}
		return state
	case <-time.After(20 * time.Second):
		f.Fatal("it never ended")
		return BuildState{}
	}
}

func (f *farRig) guest(ok func(GuestState) bool) GuestState {
	f.Helper()
	late := time.After(20 * time.Second)
	for {
		select {
		case g := <-f.guests:
			if ok(g) {
				return g
			}
		case <-late:
			f.Fatal("the Mac never got there")
		}
	}
}

func asks(g GuestState) bool { return g.Asking }

func TestFarBuild(t *testing.T) {
	big := onWindows("(for /L %i in (1,1,60000) do @echo slipstream)> out.txt", "yes slipstream | head -n 60000 > out.txt")
	f := newFarRig(t, "echo hello", big)
	if plan := f.plan(); len(plan.Systems) != 2 || plan.Systems[1].Computer != "Studio" || !plan.Systems[1].Online || plan.Systems[1].Here {
		t.Fatalf("%+v", plan)
	}
	f.start()
	g := f.guest(asks)
	if g.Computer != "Desk" || g.Repo != "o/r" || strings.Join(g.Commands, "|") != "echo hello|"+big {
		t.Errorf("%+v", g)
	}
	if len(f.output) != 0 {
		t.Error("something ran before anybody said yes")
	}
	f.mac.AnswerGuest("another", true)
	f.mac.AnswerGuest(g.ID, true)
	state := f.ends("passed")
	if len(state.Steps) != 5 || state.Steps[4].Name != lastStep || state.Steps[3].State != "passed" {
		t.Errorf("%+v", state)
	}
	if len(f.sent) != 1 || !strings.HasPrefix(f.sent[0], "App.txt=slipstream") || strings.Count(f.sent[0], "slipstream") != 60000 {
		t.Error("the file isn't whole:", len(f.sent))
	}
	if !strings.Contains(strings.Join(f.output, " "), "hello") {
		t.Error(f.output)
	}
	f.guest(func(g GuestState) bool { return g.State == "passed" })
	if left, _ := os.ReadDir(buildsFolder()); len(left) != 0 {
		t.Error("left behind:", left)
	}

	// The same again needs no question. Other commands do.
	f.start()
	f.ends("passed")
	for len(f.guests) > 0 {
		if g := <-f.guests; g.Asking {
			t.Error("it asked again")
		}
	}
	f.commands("echo different> out.txt")
	f.start()
	g = f.guest(asks)
	f.mac.AnswerGuest(g.ID, false)
	if state := f.ends("failed"); !strings.Contains(state.Error, "said no") {
		t.Error(state.Error)
	}
	// Unpairing takes the permission back.
	if err := forgetAllowed("the-pc"); err != nil || len(allowedBuilds()) != 0 {
		t.Error(allowedBuilds(), err)
	}
}

func TestFarBuildStops(t *testing.T) {
	wait := onWindows("ping -n 60 127.0.0.1", "sleep 60")
	f := newFarRig(t, "echo x> out.txt", wait)
	running := func(g GuestState) bool { return g.Step == wait }
	f.start()
	f.mac.AnswerGuest(f.guest(asks).ID, true)
	f.guest(running)
	f.b().StopBuild("mac")
	f.ends("stopped")
	f.guest(func(g GuestState) bool { return g.State == "stopped" })

	f.start()
	g := f.guest(running)
	if err := f.b().Publish(f.Context(), f.repo, github.Release{ID: 3}); err == nil || !strings.Contains(err.Error(), "Wait until") {
		t.Error(err)
	}
	f.mac.StopGuest(g.ID)
	if state := f.ends("failed"); !strings.Contains(state.Error, "stopped on Studio") {
		t.Error(state.Error)
	}
	<-f.mac.guest.done

	// Pulling the plug.
	f.start()
	f.guest(running)
	for _, w := range []*wire{f.pc, f.back} {
		w.mu.Lock()
		w.cut = true
		w.mu.Unlock()
	}
	f.b().gone("the-mac")
	f.mac.gone("the-pc")
	if state := f.ends("failed"); !strings.Contains(state.Error, "connection to Studio was lost") {
		t.Error(state.Error)
	}
	select {
	case <-f.mac.guest.done:
	case <-time.After(5 * time.Second):
		t.Error("the Mac goes on for nobody")
	}
	if err := f.b().Build(f.Context(), f.path, f.repo, 3, "mac", ""); err == nil || !strings.Contains(err.Error(), "No paired computer") {
		t.Error(err)
	}
}

// What a paired computer could try if somebody else had taken it over.
func TestFarBuildRefuses(t *testing.T) {
	f := newFarRig(t, "echo x> out.txt")
	good := wantBuild{ID: "1", Repo: f.repo, Commit: f.commit, Tag: "v1.2.0", System: "mac", Key: ""}
	only := f.git("rev-parse", "HEAD")
	f.git("commit", "-q", "--allow-empty", "-m", "Only here")
	unknown := f.git("rev-parse", "HEAD")
	f.git("push", "-q", "web", "HEAD:refs/pull/1/head") // like one from a fork
	f.git("reset", "-q", "--hard", only)
	for name, c := range map[string]struct {
		change func(*wantBuild)
		want   string
	}{
		"version that is a command": {func(w *wantBuild) { w.Tag = "v1&calc" }, "can't build that"},
		"version from a shell":      {func(w *wantBuild) { w.Tag = "$(id)" }, "can't build that"},
		"branch":                    {func(w *wantBuild) { w.Commit = "main" }, "can't build that"},
		"system":                    {func(w *wantBuild) { w.System = "windows" }, "can't build that"},
		"another place":             {func(w *wantBuild) { w.Repo.Owner = "../../x" }, "isn't a repository"},
		"dots":                      {func(w *wantBuild) { w.Repo.Name = ".." }, "isn't a repository"},
		"fork":                      {func(w *wantBuild) { w.Commit = unknown }, "isn't on any branch"},
		"other commands":            {func(w *wantBuild) { w.Key = "made up" }, "don't see the same commands"},
	} {
		want := good
		c.change(&want)
		got := make(chan string, 10)
		f.back.mu.Lock()
		f.back.change = func(what string, body []byte) []byte {
			var news buildNews
			json.Unmarshal(body, &news)
			if news.State != nil && news.State.State == "failed" {
				got <- news.State.Error
			}
			return body
		}
		f.back.mu.Unlock()
		f.mac.welcome(pair.Peer{ID: "the-pc", Name: "Desk"}, want)
		select {
		case text := <-got:
			if !strings.Contains(text, c.want) {
				t.Errorf("%s: %s", name, text)
			}
		case <-time.After(10 * time.Second):
			t.Fatal(name, "was not refused")
		}
		if f.mac.guest != nil {
			<-f.mac.guest.done
		}
	}
	for len(f.guests) > 0 {
		if g := <-f.guests; g.Asking {
			t.Error("it even asked")
		}
	}

	// And the other way: files that nobody asked for, or that aren't what they should be.
	for name, c := range map[string]struct {
		change func(*buildNews)
		want   string
	}{
		"name":     {func(n *buildNews) { n.File.Name = "../evil.exe" }, "isn't part of this release"},
		"extra":    {func(n *buildNews) { n.File.Name = "Other.txt" }, "isn't part of this release"},
		"checksum": {func(n *buildNews) { n.File.SHA256 = strings.Repeat("0", 64) }, "damaged"},
		"longer":   {func(n *buildNews) { n.File.Size = 1 }, "longer than"},
		"missing":  {func(n *buildNews) { n.File = nil }, "didn't send App.txt"},
	} {
		f.back.mu.Lock()
		f.back.change = func(what string, body []byte) []byte {
			var news buildNews
			json.Unmarshal(body, &news)
			if news.File != nil {
				c.change(&news)
				body, _ = json.Marshal(news)
			}
			return body
		}
		f.back.mu.Unlock()
		if err := saveConfig(allowedFile, map[string]string{"o/r@the-pc": f.key()}); err != nil {
			t.Fatal(err)
		}
		f.start()
		if state := f.ends("failed"); !strings.Contains(state.Error, c.want) || len(f.sent) != 0 {
			t.Errorf("%s: %+v", name, state)
		}
		<-f.mac.guest.done
	}
}

func (f *farRig) key() string {
	r, _ := f.b().repos.repo(f.path)
	found, err := recipes(context.Background(), r, f.repo, f.commit)
	if err != nil {
		f.Fatal(err)
	}
	return found["mac"].Key()
}

// The other computer picks its own names for builds. Using one twice must not turn a yes
// for what the user saw into a yes for something else.
func TestFarBuildSwap(t *testing.T) {
	f := newFarRig(t, "echo x> out.txt")
	want := wantBuild{ID: "same", Repo: f.repo, Commit: f.commit, Tag: "v1.2.0", System: "mac", Key: f.key()}
	from := pair.Peer{ID: "the-pc", Name: "Desk"}
	f.mac.welcome(from, want)
	seen := f.guest(asks)
	body, _ := json.Marshal(buildNews{ID: "same"})
	f.mac.heard(from, "stop", body)
	<-f.mac.guest.done
	for len(f.guests) > 0 {
		<-f.guests
	}
	f.mac.welcome(from, want)
	f.guest(asks)
	f.mac.AnswerGuest(seen.ID, true)
	select {
	case <-f.mac.guest.done:
		t.Error("an old answer counted")
	case <-time.After(300 * time.Millisecond):
	}
	if len(allowedBuilds()) != 0 {
		t.Error(allowedBuilds())
	}
}

// Somebody can say yes at the moment that the other computer is unpaired.
func TestFarBuildUnpaired(t *testing.T) {
	f := newFarRig(t, "echo x> out.txt")
	f.start()
	g := f.guest(asks)
	f.back.mu.Lock()
	f.back.gone = true
	f.back.mu.Unlock()
	f.mac.AnswerGuest(g.ID, true)
	<-f.mac.guest.done
	if len(allowedBuilds()) != 0 {
		t.Error("allowed for a computer that isn't paired:", allowedBuilds())
	}
}
