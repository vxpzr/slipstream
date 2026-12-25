package app

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"time"

	"github.com/vxpzr/slipstream/internal/build"
	"github.com/vxpzr/slipstream/internal/git"
	"github.com/vxpzr/slipstream/internal/github"
)

// BuildPlan is how a draft would be built.
type BuildPlan struct {
	Systems []SystemPlan `json:"systems"`
	Key     string       `json:"key"`     // of what would run on this computer, or nothing
	Allowed bool         `json:"allowed"` // the user has said yes to exactly that before
	Missing bool         `json:"missing"` // the commit has no release file
	Written bool         `json:"written"` // the user's folder has one, though
	Problem string       `json:"problem"`
	// Newest is there when a later commit could be released instead.
	Newest *git.ReleaseSource `json:"newest"`
}

type SystemPlan struct {
	System string   `json:"system"`
	Here   bool     `json:"here"`
	Build  []string `json:"build"`
	Test   []string `json:"test"`
	Files  []string `json:"files"`
	Clean  []string `json:"clean"` // what runs in Windows Sandbox
	// Network is whether that can use the internet and the user's own network.
	Network bool `json:"network"`
	// Sandbox is whether this computer can do that: ready, off or none.
	Sandbox build.SandboxState `json:"sandbox"`
	// Computer is a paired one that can build this, and Online whether it could do so now.
	Computer string `json:"computer"`
	Online   bool   `json:"online"`
	GitHub   bool   `json:"github"` // it has a workflow for this
	// Lacks names the tools that this computer has to get first.
	Lacks []string `json:"lacks"`
}

type BuildStep struct {
	Name     string `json:"name"`
	Command  bool   `json:"command"`
	Percent  int    `json:"percent"` // of the file that is being sent
	State    string `json:"state"`   // waiting, running, passed, failed, stopped or skipped
	Started  int64  `json:"started"`
	Finished int64  `json:"finished"`
}

// BuildState is how a build is getting on.
type BuildState struct {
	Release  int64       `json:"release"`
	Tag      string      `json:"tag"`
	System   string      `json:"system"`
	Computer string      `json:"computer"` // the paired one that builds it, or nothing for this one
	GitHub   bool        `json:"github"`   // GitHub builds it
	State    string      `json:"state"`    // running, passed, failed or stopped
	Error    string      `json:"error"`
	Asking   bool        `json:"asking"` // the other computer waits for somebody to allow it
	Steps    []BuildStep `json:"steps"`
	Ready    bool        `json:"ready"`   // it is built, and only has to be sent
	Sandbox  string      `json:"sandbox"` // hidden or shown, while it is tested in one that can be either
}

// BuildOutput is what a step of a build has printed since the last time.
type BuildOutput struct {
	Release int64    `json:"release"`
	System  string   `json:"system"`
	Step    int      `json:"step"`
	Lines   []string `json:"lines"`
}

// buildJob is a build of one draft for one system. This computer does it for itself or for
// a paired one, or a paired one does it for this one.
type buildJob struct {
	BuildState
	repo    git.Slug
	commit  string
	key     string
	recipe  build.Recipe
	dir     string // everything about it is in here
	files   []string
	tidy    bool     // nothing is kept, even if it fails
	pending []string // lines that nobody has been given yet
	cancel  context.CancelFunc
	done    chan struct{}

	fetch   func(ctx context.Context, code string) error // puts the code into a folder
	deliver func(ctx context.Context, print func(string)) error
	state   func(BuildState)
	output  func(BuildOutput)

	remote  *remoteBuild        // set if a paired computer does it
	sandbox build.SandboxWindow // while it is tested in one that can be hidden
}

const allowedFile = "builds.json"

var fullCommit = regexp.MustCompile(`^[0-9a-f]{40}$`)

var allowing sync.Mutex // held while the file is changed

