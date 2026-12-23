package app

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/vxpzr/slipstream/internal/git"
	"github.com/vxpzr/slipstream/internal/github"
)

// How often GitHub is asked about a build, and how long it may take to find a machine for
// it before the user hears that there is another way.
var (
	lookAgain   = 10 * time.Second
	startWait   = time.Minute
	machineWait = 5 * time.Minute
)

// BuildOnGitHub takes the files of a draft from GitHub's build of its commit, and starts
// one if there is none. Nothing runs on this computer.
func (s *ReleaseService) BuildOnGitHub(ctx context.Context, path string, repo git.Slug, release int64, system string) error {
	return s.start(ctx, path, repo, release, system, "", true)
}

// fromGitHub gets a job's files from GitHub.
func (s *ReleaseService) fromGitHub(ctx context.Context, job *buildJob) error {
	var files []github.Artifact
	err := s.step(ctx, job, 0, func(print func(string)) (err error) {
		files, err = s.builtOnGitHub(ctx, job, print)
		return err
	})
	if err != nil {
		return err
	}
	return s.step(ctx, job, 1, func(print func(string)) error {
		for _, a := range files {
			print("Getting " + a.Name)
			file, err := s.github.Download(ctx, job.repo, a, job.made(), func(percent int) { s.tell(job, func() { job.Steps[1].Percent = percent }) })
			if err != nil {
				return err
			}
			job.files = append(job.files, file)
		}
		return nil
	})
}

// builtOnGitHub finds a build that passed and has every file, or waits for one, or starts one.
func (s *ReleaseService) builtOnGitHub(ctx context.Context, job *buildJob, print func(string)) ([]github.Artifact, error) {
	all, err := s.github.BuildsOf(ctx, job.repo, job.recipe.GitHub, job.commit)
	if err != nil {
		return nil, err
	}
	var newest int64
	for _, b := range all {
		newest = max(newest, b.ID)
		if b.State != "passed" {
			continue
		}
		if files, _, err := s.filesOf(ctx, job, b.ID); err != nil || files != nil {
			print(fmt.Sprintf("Using build #%d, which passed", b.Number))
			return files, err
		}
	}
	for _, b := range all {
		if b.State != "running" && b.State != "waiting" {
			continue
		}
		print(fmt.Sprintf("Build #%d is going already", b.Number))
		if err := s.followGitHub(ctx, job, b, print); err != nil {
			return nil, err
		}
		if files, _, err := s.filesOf(ctx, job, b.ID); err != nil || files != nil {
			return files, err
		}
		print("It was for something else")
	}

	print("Starting a build")
	if err := s.github.StartBuild(ctx, job.repo, job.recipe.GitHub, job.commit, job.System); err != nil {
		return nil, err
	}
	// GitHub doesn't say which one it started. Stopping waits for the answer, or the build
	// would go on without anybody to use it.
	b, err := s.startedOnGitHub(context.WithoutCancel(ctx), job, newest)
	if err != nil {
		return nil, err
	}
	print(fmt.Sprintf("Started build #%d", b.Number))
	if err := s.followGitHub(ctx, job, *b, print); err != nil {
		if ctx.Err() != nil {
			after, cancel := context.WithTimeout(context.WithoutCancel(ctx), 4*time.Second)
			defer cancel()
			_ = s.github.StopBuild(after, job.repo, b.ID)
		}
		return nil, err
	}
	files, missing, err := s.filesOf(ctx, job, b.ID)
	if err == nil && files == nil {
		err = fmt.Errorf("GitHub's build passed, but it didn't keep %s. The workflow has to upload each file under the name that people download.", strings.Join(missing, ", "))
	}
	return files, err
}

func (s *ReleaseService) startedOnGitHub(ctx context.Context, job *buildJob, newest int64) (*github.Build, error) {
	for end := time.Now().Add(startWait); time.Now().Before(end); time.Sleep(min(lookAgain, 2*time.Second)) {
		all, err := s.github.BuildsOf(ctx, job.repo, job.recipe.GitHub, job.commit)
		if err != nil {
			continue
		}
		for _, b := range all {
			if b.ID > newest && b.Event == "workflow_dispatch" {
				return &b, nil
			}
		}
	}
	return nil, errors.New("GitHub took the request, but no build of this commit has begun. Look at the Builds page, then try again.")
}

// filesOf gives the files of this release that a build has kept, or the ones it hasn't.
func (s *ReleaseService) filesOf(ctx context.Context, job *buildJob, id int64) (files []github.Artifact, missing []string, err error) {
	kept, err := s.github.Artifacts(ctx, job.repo, id)
	if err != nil {
		return nil, nil, err
	}
	have := map[string]github.Artifact{}
	for _, a := range kept {
		if !a.Expired {
			have[a.Name] = a
		}
	}
	for _, name := range job.recipe.Names(job.version()) {
		if a, ok := have[name]; ok {
			files = append(files, a)
		} else {
			missing = append(missing, name)
		}
	}
	if missing != nil {
		files = nil
	}
	return files, missing, nil
}

// followGitHub waits for a build to pass, and says what it is doing.
func (s *ReleaseService) followGitHub(ctx context.Context, job *buildJob, b github.Build, print func(string)) error {
	said := map[int64]string{}
	begun, told, lost := time.Now(), false, 0
	for {
		now, err := s.github.Build(ctx, job.repo, b.ID)
		var jobs []github.Job
		if err == nil {
			jobs, err = s.github.Jobs(ctx, job.repo, b.ID)
		}
		switch {
		case ctx.Err() != nil:
			return ctx.Err()
		case err != nil:
			if lost++; lost == 6 { // a short break in the connection doesn't matter
				return err
			}
		default:
			lost = 0
			busy := false
			for _, j := range jobs {
				what := j.State
				if what == "running" {
					busy = true
					for _, step := range j.Steps {
						if step.State == "running" {
							what = step.Name
						}
					}
				}
				if what == "waiting" {
					what = "waiting for a machine"
				}
				if said[j.ID] != what && what != "skipped" {
					said[j.ID] = what
					print(j.Name + ": " + what)
				}
			}
			switch now.State {
			case "passed":
				return nil
			case "running", "waiting":
			default:
				return errors.New("GitHub's build didn't pass. The Builds page shows what went wrong. Use GitHub again to start one just for this system, or build it on your own computer.")
			}
			if busy {
				begun = time.Now()
			} else if !told && time.Since(begun) > machineWait {
				told = true
				print("GitHub has no machine free yet. You can keep waiting, or stop this and build it on your own computer.")
			}
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(lookAgain):
		}
	}
}
