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
}

type BuildStep struct {
	Name     string `json:"name"`
	Command  bool   `json:"command"`
	State    string `json:"state"` // waiting, running, passed, failed, stopped or skipped
	Started  int64  `json:"started"`
	Finished int64  `json:"finished"`
}

// BuildState is how a build is getting on.
type BuildState struct {
	Release int64       `json:"release"`
	Tag     string      `json:"tag"`
	System  string      `json:"system"`
	State   string      `json:"state"` // running, passed, failed or stopped
	Error   string      `json:"error"`
	Steps   []BuildStep `json:"steps"`
	Percent int         `json:"percent"` // of the file that is being sent
	Ready   bool        `json:"ready"`   // it is built, and only has to be sent
}

// BuildOutput is what a step of a build has printed since the last time.
type BuildOutput struct {
	Release int64    `json:"release"`
	Step    int      `json:"step"`
	Lines   []string `json:"lines"`
}

type buildJob struct {
	BuildState
	repo   git.Slug
	commit string
	key    string
	recipe build.Recipe
	from   *git.Repo
	dir    string
	files  []string
	cancel context.CancelFunc
	done   chan struct{}
}

const allowedFile = "builds.json"

var fullCommit = regexp.MustCompile(`^[0-9a-f]{40}$`)

func allowedBuilds() map[string]string {
	allowed := map[string]string{}
	if data, err := os.ReadFile(configFile(allowedFile)); err == nil {
		_ = json.Unmarshal(data, &allowed)
	}
	return allowed
}

func allowedName(repo git.Slug) string { return strings.ToLower(repo.Owner + "/" + repo.Name) }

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
			here := system == build.Here()
			plan.Systems = append(plan.Systems, SystemPlan{system, here, recipe.Build, append([]string{}, recipe.Test...), recipe.Names("{version}")})
			if here {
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
	return s.job != nil && s.job.Release == release && s.job.State == "running"
}

// Build builds a draft for this computer's system, and adds the files to it. key is from
// the plan that the user said yes to: if anything is different by now, nothing runs. After
// a build whose files only failed to be sent, it just sends them.
func (s *ReleaseService) Build(ctx context.Context, path string, repo git.Slug, release int64, key string) error {
	r, err := s.repos.repo(path)
	if err != nil {
		return err
	}
	draft, err := s.github.Draft(ctx, repo, release)
	if err != nil {
		return err
	}
	found, err := recipes(ctx, r, repo, draft.Commit)
	if err != nil {
		return err
	}
	recipe, ok := found[build.Here()]
	if !ok {
		return errors.New("The release file doesn't say how to build on this computer.")
	}
	if recipe.Key() != key {
		return errors.New("The commands have changed since you saw them. Look them over again.")
	}

	job := &buildJob{repo: repo, commit: draft.Commit, key: key, recipe: recipe, from: r, done: make(chan struct{})}
	job.Release, job.Tag, job.System, job.State = release, draft.Tag, build.Here(), "running"
	s.mu.Lock()
	defer s.mu.Unlock()
	last := s.job
	if last != nil && last.State == "running" {
		return errors.New("Another release is still being built.")
	}
	allowed := allowedBuilds()
	allowed[allowedName(repo)] = key
	if err := saveConfig(allowedFile, allowed); err != nil {
		return err
	}
	if last != nil && last.Ready && last.Release == release && last.commit == job.commit && last.key == key && last.Tag == job.Tag {
		job.Ready, job.dir, job.files, job.Steps = true, last.dir, last.files, last.Steps
	} else {
		if last != nil && last.dir != "" {
			go os.RemoveAll(last.dir)
		}
		job.Steps = append(job.Steps, BuildStep{Name: "Get a fresh copy of the code"})
		for _, command := range recipe.Commands() {
			job.Steps = append(job.Steps, BuildStep{Name: command, Command: true})
		}
		job.Steps = append(job.Steps, BuildStep{Name: "Add the files to the draft"})
	}
	for i := range job.Steps {
		if !job.Ready || i == len(job.Steps)-1 {
			job.Steps[i].State, job.Steps[i].Started, job.Steps[i].Finished = "waiting", 0, 0
		}
	}
	var background context.Context
	background, job.cancel = context.WithCancel(context.Background())
	s.job = job
	go s.work(background, job)
	return nil
}