// allowBuild remembers that a recipe may run. still is asked last, so that this can't undo
// that a computer was unpaired.
func allowBuild(name, key string, still func() bool) error {
	allowing.Lock()
	defer allowing.Unlock()
	if !still() {
		return errors.New("That computer isn't paired any more.")
	}
	allowed := allowedBuilds()
	allowed[name] = key
	return saveConfig(allowedFile, allowed)
}

func allowedBuilds() map[string]string {
	allowed := map[string]string{}
	if data, err := os.ReadFile(configFile(allowedFile)); err == nil {
		_ = json.Unmarshal(data, &allowed)
	}
	return allowed
}

func allowedName(repo git.Slug) string { return strings.ToLower(repo.Owner + "/" + repo.Name) }

// plainTag is what a version can look like to be used in commands. It goes into their
// environment, where a shell could take some signs for commands of their own.
var plainTag = regexp.MustCompile(`^[0-9A-Za-z][0-9A-Za-z._+-]*$`)

func (s *ReleaseService) system() string {
	if s.here != "" {
		return s.here
	}
	return build.Here()
}

// recipes reads the release file of the commit itself, and not the one in the user's
// folder, so that what is shown is what runs.
func recipes(ctx context.Context, r *git.Repo, repo git.Slug, commit string) (map[string]build.Recipe, error) {
	if !fullCommit.MatchString(commit) {
		return nil, fmt.Errorf("This draft is for %s, which can move. Use the newest commit to build it.", commit)
	}
	data, err := r.PushedFile(ctx, commit, repo, build.File)
	if err != nil || data == nil {
		return nil, err
	}
	return build.Parse(data)
}

// Plan says how a commit would be built. It doesn't run anything.
func (s *ReleaseService) Plan(ctx context.Context, path string, repo git.Slug, commit string) (*BuildPlan, error) {
	return with(s.repos, path, func(r *git.Repo) (*BuildPlan, error) {
		plan := &BuildPlan{Systems: []SystemPlan{}, Written: exists(filepath.Join(r.Path, filepath.FromSlash(build.File)))}
		if newest, err := r.ReleaseSource(ctx); err == nil && newest.Commit != commit {
			plan.Newest = newest
		}
		found, err := recipes(ctx, r, repo, commit)
		if err != nil {
			plan.Problem = err.Error()
			return plan, nil
		}
		plan.Missing = found == nil
		for _, system := range build.Systems {
			recipe, ok := found[system]
			if !ok {
				continue
			}
			here := system == s.system()
			next := SystemPlan{System: system, Here: here, Build: recipe.Build, Test: append([]string{}, recipe.Test...), Files: recipe.Names("{version}"), Clean: append([]string{}, recipe.CleanTest...), Network: recipe.CleanNetwork, Sandbox: build.Sandbox(), GitHub: recipe.GitHub != "", Lacks: []string{}}
			if p := s.helper(system); p != nil && !here {
				next.Computer, next.Online = p.Name, p.Online
			}
			plan.Systems = append(plan.Systems, next)
			if here {
				plan.Systems[len(plan.Systems)-1].Lacks = missingTools(recipe.Needs)
				plan.Key = recipe.Key()
				plan.Allowed = allowedBuilds()[allowedName(repo)] == plan.Key
			}
		}
		return plan, nil
	})
}

// WriteRecipe puts a first release file in the user's folder. They look it over and commit it.
func (s *ReleaseService) WriteRecipe(path string) (string, error) {
	return with(s.repos, path, func(r *git.Repo) (string, error) {
		file := filepath.Join(r.Path, filepath.FromSlash(build.File))
		if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
			return "", err
		}
		out, err := os.OpenFile(file, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o644) // never over one that is there
		if errors.Is(err, os.ErrExist) {
			return build.File, nil
		}
		if err != nil {
			return "", err
		}
		_, err = out.Write(build.Suggest(r.Path))
		return build.File, errors.Join(err, out.Close())
	})
}

