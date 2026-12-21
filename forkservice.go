package main

import (
	"context"
	"errors"
	"strings"

	"github.com/vxpzr/slipstream/internal/git"
)

func (s *PullService) mine(repo git.Slug) (bool, error) {
	user, err := s.github.CurrentUser()
	if err != nil {
		return false, err
	}
	if user == nil {
		return false, errors.New("Sign in to GitHub first.")
	}
	return strings.EqualFold(user.Login, repo.Owner), nil
}

// ForkFrom returns the repository that forking this folder would copy, or explains
// why it can't be forked.
func (s *PullService) ForkFrom(ctx context.Context, path string) (*git.Slug, error) {
	from, err := with(s.repos, path, func(r *git.Repo) (*git.Slug, error) { return r.ForkFrom(ctx) })
	if err != nil {
		return nil, err
	}
	if mine, err := s.mine(*from); err != nil {
		return nil, err
	} else if mine {
		return nil, errors.New("This repository is already yours, so there is no need to fork it.")
	}
	return from, nil
}

// Fork copies the folder's repository to the user's account and pushes there from now on.
func (s *PullService) Fork(ctx context.Context, path string) (*git.Slug, error) {
	from, err := s.ForkFrom(ctx, path)
	if err != nil {
		return nil, err
	}
	fork, err := s.github.Fork(ctx, *from)
	if err != nil {
		return nil, err
	}
	return fork, s.repos.do(path, func(r *git.Repo) error { return r.UseFork(ctx, *fork) })
}

// Forkable returns the GitHub repository that an address leads to, or nil if it is
// not one or already belongs to the user.
func (s *PullService) Forkable(address string) *git.Slug {
	slug := git.GitHubSlug(address)
	if slug == nil {
		return nil
	}
	if mine, err := s.mine(*slug); err != nil || mine {
		return nil
	}
	return slug
}

// ForkAddress forks the repository at an address and returns the fork's address.
func (s *PullService) ForkAddress(ctx context.Context, address string) (string, error) {
	from := git.GitHubSlug(address)
	if from == nil {
		return "", errors.New("Only repositories on GitHub can be forked.")
	}
	fork, err := s.github.Fork(ctx, *from)
	if err != nil {
		return "", err
	}
	return fork.AddressLike(strings.TrimSpace(address))
}

// LinkUpstream connects a freshly cloned fork to the repository it came from. It
// reports whether there was anything to connect.
func (s *PullService) LinkUpstream(ctx context.Context, path string) (bool, error) {
	slug, err := s.Slug(ctx, path)
	if err != nil || slug == nil {
		return false, err
	}
	parent, err := s.github.Parent(ctx, *slug)
	if err != nil || parent == nil {
		return false, err
	}
	return true, s.repos.do(path, func(r *git.Repo) error { return r.LinkUpstream(ctx, *parent) })
}
