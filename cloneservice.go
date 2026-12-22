package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"

	"github.com/vxpzr/slipstream/internal/git"
)

// CloneState is how far a clone has got.
type CloneState struct {
	Step    string `json:"step"`
	Percent int    `json:"percent"`
}

func (s *RepoService) CloneName(address string) (string, error) {
	_, name, err := git.CloneSource(address)
	return name, err
}

// CloneFolder suggests where to put a new clone: next to the last repository used.
func (s *RepoService) CloneFolder() string {
	for _, r := range s.Recents() {
		parent := filepath.Dir(filepath.FromSlash(r.Path))
		if info, err := os.Stat(parent); err == nil && info.IsDir() {
			return parent
		}
	}
	home, _ := os.UserHomeDir()
	return home
}

// PickFolder shows the system folder picker. It returns nothing if the user cancels.
func (s *RepoService) PickFolder(start string) (string, error) {
	return s.app.Dialog.OpenFile().
		CanChooseDirectories(true).CanChooseFiles(false).CanCreateDirectories(true).
		SetTitle("Choose where to put it").SetDirectory(start).PromptForSingleSelection()
}

// newFolder is where something called name goes inside parent.
func newFolder(parent, name string) (string, error) {
	name = strings.TrimSpace(name)
	if name == "" || name == "." || name == ".." || strings.ContainsAny(name, `/\:*?"<>|`) || !filepath.IsLocal(name) {
		return "", errors.New("That folder name can't be used.")
	}
	if !filepath.IsAbs(parent) {
		return "", errors.New("Choose a folder to put it in.")
	}
	return filepath.Join(parent, name), nil
}

// Create makes a new repository, or turns a folder that has files into one, and opens it.
func (s *RepoService) Create(ctx context.Context, parent, name string, readme bool, ignore string) (*RepoInfo, error) {
	dir, err := newFolder(parent, name)
	if err != nil {
		return nil, err
	}
	if err := git.Init(ctx, dir, readme, ignore); err != nil {
		return nil, err
	}
	return s.OpenRepo(ctx, dir)
}

// IgnoreKinds lists the kinds of project that Create has a .gitignore for.
func (s *RepoService) IgnoreKinds() []string { return git.IgnoreKinds() }

// Clone copies a repository into a new folder and opens it. There is only one at a
// time. It returns nil if it was cancelled.
func (s *RepoService) Clone(ctx context.Context, address, parent, name string) (*RepoInfo, error) {
	dir, err := newFolder(parent, name)
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	s.mu.Lock()
	if s.cancelClone != nil {
		s.mu.Unlock()
		return nil, errors.New("Another repository is still being cloned.")
	}
	s.cancelClone, s.clone = cancel, CloneState{Step: "Connecting"}
	s.mu.Unlock()
	defer func() {
		s.mu.Lock()
		s.cancelClone = nil
		s.mu.Unlock()
	}()

	err = git.Clone(ctx, address, dir, func(step string, percent int) {
		s.mu.Lock()
		s.clone = CloneState{Step: step, Percent: percent}
		s.mu.Unlock()
	})
	if errors.Is(err, context.Canceled) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	return s.OpenRepo(ctx, dir)
}

func (s *RepoService) CloneProgress() CloneState {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.clone
}

func (s *RepoService) CancelClone() {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.cancelClone != nil {
		s.cancelClone()
	}
}
