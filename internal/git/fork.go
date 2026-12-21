package git

import (
	"context"
	"errors"
	"slices"
	"strings"
)

// GitHubSlug reads an address, or owner/name, as a repository on GitHub. It
// returns nil if it leads somewhere else.
func GitHubSlug(text string) *Slug {
	address, _, err := CloneSource(text)
	if err != nil {
		return nil
	}
	return slugOf(address)
}

// AddressLike gives the repository's address, connecting the same way as another
// one so that the same sign-in works.
func (s Slug) AddressLike(other string) (string, error) {
	if !slugPart.MatchString(s.Owner) || !slugPart.MatchString(s.Name) || strings.HasPrefix(s.Owner, "-") {
		return "", errors.New("That repository's name is not valid.")
	}
	if strings.HasPrefix(other, "git@") || strings.HasPrefix(other, "ssh://") {
		return "git@github.com:" + s.Owner + "/" + s.Name + ".git", nil
	}
	return "https://github.com/" + s.Owner + "/" + s.Name + ".git", nil
}

func (r *Repo) remoteNames(ctx context.Context) ([]string, error) {
	res, err := r.read(ctx, "remote")
	return strings.Fields(res.out), err
}

// ForkFrom returns the repository that a new fork would copy: the one that this
// folder pushes to.
func (r *Repo) ForkFrom(ctx context.Context) (*Slug, error) {
	home, err := r.forkable(ctx)
	if err != nil {
		return nil, err
	}
	return &home.slug, nil
}

func (r *Repo) forkable(ctx context.Context) (*githubRemote, error) {
	remotes, err := r.githubRemotes(ctx)
	if err != nil {
		return nil, err
	}
	names, err := r.remoteNames(ctx)
	if err != nil {
		return nil, err
	}
	if slices.Contains(names, "upstream") {
		return nil, errors.New("This folder is already set up to work with a fork.")
	}
	for _, m := range remotes {
		if m.name == "origin" || len(remotes) == 1 {
			return &m, nil
		}
	}
	return nil, errors.New("This repository isn't on GitHub.")
}

// UseFork makes the folder push to a fork, and keeps the original as "upstream" so
// that its new commits still arrive and pull requests go to it.
func (r *Repo) UseFork(ctx context.Context, fork Slug) error {
	home, err := r.forkable(ctx)
	if err != nil {
		return err
	}
	if home.slug.Same(fork) {
		return errors.New("This folder already uses that fork.")
	}
	// The address as it was written, without any of the user's replacements applied.
	res, err := r.read(ctx, "config", "--get", "remote."+home.name+".url")
	if err != nil {
		return err
	}
	old := strings.TrimSpace(res.out)
	address, err := fork.AddressLike(old)
	if err != nil {
		return err
	}
	if err := r.addUpstream(ctx, old); err != nil {
		return err
	}
	if err = r.change(ctx, quickTimeout, "", "remote", "set-url", home.name, address); err == nil {
		err = r.change(ctx, slowTimeout, "", "fetch", "--prune", home.name)
	}
	if err != nil {
		// Leave things as they were, so that trying again starts from the beginning.
		_ = r.change(context.WithoutCancel(ctx), quickTimeout, "", "remote", "set-url", home.name, old)
		_ = r.change(context.WithoutCancel(ctx), quickTimeout, "", "remote", "remove", "upstream")
		return err
	}
	// A separate address for pushing would still lead to the original. Most have none.
	_ = r.change(ctx, quickTimeout, "", "config", "--unset-all", "remote."+home.name+".pushurl")
	return nil
}

func (r *Repo) addUpstream(ctx context.Context, address string) error {
	if err := r.change(ctx, quickTimeout, "", "remote", "add", "--no-tags", "upstream", address); err != nil {
		return err
	}
	err := r.change(ctx, slowTimeout, "", "fetch", "upstream")
	if err != nil {
		_ = r.change(context.WithoutCancel(ctx), quickTimeout, "", "remote", "remove", "upstream")
	}
	return err
}

// LinkUpstream adds the repository that a freshly cloned fork came from.
func (r *Repo) LinkUpstream(ctx context.Context, parent Slug) error {
	home, err := r.forkable(ctx)
	if err != nil {
		return err
	}
	res, err := r.read(ctx, "config", "--get", "remote."+home.name+".url")
	if err != nil {
		return err
	}
	address, err := parent.AddressLike(strings.TrimSpace(res.out))
	if err != nil {
		return err
	}
	return r.addUpstream(ctx, address)
}
