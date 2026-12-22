package main

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"os"
	"path"
	"path/filepath"
	"slices"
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

// ShowFolder opens a listed repository in Finder or File Explorer.
func (s *RepoService) ShowFolder(path string) error {
	if !slices.ContainsFunc(s.Recents(), func(r RepoInfo) bool { return r.Path == path }) {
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
	return with(s, repo, func(r *git.Repo) (string, error) { return r.Discard(ctx, files) })
}

func (s *RepoService) DiscardLines(ctx context.Context, repo string, file git.File, tag string, lines []int) (string, error) {
	return with(s, repo, func(r *git.Repo) (string, error) { return r.DiscardLines(ctx, file, tag, lines) })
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

func (s *RepoService) StashDrop(ctx context.Context, repo, hash string) error {
	return s.do(repo, func(r *git.Repo) error { return r.StashDrop(ctx, hash) })
}

func (s *RepoService) StashKeep(ctx context.Context, repo string, stash git.Stash) error {
	return s.do(repo, func(r *git.Repo) error { return r.StashKeep(ctx, stash) })
}

func (s *RepoService) Commit(ctx context.Context, repo, summary, body string) (string, error) {
	return with(s, repo, func(r *git.Repo) (string, error) { return r.Commit(ctx, summary, body) })
}

func (s *RepoService) UndoCommit(ctx context.Context, repo, hash string) error {
	return s.do(repo, func(r *git.Repo) error { return r.UndoCommit(ctx, hash) })
}

func (s *RepoService) Log(ctx context.Context, repo string, skip, limit int) ([]git.Commit, error) {
	return with(s, repo, func(r *git.Repo) ([]git.Commit, error) { return r.Log(ctx, skip, limit) })
}

func (s *RepoService) CommitFiles(ctx context.Context, repo, hash string) ([]git.File, error) {
	return with(s, repo, func(r *git.Repo) ([]git.File, error) { return r.CommitFiles(ctx, hash) })
}

func (s *RepoService) CommitDiff(ctx context.Context, repo, hash string, file git.File) (*git.Diff, error) {
	return with(s, repo, func(r *git.Repo) (*git.Diff, error) { return r.CommitDiff(ctx, hash, file) })
}

func (s *RepoService) Branches(ctx context.Context, repo string) ([]git.Branch, error) {
	return with(s, repo, func(r *git.Repo) ([]git.Branch, error) { return r.Branches(ctx) })
}

func (s *RepoService) SwitchBranch(ctx context.Context, repo, name string, remote bool) error {
	return s.do(repo, func(r *git.Repo) error { return r.SwitchBranch(ctx, name, remote) })
}

func (s *RepoService) CreateBranch(ctx context.Context, repo, name string) error {
	return s.do(repo, func(r *git.Repo) error { return r.CreateBranch(ctx, name) })
}

func (s *RepoService) Fetch(ctx context.Context, repo string) error {
	return s.do(repo, func(r *git.Repo) error { return r.Fetch(ctx) })
}

func (s *RepoService) Pull(ctx context.Context, repo string) error {
	return s.do(repo, func(r *git.Repo) error { return r.Pull(ctx) })
}

func (s *RepoService) PullWith(ctx context.Context, repo string, rebase bool) (*git.Outcome, error) {
	return with(s, repo, func(r *git.Repo) (*git.Outcome, error) { return r.PullWith(ctx, rebase) })
}

func (s *RepoService) Merge(ctx context.Context, repo, name string, remote bool) (*git.Outcome, error) {
	return with(s, repo, func(r *git.Repo) (*git.Outcome, error) { return r.Merge(ctx, name, remote) })
}

func (s *RepoService) Rebase(ctx context.Context, repo, name string, remote bool) (*git.Outcome, error) {
	return with(s, repo, func(r *git.Repo) (*git.Outcome, error) { return r.Rebase(ctx, name, remote) })
}

func (s *RepoService) Compare(ctx context.Context, repo, name string, remote bool) (*git.Distance, error) {
	return with(s, repo, func(r *git.Repo) (*git.Distance, error) { return r.Compare(ctx, name, remote) })
}

func (s *RepoService) Continue(ctx context.Context, repo string) (*git.Outcome, error) {
	return with(s, repo, func(r *git.Repo) (*git.Outcome, error) { return r.Continue(ctx) })
}

func (s *RepoService) Abort(ctx context.Context, repo string) error {
	return s.do(repo, func(r *git.Repo) error { return r.Abort(ctx) })
}

func (s *RepoService) UndoMove(ctx context.Context, repo, before, after string) error {
	return s.do(repo, func(r *git.Repo) error { return r.UndoMove(ctx, before, after) })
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
