package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"sync"

	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/vxpzr/slipstream/internal/git"
)

const maxRecents = 12

// RepoService is everything the interface can ask the Go side to do. Each call
// names its repository, so a slow reply can never land on the wrong one.
type RepoService struct {
	app     *application.App
	initial string

	mu          sync.Mutex
	open        map[string]*git.Repo
	recents     []RepoInfo
	clone       CloneState
	cancelClone context.CancelFunc // set while cloning

	reopen func() bool // whether to open the last repository at launch
}

type RepoInfo struct {
	Path string `json:"path"`
	Name string `json:"name"`
}

func NewRepoService(initial string, reopen func() bool) *RepoService {
	s := &RepoService{initial: initial, reopen: reopen, open: map[string]*git.Repo{}, recents: []RepoInfo{}}
	if data, err := os.ReadFile(configFile("recents.json")); err == nil {
		if err := json.Unmarshal(data, &s.recents); err != nil {
			log.Printf("ignoring unreadable recent repositories: %v", err)
			s.recents = []RepoInfo{}
		}
	}
	return s
}

// InitialRepo is the repository to show at launch: the one named on the command
// line, or else the last one used. It is nil when there is neither.
func (s *RepoService) InitialRepo(ctx context.Context) (*RepoInfo, error) {
	if s.initial != "" {
		return s.OpenRepo(ctx, s.initial)
	}
	if !s.reopen() {
		return nil, nil
	}
	for _, r := range s.Recents() {
		if info, err := s.OpenRepo(ctx, r.Path); err == nil {
			return info, nil
		}
	}
	return nil, nil
}

func (s *RepoService) Recents() []RepoInfo {
	s.mu.Lock()
	defer s.mu.Unlock()
	return slices.Clone(s.recents)
}

// load gets a repository ready for use without showing it to the user.
func (s *RepoService) load(ctx context.Context, dir string) (*git.Repo, error) {
	if r, err := s.repo(dir); err == nil {
		return r, nil
	}
	repo, err := git.Open(ctx, dir)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.open[repo.Path] == nil {
		s.open[repo.Path] = repo
	}
	return s.open[repo.Path], nil
}

func (s *RepoService) OpenRepo(ctx context.Context, dir string) (*RepoInfo, error) {
	repo, err := git.Open(ctx, dir)
	if err != nil {
		return nil, err
	}
	info := RepoInfo{Path: repo.Path, Name: path.Base(filepath.ToSlash(repo.Path))}

	s.mu.Lock()
	defer s.mu.Unlock()
	if s.open[repo.Path] == nil {
		s.open[repo.Path] = repo
	}
	s.recents = slices.DeleteFunc(s.recents, func(r RepoInfo) bool { return r.Path == info.Path })
	s.recents = slices.Insert(s.recents, 0, info)
	s.recents = s.recents[:min(len(s.recents), maxRecents)]
	if err := s.saveRecents(); err != nil {
		log.Printf("could not save recent repositories: %v", err)
	}
	return &info, nil
}

// Forget takes a repository off the list, and leaves its files alone. It returns where
// it was, for Remember.
func (s *RepoService) Forget(path string) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	at := slices.IndexFunc(s.recents, func(r RepoInfo) bool { return r.Path == path })
	if at >= 0 {
		s.recents = slices.Delete(slices.Clone(s.recents), at, at+1)
	}
	return at, s.saveRecents()
}

// Remember undoes Forget.
func (s *RepoService) Remember(repo RepoInfo, at int) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if slices.ContainsFunc(s.recents, func(r RepoInfo) bool { return r.Path == repo.Path }) {
		return nil
	}
	s.recents = slices.Insert(slices.Clone(s.recents), min(max(at, 0), len(s.recents)), repo)
	return s.saveRecents()
}

// listed finds a folder among the repositories in the list, or returns nil.
func (s *RepoService) listed(folder string) *RepoInfo {
	for _, r := range s.Recents() {
		if samePath(filepath.Clean(filepath.FromSlash(r.Path)), filepath.Clean(filepath.FromSlash(folder))) {
			return &r
		}
	}
	return nil
}