// Move makes a draft be about another commit. Its files were made from the old one, so
// they are removed first.
func (s *ReleaseService) Move(ctx context.Context, repo git.Slug, id int64, commit string) (*github.Release, error) {
	if s.building(id) {
		return nil, errors.New("Wait until the build is done, or stop it.")
	}
	now, err := s.github.Draft(ctx, repo, id)
	if err != nil {
		return nil, err
	}
	for _, f := range now.Files {
		if err := s.github.DeleteReleaseFile(ctx, repo, f.ID); err != nil {
			return nil, err
		}
	}
	return s.github.SaveRelease(ctx, repo, github.ReleaseEdit{ID: id, Tag: now.Tag, Commit: commit, Title: now.Title, Notes: now.Notes, Early: now.Early})
}

func (s *ReleaseService) building(release int64) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, job := range s.jobs {
		if job.Release == release && job.State == "running" {
			return true
		}
	}
	return false
}

// occupied is whether this computer is building something, for itself or for another. One
// at a time is enough for it. s.mu is held.
func (s *ReleaseService) occupied() bool {
	own := s.jobs[s.system()]
	return own != nil && own.State == "running" && !own.GitHub || s.guest != nil && s.guest.State == "running"
}

// Build builds a draft for a system, and adds the files to it. Other systems than this
// computer's are built by a paired one. key is from the plan that the user said yes to: if
// anything is different by now, nothing runs. After a build whose files only failed to be
// sent, it just sends them.
func (s *ReleaseService) Build(ctx context.Context, path string, repo git.Slug, release int64, system, key string) error {
	return s.start(ctx, path, repo, release, system, key, false)
}

func (s *ReleaseService) start(ctx context.Context, path string, repo git.Slug, release int64, system, key string, onGitHub bool) error {
	r, err := s.repos.repo(path)
	if err != nil {
		return err
	}
	draft, err := s.github.Draft(ctx, repo, release)
	if err != nil {
		return err
	}
	if !plainTag.MatchString(draft.Tag) {
		return errors.New("The version can only have letters, numbers, dots, dashes, underscores and plus signs to be built here.")
	}
	found, err := recipes(ctx, r, repo, draft.Commit)
	if err != nil {
		return err
	}
	recipe, ok := found[system]
	if !ok {
		return errors.New("The release file doesn't say how to build that.")
	}
	if onGitHub && recipe.GitHub == "" {
		return errors.New("The release file doesn't name a workflow for that.")
	}
	here := system == s.system() && !onGitHub
	if here && recipe.Key() != key {
		return errors.New("The commands have changed since you saw them. Look them over again.")
	}
	if here {
		if lacks := missingTools(recipe.Needs); len(lacks) > 0 {
			return fmt.Errorf("This computer needs %s first. Get it in Settings, under Tools.", listOf(lacks))
		}
	}

	job := &buildJob{repo: repo, commit: draft.Commit, key: recipe.Key(), recipe: recipe, done: make(chan struct{})}
	job.Release, job.Tag, job.System, job.State = release, draft.Tag, system, "running"
	job.state = func(state BuildState) { s.emit("release-build", state) }
	job.output = func(out BuildOutput) { s.emit("release-output", out) }
	job.fetch = func(ctx context.Context, code string) error { return r.FreshCopy(ctx, job.commit, repo, code) }
	job.deliver = func(ctx context.Context, print func(string)) error { return s.send(ctx, job, print) }

	s.mu.Lock()
	defer s.mu.Unlock()
	last := s.jobs[system]
	if last != nil && last.State == "running" {
		return errors.New("Another release is still being built.")
	}
	again := last != nil && last.Ready && last.Release == release && last.commit == job.commit && last.key == job.key && last.Tag == job.Tag
	if again {
		job.Ready, job.dir, job.files, job.Computer = true, last.dir, last.files, last.Computer
		job.GitHub = last.GitHub
		job.Steps = append([]BuildStep(nil), last.Steps...)
		job.Steps[len(job.Steps)-1] = BuildStep{Name: lastStep, State: "waiting"}
	} else if onGitHub {
		job.GitHub = true
		job.Steps = []BuildStep{{Name: "Build on GitHub", State: "waiting"}, {Name: "Get the files", State: "waiting"}, {Name: lastStep, State: "waiting"}}
	} else if here {
		if s.occupied() {
			return errors.New("This computer is still building something else.")
		}
		if err := allowBuild(allowedName(repo), key, func() bool { return true }); err != nil {
			return err
		}
		job.Steps = append(waitingSteps("Get a fresh copy of the code", recipe), BuildStep{Name: lastStep, State: "waiting"})
	} else {
		p := s.helper(system)
		if p == nil || !p.Online {
			return errors.New("No paired computer that can build this is connected.")
		}
		job.Computer = p.Name
		job.remote = newRemoteBuild(p.ID)
		job.Steps = []BuildStep{{Name: "Ask " + p.Name, State: "waiting"}, {Name: lastStep, State: "waiting"}}
	}
	if last != nil && last.dir != "" && !again {
		go os.RemoveAll(last.dir)
	}
	s.jobs[system] = job
	s.begin(job)
	return nil
}