// StopBuild stops the build that is going, and everything it started.
func (s *ReleaseService) StopBuild() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.job != nil {
		s.job.cancel()
	}
}

// ServiceShutdown stops a build when Slipstream closes, and cleans up after it.
func (s *ReleaseService) ServiceShutdown() error {
	s.mu.Lock()
	job := s.job
	s.mu.Unlock()
	if job == nil {
		return nil
	}
	job.cancel()
	select {
	case <-job.done:
	case <-time.After(5 * time.Second):
	}
	if job.dir != "" {
		return os.RemoveAll(job.dir)
	}
	return nil
}

// tell changes a job, and shows the interface how it is now.
func (s *ReleaseService) tell(job *buildJob, change func()) {
	s.mu.Lock()
	change()
	state := job.BuildState
	state.Steps = append([]BuildStep(nil), job.Steps...)
	s.mu.Unlock()
	s.emit("release-build", state)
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

func (s *ReleaseService) work(ctx context.Context, job *buildJob) {
	defer close(job.done)
	defer job.cancel()
	defer build.KeepAwake()()
	err := s.steps(ctx, job)
	s.tell(job, func() {
		switch {
		case err == nil:
			job.State, job.Ready = "passed", false
		case ctx.Err() != nil:
			job.State = "stopped"
		default:
			job.State, job.Error = "failed", err.Error()
		}
		for i := range job.Steps {
			if job.Steps[i].State == "waiting" {
				job.Steps[i].State = "skipped"
			}
		}
	})
	if err == nil {
		if err := os.RemoveAll(job.dir); err != nil {
			log.Printf("cleaning up after a build: %v", err)
		}
	}
}

func (s *ReleaseService) steps(ctx context.Context, job *buildJob) error {
	step := func(i int, do func(print func(string)) error) error {
		s.tell(job, func() { job.Steps[i].State, job.Steps[i].Started = "running", time.Now().UnixMilli() })
		flush := func() {
			s.mu.Lock()
			lines := s.pending
			s.pending = nil
			s.mu.Unlock()
			if len(lines) > 0 {
				s.emit("release-output", BuildOutput{job.Release, i, lines})
			}
		}
		quit, stopped := make(chan struct{}), make(chan struct{})
		go func() { // programs can print faster than the interface should be told
			defer close(stopped)
			tick := time.NewTicker(100 * time.Millisecond)
			defer tick.Stop()
			for {
				select {
				case <-tick.C:
					flush()
				case <-quit:
					flush()
					return
				}
			}
		}()
		err := do(func(line string) {
			s.mu.Lock()
			s.pending = append(s.pending, line)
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

	version := strings.TrimPrefix(job.Tag, "v")
	last := len(job.Steps) - 1
	if !job.Ready {
		err := step(0, func(func(string)) error {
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
			if err := os.Mkdir(filepath.Join(dir, "code"), 0o700); err != nil {
				return err
			}
			return job.from.FreshCopy(ctx, job.commit, job.repo, filepath.Join(dir, "code"))
		})
		if err != nil {
			return err
		}
		env := []string{"SLIPSTREAM_VERSION=" + version, "SLIPSTREAM_TAG=" + job.Tag, "SLIPSTREAM_COMMIT=" + job.commit}
		if path := build.Path(); path != "" {
			env = append(env, "PATH="+path)
		}
		code := filepath.Join(job.dir, "code")
		for i, command := range job.recipe.Commands() {
			err := step(i+1, func(print func(string)) error { return build.Run(ctx, code, command, env, print) })
			if err != nil {
				return err
			}
		}
		files, err := job.recipe.Collect(code, filepath.Join(job.dir, "files"), version)
		if err != nil {
			s.tell(job, func() { job.Steps[last].State = "failed" })
			return err
		}
		s.tell(job, func() { job.files, job.Ready = files, true })
	}
	return step(last, func(print func(string)) error { return s.send(ctx, job, print) })
}

// send adds the files to the draft, in place of older ones with the same names.
func (s *ReleaseService) send(ctx context.Context, job *buildJob, print func(string)) error {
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
		if err := s.github.UploadFile(ctx, job.repo, job.Release, file, func(percent int) { s.tell(job, func() { job.Percent = percent }) }); err != nil {
			return err
		}
	}
	return nil
}
