package app

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash"
	"io"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/vxpzr/slipstream/internal/build"
	"github.com/vxpzr/slipstream/internal/git"
	"github.com/vxpzr/slipstream/internal/pair"
)

// computers are the ones this computer is paired with.
type computers interface {
	peers() []pair.Peer
	send(id, what string, body any) error
}

// What computers say to each other about a build. Every message names the build, so that
// what is still on its way from an earlier one is left out.
type (
	wantBuild struct {
		ID     string   `json:"id"`
		Repo   git.Slug `json:"repo"`
		Commit string   `json:"commit"`
		Tag    string   `json:"tag"`
		System string   `json:"system"`
		Key    string   `json:"key"` // of the commands that the other computer should find
	}
	buildNews struct {
		ID     string       `json:"id"`
		State  *BuildState  `json:"state,omitempty"`
		Output *BuildOutput `json:"output,omitempty"`
		File   *madeFile    `json:"file,omitempty"`
		Part   []byte       `json:"part,omitempty"` // of the last file
	}
	madeFile struct {
		Name   string `json:"name"`
		Size   int64  `json:"size"`
		SHA256 string `json:"sha256"`
	}
)

const (
	filePart     = 512 << 10
	maxBuiltFile = 2 << 30
)

// helper finds a paired computer with a system, one that is connected if there is any.
func (s *ReleaseService) helper(system string) *pair.Peer {
	if s.others == nil {
		return nil
	}
	var found *pair.Peer
	for _, p := range s.others.peers() {
		if p.System == system && (found == nil || p.Online && !found.Online) {
			found = &p
		}
	}
	return found
}

// remoteBuild is this side of a build that a paired computer does.
type remoteBuild struct {
	id, peer string
	over     chan error // how it ended there
	end      sync.Once

	mu     sync.Mutex
	closed bool
	file   *os.File
	about  madeFile
	got    int64
	sum    hash.Hash
	hasGot map[string]bool
}

func randomID() string {
	raw := make([]byte, 16)
	rand.Read(raw)
	return hex.EncodeToString(raw)
}

func newRemoteBuild(peer string) *remoteBuild {
	return &remoteBuild{id: randomID(), peer: peer, over: make(chan error, 1), hasGot: map[string]bool{}}
}

func (r *remoteBuild) finish(err error) { r.end.Do(func() { r.over <- err }) }

// haveMade has a job's files made by a paired computer.
func (s *ReleaseService) haveMade(ctx context.Context, job *buildJob) error {
	r := job.remote
	s.tell(job, func() { job.Steps[0].State = "running" })
	err := s.others.send(r.peer, "build", wantBuild{r.id, job.repo, job.commit, job.Tag, job.System, job.key})
	if err == nil {
		select {
		case err = <-r.over:
		case <-ctx.Done():
			err = ctx.Err()
		}
		if err != nil { // it may still be going there, for example if a file was refused
			_ = s.others.send(r.peer, "stop", buildNews{ID: r.id})
		}
	}
	r.close() // nothing that comes later counts
	s.mu.Lock()
	job.remote = nil
	s.mu.Unlock()
	if errors.Is(err, pair.ErrGone) {
		return fmt.Errorf("The connection to %s was lost. Check that Slipstream is open there, then try again.", job.Computer)
	}
	if err != nil {
		return err
	}
	for _, name := range job.recipe.Names(job.version()) {
		job.files = append(job.files, filepath.Join(job.made(), name))
	}
	return nil
}

// heard is given everything that paired computers say, in order.
func (s *ReleaseService) heard(from pair.Peer, what string, body json.RawMessage) {
	switch what {
	case "build":
		var want wantBuild
		if json.Unmarshal(body, &want) == nil {
			s.welcome(from, want)
		}
	case "stop":
		var news buildNews
		s.mu.Lock()
		if json.Unmarshal(body, &news) == nil && s.guest != nil && s.guest.peer == from.ID && s.guest.id == news.ID {
			s.guest.cancel()
		}
		s.mu.Unlock()
	case "news":
		var news buildNews
		if json.Unmarshal(body, &news) != nil {
			return
		}
		s.mu.Lock()
		var job *buildJob
		var r *remoteBuild
		for _, j := range s.jobs {
			if j.remote != nil && j.remote.peer == from.ID && j.remote.id == news.ID {
				job, r = j, j.remote
			}
		}
		s.mu.Unlock()
		if job != nil {
			s.follow(job, r, news)
		}
	}
}