const (
	cleanStep = "Test in a clean Windows"
	lastStep  = "Add the files to the draft"
)

func waitingSteps(first string, recipe build.Recipe) []BuildStep {
	steps := []BuildStep{{Name: first, State: "waiting"}}
	for _, command := range recipe.Commands() {
		steps = append(steps, BuildStep{Name: command, Command: true, State: "waiting"})
	}
	if len(recipe.CleanTest) > 0 {
		steps = append(steps, BuildStep{Name: cleanStep, State: "waiting"})
	}
	return steps
}

// begin starts a job. s.mu is held.
func (s *ReleaseService) begin(job *buildJob) {
	var ctx context.Context
	ctx, job.cancel = context.WithCancel(context.Background())
	go s.work(ctx, job)
}

// StopBuild stops a build that is going, and everything it started.
func (s *ReleaseService) StopBuild(system string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if job := s.jobs[system]; job != nil {
		job.cancel()
	}
}

// ShowSandbox shows the Windows Sandbox that this computer's build is tested in, or hides it.
func (s *ReleaseService) ShowSandbox(show bool) {
	s.mu.Lock()
	job := s.jobs[s.system()]
	if job == nil || job.sandbox == nil {
		s.mu.Unlock()
		return
	}
	window := job.sandbox
	s.mu.Unlock()
	window.Show(show)
	s.tell(job, func() {
		if job.sandbox == nil { // it closed meanwhile
			return
		}
		if job.Sandbox = "hidden"; show {
			job.Sandbox = "shown"
		}
	})
}

// ServiceShutdown stops builds when Slipstream closes, and cleans up after them.
func (s *ReleaseService) ServiceShutdown() error {
	s.mu.Lock()
	var all []*buildJob
	for _, job := range s.jobs {
		all = append(all, job)
	}
	if s.guest != nil {
		all = append(all, s.guest.buildJob)
	}
	s.mu.Unlock()
	for _, job := range all {
		job.cancel()
	}
	late := time.After(5 * time.Second)
	for _, job := range all {
		select {
		case <-job.done:
		case <-late:
			return nil // the leftovers are removed another day
		}
		if job.dir != "" {
			_ = os.RemoveAll(job.dir)
		}
	}
	return nil
}

// tell changes a job, and lets whoever watches know how it is now.
func (s *ReleaseService) tell(job *buildJob, change func()) {
	s.mu.Lock()
	change()
	state := job.BuildState
	state.Steps = append([]BuildStep(nil), job.Steps...)
	s.mu.Unlock()
	job.state(state)
}