// ShowFolder opens a listed repository in Finder or File Explorer.
func (s *RepoService) ShowFolder(path string) error {
	if s.listed(path) == nil {
		return errors.New("That repository is not on the list.")
	}
	if !exists(path) {
		return errors.New("That folder is no longer there.")
	}
	return s.app.Env.OpenFileManager(filepath.FromSlash(path), false)
}

// WebPage is a repository's address on GitHub, or nothing if it isn't there.
func (s *RepoService) WebPage(ctx context.Context, path string) string {
	repo, err := s.load(ctx, path)
	if err != nil {
		return ""
	}
	slug, err := repo.GitHub(ctx)
	if err != nil || slug == nil {
		return ""
	}
	return "https://github.com/" + slug.Owner + "/" + slug.Name
}

func (s *RepoService) saveRecents() error { return saveConfig("recents.json", s.recents) }

// PickRepo shows the system folder picker. It returns nil if the user cancels.
func (s *RepoService) PickRepo(ctx context.Context) (*RepoInfo, error) {
	dir, err := s.app.Dialog.OpenFile().
		CanChooseDirectories(true).
		CanChooseFiles(false).
		SetTitle("Open a repository").
		PromptForSingleSelection()
	if err != nil {
		return nil, err
	}
	if dir == "" {
		return nil, nil
	}
	return s.OpenRepo(ctx, dir)
}

func (s *RepoService) repo(path string) (*git.Repo, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if r := s.open[path]; r != nil {
		return r, nil
	}
	return nil, errors.New("that repository is not open")
}

func with[T any](s *RepoService, path string, fn func(*git.Repo) (T, error)) (T, error) {
	r, err := s.repo(path)
	if err != nil {
		var zero T
		return zero, err
	}
	return fn(r)
}

func (s *RepoService) do(path string, fn func(*git.Repo) error) error {
	r, err := s.repo(path)
	if err != nil {
		return err
	}
	return fn(r)
}

// step is with, for things that may move branches. It adds them to the timeline.
func step[T any](ctx context.Context, s *RepoService, path, kind, title string, fn func(*git.Repo) (T, error)) (out T, err error) {
	r, err := s.repo(path)
	if err != nil {
		return out, err
	}
	err = r.Step(ctx, kind, title, func() error {
		out, err = fn(r)
		return err
	})
	return out, err
}

func (s *RepoService) doStep(ctx context.Context, path, kind, title string, fn func(*git.Repo) error) error {
	r, err := s.repo(path)
	if err != nil {
		return err
	}
	return r.Step(ctx, kind, title, func() error { return fn(r) })
}

func quote(text string) string { return "“" + strings.TrimSpace(text) + "”" }

// Timeline lists what happened in a repository, newest first.
func (s *RepoService) Timeline(ctx context.Context, repo string) ([]git.Step, error) {
	return with(s, repo, func(r *git.Repo) ([]git.Step, error) { return r.Timeline(ctx) })
}

func (s *RepoService) Before(ctx context.Context, repo, id string) (*git.Return, error) {
	return with(s, repo, func(r *git.Repo) (*git.Return, error) { return r.Before(ctx, id) })
}

func (s *RepoService) GoBack(ctx context.Context, repo, id string) (string, error) {
	return with(s, repo, func(r *git.Repo) (string, error) { return r.GoBack(ctx, id) })
}

// CheckStaged looks for things that may not belong in the next commit.
func (s *RepoService) CheckStaged(ctx context.Context, repo string) ([]git.Finding, error) {
	return with(s, repo, func(r *git.Repo) ([]git.Finding, error) { return r.CheckStaged(ctx) })
}

func (s *RepoService) Status(ctx context.Context, repo string) (*git.Status, error) {
	return with(s, repo, func(r *git.Repo) (*git.Status, error) { return r.Status(ctx) })
}