// follow takes in news about a build. Nothing in it is trusted further than needed: names
// have to be expected ones, and files have to be what was announced.
func (s *ReleaseService) follow(job *buildJob, r *remoteBuild, news buildNews) {
	switch {
	case news.State != nil:
		now := news.State
		if len(now.Steps) == 0 || len(now.Steps) > 500 {
			return
		}
		s.tell(job, func() {
			own := job.Steps[len(job.Steps)-1]
			job.Steps, job.Asking = append(slices.Clone(now.Steps), own), now.Asking
		})
		switch now.State {
		case "passed":
			for _, name := range job.recipe.Names(job.version()) {
				if !r.has(name) {
					r.finish(fmt.Errorf("%s didn't send %s.", job.Computer, name))
				}
			}
			r.finish(nil)
		case "failed":
			r.finish(errors.New(now.Error))
		case "stopped":
			r.finish(fmt.Errorf("It was stopped on %s.", job.Computer))
		}
	case news.Output != nil:
		job.output(BuildOutput{job.Release, job.System, news.Output.Step, news.Output.Lines})
	case news.File != nil:
		if err := r.receive(job, *news.File); err != nil {
			r.finish(err)
			r.close()
		}
	case news.Part != nil:
		if err := r.write(news.Part); err != nil {
			r.finish(err)
			r.close()
		}
	}
}

func (r *remoteBuild) close() {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.closed = true
	if r.file != nil {
		r.file.Close()
		r.file = nil
	}
}

func (r *remoteBuild) has(name string) bool {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.hasGot[name]
}

func (r *remoteBuild) receive(job *buildJob, about madeFile) (err error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed {
		return nil
	}
	if !slices.Contains(job.recipe.Names(job.version()), about.Name) || r.hasGot[about.Name] || r.file != nil || about.Size <= 0 || about.Size >= maxBuiltFile {
		return fmt.Errorf("%s sent something that isn't part of this release.", job.Computer)
	}
	r.about, r.got, r.sum = about, 0, sha256.New()
	r.file, err = os.OpenFile(filepath.Join(job.made(), about.Name), os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	return err
}

func (r *remoteBuild) write(part []byte) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.closed || r.file == nil {
		return nil // of a file that was refused
	}
	r.got += int64(len(part))
	if r.got > r.about.Size {
		return fmt.Errorf("%s is longer than it should be.", r.about.Name)
	}
	r.sum.Write(part)
	if _, err := r.file.Write(part); err != nil {
		return err
	}
	if r.got < r.about.Size {
		return nil
	}
	if err := r.file.Close(); err != nil {
		return err
	}
	r.file = nil
	if hex.EncodeToString(r.sum.Sum(nil)) != r.about.SHA256 {
		return fmt.Errorf("%s was damaged on the way. Try again.", r.about.Name)
	}
	r.hasGot[r.about.Name] = true
	return nil
}

// gone ends what was going on with a computer when the connection to it does.
func (s *ReleaseService) gone(peer string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, job := range s.jobs {
		if job.remote != nil && job.remote.peer == peer {
			job.remote.finish(pair.ErrGone)
		}
	}
	if s.guest != nil && s.guest.peer == peer {
		s.guest.cancel()
	}
}

// guestBuild is the other side: a build that this computer does for a paired one.
type guestBuild struct {
	*buildJob
	id, peer, name string // id is what the other computer calls it
	shown          string // and what the user answers to, which the other one can't choose
	commands       []string
	clean          []string // the ones for Windows Sandbox
	network        bool     // which they can use
	lacks          []string // tools that this computer has to get first
	answer         chan bool
}