// removeBuild removes the folder of a build. Windows Sandbox can hold on to it until it has
// closed, so it tries again for a while.
func removeBuild(dir string) {
	if os.RemoveAll(dir) == nil {
		return
	}
	go func() {
		var err error
		for range 12 {
			time.Sleep(5 * time.Second)
			if err = os.RemoveAll(dir); err == nil {
				return
			}
		}
		log.Printf("cleaning up after a build: %v", err)
	}()
}

func buildsFolder() string {
	if os.Getenv("SLIPSTREAM_CONFIG_DIR") == "" {
		if base, err := os.UserCacheDir(); err == nil {
			return filepath.Join(base, "Slipstream", "builds")
		}
	}
	return configFile("builds")
}

// clearOldBuilds removes what is left of builds if Slipstream didn't get to do so itself.
func clearOldBuilds() {
	entries, _ := os.ReadDir(buildsFolder())
	for _, e := range entries {
		if info, err := e.Info(); err == nil && time.Since(info.ModTime()) > 24*time.Hour {
			_ = os.RemoveAll(filepath.Join(buildsFolder(), e.Name()))
		}
	}
}

// makeFolder gives a job its place, with room for the code and for the files.
func (s *ReleaseService) makeFolder(job *buildJob) error {
	if err := os.MkdirAll(buildsFolder(), 0o700); err != nil {
		return err
	}
	dir, err := os.MkdirTemp(buildsFolder(), "")
	if err != nil {
		return err
	}
	s.mu.Lock()
	job.dir = dir
	s.mu.Unlock()
	return errors.Join(os.Mkdir(job.code(), 0o700), os.Mkdir(job.made(), 0o700))
}

func (j *buildJob) code() string    { return filepath.Join(j.dir, "code") }
func (j *buildJob) made() string    { return filepath.Join(j.dir, "files") }
func (j *buildJob) version() string { return strings.TrimPrefix(j.Tag, "v") }

func (s *ReleaseService) work(ctx context.Context, job *buildJob) {
	defer close(job.done)
	defer job.cancel()
	defer build.KeepAwake()()
	err := s.steps(ctx, job)
	if (err == nil || job.tidy) && job.dir != "" {
		removeBuild(job.dir)
	}
	s.tell(job, func() {
		job.Asking = false
		switch {
		case err == nil:
			job.State, job.Ready = "passed", false
		case ctx.Err() != nil:
			job.State = "stopped"
		default:
			job.State, job.Error = "failed", err.Error()
		}
		for i := range job.Steps {
			switch job.Steps[i].State {
			case "waiting":
				job.Steps[i].State = "skipped"
			case "running":
				job.Steps[i].State, job.Steps[i].Finished = job.State, time.Now().UnixMilli()
			}
		}
	})
}

func (s *ReleaseService) flush(job *buildJob, step int) {
	s.mu.Lock()
	lines := job.pending
	job.pending = nil
	s.mu.Unlock()
	if len(lines) > 0 {
		job.output(BuildOutput{job.Release, job.System, step, lines})
	}
}

func (s *ReleaseService) step(ctx context.Context, job *buildJob, i int, do func(print func(string)) error) error {
	s.tell(job, func() { job.Steps[i].State, job.Steps[i].Started = "running", time.Now().UnixMilli() })
	quit, stopped := make(chan struct{}), make(chan struct{})
	go func() { // programs can print faster than anybody should be told
		defer close(stopped)
		tick := time.NewTicker(100 * time.Millisecond)
		defer tick.Stop()
		for {
			select {
			case <-tick.C:
				s.flush(job, i)
			case <-quit:
				s.flush(job, i)
				return
			}
		}
	}()
	err := do(func(line string) {
		s.mu.Lock()
		job.pending = append(job.pending, line)
		s.mu.Unlock()
	})
	close(quit)
	<-stopped
	s.tell(job, func() {
		job.Steps[i].Finished = time.Now().UnixMilli()
		switch {
		case err == nil:
			job.Steps[i].State = "passed"
		case ctx.Err() != nil:
			job.Steps[i].State = "stopped"
		default:
			job.Steps[i].State = "failed"
		}
	})
	return err
}