func (s *RepoService) Diff(ctx context.Context, repo string, file git.File, staged bool, known string) (*git.Diff, error) {
	return with(s, repo, func(r *git.Repo) (*git.Diff, error) { return r.Diff(ctx, file, staged, known) })
}

func (s *RepoService) Stage(ctx context.Context, repo string, paths []string) error {
	return s.do(repo, func(r *git.Repo) error { return r.Stage(ctx, paths) })
}

func (s *RepoService) Unstage(ctx context.Context, repo string, paths []string) error {
	return s.do(repo, func(r *git.Repo) error { return r.Unstage(ctx, paths) })
}

func (s *RepoService) StageLines(ctx context.Context, repo string, file git.File, staged bool, tag string, lines []int) error {
	return s.do(repo, func(r *git.Repo) error { return r.StageLines(ctx, file, staged, tag, lines) })
}

func (s *RepoService) Discard(ctx context.Context, repo string, files []git.File) (string, error) {
	return with(s, repo, func(r *git.Repo) (string, error) {
		id, err := r.Discard(ctx, files)
		if err == nil {
			what := fmt.Sprintf("%d files", len(files))
			if len(files) == 1 {
				what = files[0].Path
			}
			r.NoteDiscard(id, "Discarded changes to "+what)
		}
		return id, err
	})
}

// Ignore adds files to .gitignore. What is "kind" for all files with the same ending,
// "folder" for all in the same folder, or empty for only these.
func (s *RepoService) Ignore(ctx context.Context, repo string, paths []string, what string) (*git.Ignored, error) {
	return with(s, repo, func(r *git.Repo) (*git.Ignored, error) { return r.Ignore(ctx, paths, what) })
}

func (s *RepoService) UndoIgnore(ctx context.Context, repo string, done git.Ignored) error {
	return s.do(repo, func(r *git.Repo) error { return r.UndoIgnore(ctx, done) })
}

func (s *RepoService) DiscardLines(ctx context.Context, repo string, file git.File, tag string, lines []int) (string, error) {
	return with(s, repo, func(r *git.Repo) (string, error) {
		id, err := r.DiscardLines(ctx, file, tag, lines)
		if err == nil {
			r.NoteDiscard(id, "Discarded lines in "+file.Path)
		}
		return id, err
	})
}

func (s *RepoService) UndoDiscard(repo, id string) (int, error) {
	return with(s, repo, func(r *git.Repo) (int, error) { return r.UndoDiscard(id) })
}

func (s *RepoService) Stashes(ctx context.Context, repo string) ([]git.Stash, error) {
	return with(s, repo, func(r *git.Repo) ([]git.Stash, error) { return r.Stashes(ctx) })
}

func (s *RepoService) StashFiles(ctx context.Context, repo string, stash git.Stash) ([]git.File, error) {
	return with(s, repo, func(r *git.Repo) ([]git.File, error) { return r.StashFiles(ctx, stash) })
}

func (s *RepoService) StashDiff(ctx context.Context, repo string, stash git.Stash, file git.File) (*git.Diff, error) {
	return with(s, repo, func(r *git.Repo) (*git.Diff, error) { return r.StashDiff(ctx, stash, file) })
}

func (s *RepoService) StashSave(ctx context.Context, repo, message string) error {
	return s.do(repo, func(r *git.Repo) error { return r.StashSave(ctx, message) })
}

func (s *RepoService) StashRestore(ctx context.Context, repo, hash string) error {
	return s.do(repo, func(r *git.Repo) error { return r.StashRestore(ctx, hash) })
}

func (s *RepoService) StashDrop(ctx context.Context, repo string, stash git.Stash) error {
	return s.do(repo, func(r *git.Repo) error {
		err := r.StashDrop(ctx, stash.Hash)
		if err == nil {
			r.NoteStashDrop(stash)
		}
		return err
	})
}

func (s *RepoService) StashKeep(ctx context.Context, repo string, stash git.Stash) error {
	return s.do(repo, func(r *git.Repo) error { return r.StashKeep(ctx, stash) })
}