// GuestState is what the user sees of a build for another computer.
type GuestState struct {
	ID       string   `json:"id"`
	Computer string   `json:"computer"`
	Repo     string   `json:"repo"`
	Tag      string   `json:"tag"`
	State    string   `json:"state"`
	Step     string   `json:"step"`
	Asking   bool     `json:"asking"`
	Commands []string `json:"commands"`
	Clean    []string `json:"clean"`
	Network  bool     `json:"network"` // Clean can use it
	Lacks    []string `json:"lacks"`   // tools that have to be installed here first
}

func guestName(repo git.Slug, peer string) string { return allowedName(repo) + "@" + peer }

// forgetAllowed takes back what a computer was allowed to have built here.
func forgetAllowed(peer string) error {
	allowing.Lock()
	defer allowing.Unlock()
	allowed := allowedBuilds()
	before := len(allowed)
	for name := range allowed {
		if strings.HasSuffix(name, "@"+peer) {
			delete(allowed, name)
		}
	}
	if len(allowed) == before {
		return nil
	}
	return saveConfig(allowedFile, allowed)
}

// welcome starts a build that a paired computer wants. It only says which commit. What
// runs comes from the release file in that commit, which this computer gets from GitHub
// itself, and the user here has to have allowed exactly that.
func (s *ReleaseService) welcome(from pair.Peer, want wantBuild) {
	refuse := func(why string) {
		_ = s.others.send(from.ID, "news", buildNews{ID: want.ID, State: &BuildState{State: "failed", Error: why, Steps: []BuildStep{{Name: "Ask", State: "failed"}}}})
	}
	if want.ID == "" || len(want.ID) > 64 || want.System != s.system() || !fullCommit.MatchString(want.Commit) || !plainTag.MatchString(want.Tag) || len(want.Tag) > 100 {
		refuse("The other computer can't build that.")
		return
	}
	job := &buildJob{repo: want.Repo, commit: want.Commit, tidy: true, done: make(chan struct{})}
	job.Tag, job.System, job.State = want.Tag, want.System, "running"
	job.Steps = []BuildStep{{Name: "Get the code from GitHub", State: "waiting"}, {Name: "Send the files back", State: "waiting"}}
	g := &guestBuild{buildJob: job, id: want.ID, shown: randomID(), peer: from.ID, name: from.Name, answer: make(chan bool, 1)}
	job.state = func(state BuildState) {
		_ = s.others.send(from.ID, "news", buildNews{ID: g.id, State: &state})
		s.showGuest(g, state)
	}
	job.output = func(out BuildOutput) { _ = s.others.send(from.ID, "news", buildNews{ID: g.id, Output: &out}) }
	job.fetch = func(ctx context.Context, code string) error { return s.prepare(ctx, g, want.Key, code) }
	job.deliver = func(ctx context.Context, print func(string)) error { return s.giveBack(ctx, g, print) }

	s.mu.Lock()
	if s.occupied() {
		s.mu.Unlock()
		refuse("The other computer is still building something else.")
		return
	}
	if last := s.guest; last != nil && last.dir != "" {
		go os.RemoveAll(last.dir)
	}
	s.guest = g
	s.begin(job)
	s.mu.Unlock()
}

func (s *ReleaseService) showGuest(g *guestBuild, state BuildState) {
	out := GuestState{g.shown, g.name, g.repo.Owner + "/" + g.repo.Name, g.Tag, state.State, "", state.Asking, []string{}, []string{}, false, append([]string{}, g.lacks...)}
	for _, step := range state.Steps {
		if step.State == "running" {
			out.Step = step.Name
		}
	}
	if state.Asking {
		out.Commands, out.Clean, out.Network = g.commands, append(out.Clean, g.clean...), g.network
	}
	s.emit("guest-build", out)
}

