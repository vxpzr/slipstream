package app

import (
	"context"
	"errors"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"

	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/vxpzr/slipstream/internal/git"
	"github.com/vxpzr/slipstream/internal/github"
)

// ReleaseService makes and publishes releases on GitHub.
type ReleaseService struct {
	app    *application.App
	repos  *RepoService
	github *github.Client
	emit   func(event string, data any)

	others computers
	window application.Window

	mu    sync.Mutex
	jobs  map[string]*buildJob // the last build for each system, or the one that is going
	guest *guestBuild          // the last one for a paired computer
	here  string               // the system to be, in tests
}

func (s *ReleaseService) List(ctx context.Context, repo git.Slug) (*github.ReleaseList, error) {
	return s.github.Releases(ctx, repo)
}

// ReleaseStart is what a new release begins with. The user can change all of it.
type ReleaseStart struct {
	Source *git.ReleaseSource `json:"source"`
	Tag    string             `json:"tag"`
	Notes  string             `json:"notes"`
}

// Start suggests the next version after last, which is empty for a first release.
func (s *ReleaseService) Start(ctx context.Context, path, last string) (*ReleaseStart, error) {
	return with(s.repos, path, func(r *git.Repo) (*ReleaseStart, error) {
		source, err := r.ReleaseSource(ctx)
		if err != nil {
			return nil, err
		}
		out := &ReleaseStart{Source: source, Tag: nextTag(last, source.Changelog)}
		out.Notes, err = releaseNotes(ctx, r, source, out.Tag, last)
		return out, err
	})
}

// Notes suggests the notes for a version: its part of the changelog, or else the commits.
func (s *ReleaseService) Notes(ctx context.Context, path, tag, last string) (string, error) {
	return with(s.repos, path, func(r *git.Repo) (string, error) {
		source, err := r.ReleaseSource(ctx)
		if err != nil {
			return "", err
		}
		return releaseNotes(ctx, r, source, tag, last)
	})
}

func releaseNotes(ctx context.Context, r *git.Repo, source *git.ReleaseSource, tag, last string) (string, error) {
	if notes := changelogPart(source.Changelog, tag); notes != "" {
		return notes, nil
	}
	subjects, err := r.SubjectsSince(ctx, last, source.Commit)
	if err != nil || len(subjects) == 0 {
		return "", err
	}
	return "- " + strings.Join(subjects, "\n- ") + "\n", nil
}

var versionHeading = regexp.MustCompile(`^##\s+\[?v?([0-9][^\]\s]*|[Uu]nreleased)\]?`)

// changelogPart is what a changelog says about a version, or about what isn't released yet.
func changelogPart(text, tag string) string {
	want := strings.TrimPrefix(tag, "v")
	parts := map[string][]string{}
	at := ""
	for line := range strings.Lines(text) {
		line = strings.TrimRight(line, "\r\n")
		if strings.HasPrefix(line, "## ") {
			at = ""
			if m := versionHeading.FindStringSubmatch(line); m != nil {
				at = strings.ToLower(m[1])
			}
		} else if at != "" {
			parts[at] = append(parts[at], line)
		}
	}
	for _, version := range []string{strings.ToLower(want), "unreleased"} {
		if part := strings.TrimSpace(strings.Join(parts[version], "\n")); part != "" {
			return part + "\n"
		}
	}
	return ""
}

// nextTag is the version the changelog is about if it's newer, or else one step on.
func nextTag(last, changelog string) string {
	prefix := "v"
	if last != "" && !strings.HasPrefix(last, "v") {
		prefix = ""
	}
	parts, known := versionParts(last)
	for line := range strings.Lines(changelog) {
		m := versionHeading.FindStringSubmatch(line)
		if m == nil || strings.EqualFold(m[1], "unreleased") {
			continue
		}
		if _, ok := versionParts(m[1]); ok && (last == "" || newerThan(m[1], last)) {
			return prefix + m[1]
		}
		break
	}
	switch {
	case last == "":
		return "v0.1.0"
	case !known:
		return ""
	}
	return prefix + strconv.Itoa(parts[0]) + "." + strconv.Itoa(parts[1]) + "." + strconv.Itoa(parts[2]+1)
}

func (s *ReleaseService) TagCommit(ctx context.Context, repo git.Slug, tag string) (string, error) {
	return s.github.TagCommit(ctx, repo, tag)
}

func (s *ReleaseService) Save(ctx context.Context, repo git.Slug, e github.ReleaseEdit) (*github.Release, error) {
	return s.github.SaveRelease(ctx, repo, e)
}

func (s *ReleaseService) Publish(ctx context.Context, repo git.Slug, seen github.Release) error {
	if s.building(seen.ID) {
		return errors.New("Wait until the build is done, or stop it.")
	}
	return s.github.PublishRelease(ctx, repo, seen)
}

func (s *ReleaseService) DeleteDraft(ctx context.Context, repo git.Slug, id int64) error {
	if s.building(id) {
		return errors.New("Wait until the build is done, or stop it.")
	}
	return s.github.DeleteDraft(ctx, repo, id)
}

func (s *ReleaseService) RemoveFile(ctx context.Context, repo git.Slug, file int64) error {
	return s.github.DeleteReleaseFile(ctx, repo, file)
}

// Sending is how far the files that are being added have got.
type Sending struct {
	Release int64  `json:"release"`
	Name    string `json:"name"`
	Percent int    `json:"percent"`
	Number  int    `json:"number"`
	Of      int    `json:"of"`
}

// AddFiles asks for files and sends them to a release. The files are only ever chosen
// in the system's own window, so nothing else can send one. It returns how many went.
func (s *ReleaseService) AddFiles(ctx context.Context, repo git.Slug, release int64) (int, error) {
	files, err := s.pickFiles()
	if err != nil {
		return 0, err
	}
	for i, file := range files {
		state := Sending{Release: release, Name: filepath.Base(file), Number: i + 1, Of: len(files)}
		s.emit("release-file", state)
		err := s.github.UploadFile(ctx, repo, release, file, func(percent int) {
			state.Percent = percent
			s.emit("release-file", state)
		})
		if errors.Is(err, context.Canceled) {
			return i, nil
		}
		if err != nil {
			return i, err
		}
	}
	return len(files), nil
}

func (s *ReleaseService) pickFiles() ([]string, error) {
	return s.app.Dialog.OpenFile().CanChooseFiles(true).SetTitle("Add files to the release").PromptForMultipleSelection()
}