func (s *RepoService) Commit(ctx context.Context, repo, summary, body string) (string, error) {
	return step(ctx, s, repo, "commit", "Committed "+quote(summary), func(r *git.Repo) (string, error) { return r.Commit(ctx, summary, body) })
}

func (s *RepoService) UndoCommit(ctx context.Context, repo, hash string) error {
	return s.do(repo, func(r *git.Repo) error {
		title := "Undid " + quote(r.Subject(ctx, hash))
		return r.Step(ctx, "uncommit", title, func() error { return r.UndoCommit(ctx, hash) })
	})
}

func (s *RepoService) Tidyable(ctx context.Context, repo string) (*git.TidyList, error) {
	return with(s, repo, func(r *git.Repo) (*git.TidyList, error) { return r.Tidyable(ctx) })
}

func (s *RepoService) CheckTidy(ctx context.Context, repo, head string, groups []git.TidyGroup) (*git.TidyProblem, error) {
	return with(s, repo, func(r *git.Repo) (*git.TidyProblem, error) { return r.CheckTidy(ctx, head, groups) })
}

func (s *RepoService) Tidy(ctx context.Context, repo, head string, groups []git.TidyGroup) error {
	return s.doStep(ctx, repo, "tidy", "Tidied commits", func(r *git.Repo) error { return r.Tidy(ctx, head, groups) })
}

func (s *RepoService) Log(ctx context.Context, repo string, all bool, skip, limit int) ([]git.Commit, error) {
	return with(s, repo, func(r *git.Repo) ([]git.Commit, error) { return r.Log(ctx, all, skip, limit) })
}

// Search looks for commits on every branch by what was written about them or, with
// code, by the lines they changed.
func (s *RepoService) Search(ctx context.Context, repo, text string, code bool) (*git.Found, error) {
	return with(s, repo, func(r *git.Repo) (*git.Found, error) { return r.Search(ctx, text, code) })
}

func (s *RepoService) FoundIn(ctx context.Context, repo, hash, text string, code bool) (string, error) {
	return with(s, repo, func(r *git.Repo) (string, error) { return r.FoundIn(ctx, hash, text, code) })
}

func (s *RepoService) Picture(ctx context.Context, repo, path, blob string) (*git.Picture, error) {
	return with(s, repo, func(r *git.Repo) (*git.Picture, error) { return r.Picture(ctx, path, blob) })
}

func (s *RepoService) CommitFiles(ctx context.Context, repo, hash string) ([]git.File, error) {
	return with(s, repo, func(r *git.Repo) ([]git.File, error) { return r.CommitFiles(ctx, hash) })
}

func (s *RepoService) CommitDiff(ctx context.Context, repo, hash string, file git.File) (*git.Diff, error) {
	return with(s, repo, func(r *git.Repo) (*git.Diff, error) { return r.CommitDiff(ctx, hash, file) })
}

func (s *RepoService) Branches(ctx context.Context, repo string) ([]git.Branch, error) {
	return with(s, repo, func(r *git.Repo) ([]git.Branch, error) {
		r.Notice(ctx) // the interface asks for these whenever something has moved
		return r.Branches(ctx)
	})
}

func (s *RepoService) SwitchBranch(ctx context.Context, repo, name string, remote bool) error {
	return s.doStep(ctx, repo, "switch", "Switched to "+name, func(r *git.Repo) error { return r.SwitchBranch(ctx, name, remote) })
}

func (s *RepoService) CreateBranch(ctx context.Context, repo, name string) error {
	return s.doStep(ctx, repo, "branch", "Created "+name, func(r *git.Repo) error { return r.CreateBranch(ctx, name) })
}

func (s *RepoService) BranchFrom(ctx context.Context, repo, name, hash string) error {
	return s.doStep(ctx, repo, "branch", "Created "+name, func(r *git.Repo) error { return r.BranchFrom(ctx, name, hash) })
}