// prepare gets the code and finds out what to run. It only returns without an error if the
// user has allowed it.
func (s *ReleaseService) prepare(ctx context.Context, g *guestBuild, key, code string) error {
	r, err := git.FetchCommit(ctx, g.repo, g.commit, code)
	if err != nil {
		return err
	}
	data, err := r.FileAt(ctx, g.commit, build.File)
	if err != nil {
		return err
	}
	if data == nil {
		return errors.New("That commit has no release file.")
	}
	found, err := build.Parse(data)
	if err != nil {
		return err
	}
	recipe, ok := found[g.System]
	if !ok || recipe.Key() != key {
		return errors.New("The two computers don't see the same commands in the release file. Update Slipstream on both, then try again.")
	}
	if lacks := missingTools(recipe.Needs); len(lacks) > 0 {
		s.tell(g.buildJob, func() { g.lacks = lacks })
		return fmt.Errorf("That computer needs %s first. In Slipstream there, open Settings, then Tools.", listOf(lacks))
	}
	name := guestName(g.repo, g.peer)
	if allowedBuilds()[name] != key {
		g.commands = recipe.Commands()
		g.clean, g.network = recipe.CleanTest, recipe.CleanNetwork
		if s.window != nil && !s.window.IsFocused() {
			s.window.Flash(true)
		}
		s.tell(g.buildJob, func() { g.Asking = true })
		yes := false
		select {
		case yes = <-g.answer:
		case <-ctx.Done():
			return ctx.Err()
		}
		if !yes {
			return errors.New("Somebody said no on the other computer.")
		}
		stillPaired := func() bool {
			return slices.ContainsFunc(s.others.peers(), func(p pair.Peer) bool { return p.ID == g.peer })
		}
		if err := allowBuild(name, key, stillPaired); err != nil {
			return err
		}
	}
	s.tell(g.buildJob, func() {
		g.Asking, g.recipe = false, recipe
		first, last := g.Steps[0], g.Steps[1]
		g.Steps = append(waitingSteps(first.Name, recipe), last)
		g.Steps[0] = first
	})
	return r.PutFiles(ctx, g.commit)
}

// AnswerGuest says whether a paired computer may have something built here.
func (s *ReleaseService) AnswerGuest(id string, yes bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.guest != nil && s.guest.shown == id && s.guest.Asking {
		select {
		case s.guest.answer <- yes:
		default:
		}
	}
}

// StopGuest stops a build for a paired computer.
func (s *ReleaseService) StopGuest(id string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.guest != nil && s.guest.shown == id {
		s.guest.cancel()
	}
}

func (s *ReleaseService) giveBack(ctx context.Context, g *guestBuild, print func(string)) error {
	last := len(g.Steps) - 1
	for _, path := range g.files {
		print("Sending " + filepath.Base(path))
		err := s.giveFile(ctx, g, path, func(percent int) { s.tell(g.buildJob, func() { g.Steps[last].Percent = percent }) })
		if err != nil {
			log.Printf("sending a file to a paired computer: %v", err)
			return err
		}
	}
	return nil
}

func (s *ReleaseService) giveFile(ctx context.Context, g *guestBuild, path string, tell func(percent int)) error {
	file, err := os.Open(path)
	if err != nil {
		return err
	}
	defer file.Close()
	sum := sha256.New()
	size, err := io.Copy(sum, file)
	if err != nil {
		return err
	}
	if size == 0 || size >= maxBuiltFile {
		return fmt.Errorf("%s is empty, or larger than 2 GB.", filepath.Base(path))
	}
	if _, err := file.Seek(0, io.SeekStart); err != nil {
		return err
	}
	err = s.others.send(g.peer, "news", buildNews{ID: g.id, File: &madeFile{filepath.Base(path), size, hex.EncodeToString(sum.Sum(nil))}})
	part, sent, before := make([]byte, filePart), int64(0), -1
	for err == nil && sent < size {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		var n int
		if n, err = io.ReadFull(file, part); errors.Is(err, io.ErrUnexpectedEOF) {
			err = nil
		}
		if err == nil {
			err = s.others.send(g.peer, "news", buildNews{ID: g.id, Part: part[:n]})
		}
		sent += int64(n)
		if percent := int(sent * 100 / size); percent != before {
			before = percent
			tell(percent)
		}
	}
	return err
}
