package main

import (
	"context"
	"fmt"

	"github.com/vxpzr/slipstream/internal/git"
)

// Owners lists who a repository can be published for.
func (s *PullService) Owners(ctx context.Context) ([]string, error) { return s.github.Owners(ctx) }

// Publish makes a repository on GitHub for a folder that has none, and pushes the
// current branch to it.
func (s *PullService) Publish(ctx context.Context, path, owner, name, about string, private bool) (*git.Slug, error) {
	r, err := s.repos.repo(path)
	if err != nil {
		return nil, err
	}
	if err := r.CanPublish(ctx); err != nil {
		return nil, err
	}
	made, err := s.github.NewRepo(ctx, owner, name, about, private)
	if err != nil {
		return nil, err
	}
	if err := r.SetHome(ctx, *made); err != nil {
		return nil, err
	}
	if st, err := r.Status(ctx); err != nil || st.Head == "" || st.Branch == "" {
		return made, err // nothing to push yet
	}
	if err := r.Push(ctx); err != nil {
		return nil, fmt.Errorf("%s/%s is on GitHub now, but pushing to it didn't work: %w", made.Owner, made.Name, err)
	}
	return made, nil
}