func (s *RepoService) RenameBranch(ctx context.Context, repo, from, to string) (string, error) {
	return step(ctx, s, repo, "branch", "Renamed "+from+" to "+to, func(r *git.Repo) (string, error) { return r.RenameBranch(ctx, from, to) })
}

func (s *RepoService) BranchInfo(ctx context.Context, repo, name string) (*git.BranchInfo, error) {
	return with(s, repo, func(r *git.Repo) (*git.BranchInfo, error) { return r.BranchInfo(ctx, name) })
}

func (s *RepoService) DeleteBranch(ctx context.Context, repo, name string) error {
	return s.doStep(ctx, repo, "branch", "Deleted "+name, func(r *git.Repo) error { return r.DeleteBranch(ctx, name) })
}

func (s *RepoService) DeleteUpstream(ctx context.Context, repo, name string) error {
	return s.do(repo, func(r *git.Repo) error { return r.DeleteUpstream(ctx, name) })
}

func (s *RepoService) CommitInfo(ctx context.Context, repo, hash string) (*git.Commit, error) {
	return with(s, repo, func(r *git.Repo) (*git.Commit, error) { return r.CommitInfo(ctx, hash) })
}

// aboutCommit is a step whose title names a commit.
func aboutCommit[T any](ctx context.Context, s *RepoService, repo, kind, verb, hash, rest string, fn func(*git.Repo) (T, error)) (T, error) {
	r, err := s.repo(repo)
	if err != nil {
		var zero T
		return zero, err
	}
	return step(ctx, s, repo, kind, verb+" "+quote(r.Subject(ctx, hash))+rest, fn)
}

func (s *RepoService) Revert(ctx context.Context, repo, hash string) (*git.Outcome, error) {
	return aboutCommit(ctx, s, repo, "revert", "Reverted", hash, "", func(r *git.Repo) (*git.Outcome, error) { return r.Revert(ctx, hash) })
}

func (s *RepoService) Pick(ctx context.Context, repo, hash string) (*git.Outcome, error) {
	return aboutCommit(ctx, s, repo, "copy", "Copied", hash, " here", func(r *git.Repo) (*git.Outcome, error) { return r.Pick(ctx, hash) })
}

func (s *RepoService) CopyTo(ctx context.Context, repo, hash, branch string) (bool, error) {
	return aboutCommit(ctx, s, repo, "copy", "Copied", hash, " to "+branch, func(r *git.Repo) (bool, error) { return r.CopyTo(ctx, hash, branch) })
}

func (s *RepoService) Tag(ctx context.Context, repo, name, hash string) error {
	return s.do(repo, func(r *git.Repo) error { return r.Tag(ctx, name, hash) })
}

func (s *RepoService) DeleteTag(ctx context.Context, repo, name string) (string, error) {
	return with(s, repo, func(r *git.Repo) (string, error) { return r.DeleteTag(ctx, name) })
}

func (s *RepoService) RestoreTag(ctx context.Context, repo, name, was string) error {
	return s.do(repo, func(r *git.Repo) error { return r.RestoreTag(ctx, name, was) })
}

func (s *RepoService) PushTag(ctx context.Context, repo, name string) error {
	return s.do(repo, func(r *git.Repo) error { return r.PushTag(ctx, name) })
}

func (s *RepoService) Blame(ctx context.Context, repo, hash, path string) (*git.Blame, error) {
	return with(s, repo, func(r *git.Repo) (*git.Blame, error) { return r.Blame(ctx, hash, path) })
}

func (s *RepoService) Fetch(ctx context.Context, repo string) error {
	return s.do(repo, func(r *git.Repo) error { return r.Fetch(ctx) })
}

func (s *RepoService) Pull(ctx context.Context, repo string) error {
	return s.doStep(ctx, repo, "pull", "Pulled", func(r *git.Repo) error { return r.Pull(ctx) })
}

func (s *RepoService) PullWith(ctx context.Context, repo string, rebase bool) (*git.Outcome, error) {
	return step(ctx, s, repo, "pull", "Pulled", func(r *git.Repo) (*git.Outcome, error) { return r.PullWith(ctx, rebase) })
}