func (s *ReleaseService) steps(ctx context.Context, job *buildJob) error {
	if !job.Ready {
		if err := s.makeFolder(job); err != nil {
			return err
		}
		do := s.make
		if job.remote != nil {
			do = s.haveMade
		} else if job.GitHub {
			do = s.fromGitHub
		}
		if err := do(ctx, job); err != nil {
			return err
		}
		s.tell(job, func() { job.Ready = true })
	}
	return s.step(ctx, job, len(job.Steps)-1, func(print func(string)) error { return job.deliver(ctx, print) })
}

// make builds a job's files on this computer.
func (s *ReleaseService) make(ctx context.Context, job *buildJob) error {
	if err := s.step(ctx, job, 0, func(func(string)) error { return job.fetch(ctx, job.code()) }); err != nil {
		return err
	}
	env := []string{"SLIPSTREAM_VERSION=" + job.version(), "SLIPSTREAM_TAG=" + job.Tag, "SLIPSTREAM_COMMIT=" + job.commit}
	if path := build.Path(); path != "" {
		env = append(env, "PATH="+path)
	}
	for i, command := range job.recipe.Commands() {
		err := s.step(ctx, job, i+1, func(print func(string)) error { return build.Run(ctx, job.code(), command, env, print) })
		if err != nil {
			return err
		}
	}
	files, err := job.recipe.Collect(job.code(), job.made(), job.version())
	if err != nil {
		s.tell(job, func() { job.Steps[len(job.Steps)-1].State = "failed" })
		return err
	}
	job.files = files
	if len(job.recipe.CleanTest) == 0 {
		return nil
	}
	step := 1 + len(job.recipe.Commands())
	if build.Sandbox() != build.SandboxReady {
		s.tell(job, func() { job.Steps[step].State = "skipped" })
		job.output(BuildOutput{job.Release, job.System, step, []string{"Skipped, because Windows Sandbox isn't turned on."}})
		return nil
	}
	return s.step(ctx, job, step, func(print func(string)) error {
		dir := filepath.Join(job.dir, "clean")
		if err := os.Mkdir(dir, 0o700); err != nil {
			return err
		}
		defer s.tell(job, func() { job.sandbox, job.Sandbox = nil, "" })
		opened := func(w build.SandboxWindow) { s.tell(job, func() { job.sandbox, job.Sandbox = w, "hidden" }) }
		return build.CleanTest{Dir: dir, Code: job.code(), Files: job.made(), Commands: job.recipe.CleanTest, Network: job.recipe.CleanNetwork, Opened: opened,
			Env: map[string]string{"SLIPSTREAM_VERSION": job.version(), "SLIPSTREAM_TAG": job.Tag, "SLIPSTREAM_COMMIT": job.commit}}.Run(ctx, print)
	})
}

// send adds the files to the draft, in place of older ones with the same names.
func (s *ReleaseService) send(ctx context.Context, job *buildJob, print func(string)) error {
	last := len(job.Steps) - 1
	for _, file := range job.files {
		name := filepath.Base(file)
		now, err := s.github.Draft(ctx, job.repo, job.Release)
		if err != nil {
			return err
		}
		if now.Commit != job.commit || now.Tag != job.Tag {
			return errors.New("The draft was changed while this was being built, so these files don't belong to it any more. Build it again.")
		}
		for _, f := range now.Files {
			if strings.EqualFold(f.Name, name) {
				if err := s.github.DeleteReleaseFile(ctx, job.repo, f.ID); err != nil {
					return err
				}
			}
		}
		print("Sending " + name)
		if err := s.github.UploadFile(ctx, job.repo, job.Release, file, func(percent int) { s.tell(job, func() { job.Steps[last].Percent = percent }) }); err != nil {
			return err
		}
	}
	return nil
}