func (s *RepoService) Merge(ctx context.Context, repo, name string, remote bool) (*git.Outcome, error) {
	return step(ctx, s, repo, "merge", "Merged "+name, func(r *git.Repo) (*git.Outcome, error) { return r.Merge(ctx, name, remote) })
}

func (s *RepoService) Rebase(ctx context.Context, repo, name string, remote bool) (*git.Outcome, error) {
	return step(ctx, s, repo, "rebase", "Rebased onto "+name, func(r *git.Repo) (*git.Outcome, error) { return r.Rebase(ctx, name, remote) })
}

func (s *RepoService) Compare(ctx context.Context, repo, name string, remote bool) (*git.Distance, error) {
	return with(s, repo, func(r *git.Repo) (*git.Distance, error) { return r.Compare(ctx, name, remote) })
}

func (s *RepoService) Continue(ctx context.Context, repo string) (*git.Outcome, error) {
	r, err := s.repo(repo)
	if err != nil {
		return nil, err
	}
	kind := r.Operation()
	return step(ctx, s, repo, kind, "Finished a "+kind, func(r *git.Repo) (*git.Outcome, error) { return r.Continue(ctx) })
}

func (s *RepoService) Abort(ctx context.Context, repo string) error {
	return s.do(repo, func(r *git.Repo) error { return r.Abort(ctx) })
}

// PlanBisect says what looking for the commit that broke something would take, given one
// where it still worked.
func (s *RepoService) PlanBisect(ctx context.Context, repo, good string) (*git.BisectPlan, error) {
	return with(s, repo, func(r *git.Repo) (*git.BisectPlan, error) { return r.PlanBisect(ctx, good) })
}

func (s *RepoService) StartBisect(ctx context.Context, repo, good string) error {
	return s.do(repo, func(r *git.Repo) error { return r.StartBisect(ctx, good) })
}

func (s *RepoService) AnswerBisect(ctx context.Context, repo, hash, answer string) error {
	return s.do(repo, func(r *git.Repo) error { return r.AnswerBisect(ctx, hash, answer) })
}

func (s *RepoService) UndoAnswer(ctx context.Context, repo string) error {
	return s.do(repo, func(r *git.Repo) error { return r.UndoAnswer(ctx) })
}

func (s *RepoService) UndoMove(ctx context.Context, repo, before, after string) error {
	return s.doStep(ctx, repo, "other", "Undid a merge, rebase or pull", func(r *git.Repo) error { return r.UndoMove(ctx, before, after) })
}

func (s *RepoService) Rewritten(ctx context.Context, repo string) (*git.Rewrite, error) {
	return with(s, repo, func(r *git.Repo) (*git.Rewrite, error) { return r.Rewritten(ctx) })
}

func (s *RepoService) ReplaceRemote(ctx context.Context, repo string) error {
	return s.do(repo, func(r *git.Repo) error { return r.ReplaceRemote(ctx) })
}

func (s *RepoService) Conflict(ctx context.Context, repo, file string) (*git.Conflict, error) {
	return with(s, repo, func(r *git.Repo) (*git.Conflict, error) { return r.Conflict(ctx, file) })
}

func (s *RepoService) Resolve(ctx context.Context, repo, file, tag string, choices []string) error {
	return s.do(repo, func(r *git.Repo) error { return r.Resolve(ctx, file, tag, choices) })
}

func (s *RepoService) ResolveWhole(ctx context.Context, repo, file string, theirs bool) error {
	return s.do(repo, func(r *git.Repo) error { return r.ResolveWhole(ctx, file, theirs) })
}

func (s *RepoService) Unresolve(ctx context.Context, repo, file string) error {
	return s.do(repo, func(r *git.Repo) error { return r.Unresolve(ctx, file) })
}

func (s *RepoService) Push(ctx context.Context, repo string) error {
	return s.do(repo, func(r *git.Repo) error { return r.Push(ctx) })
}
