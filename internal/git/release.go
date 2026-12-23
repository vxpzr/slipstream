package git

import (
	"context"
	"errors"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// ReleaseSource is what there is to release from the current branch.
type ReleaseSource struct {
	Branch    string `json:"branch"`
	Commit    string `json:"commit"` // the newest one that the remote has
	Subject   string `json:"subject"`
	Changelog string `json:"-"`
}

var changelogs = []string{"CHANGELOG.md", "changelog.md", "Changelog.md", "CHANGES.md", "docs/CHANGELOG.md"}

// ReleaseSource looks at the newest pushed commit, because nobody else has the later ones.
func (r *Repo) ReleaseSource(ctx context.Context) (*ReleaseSource, error) {
	head, err := r.read(ctx, "symbolic-ref", "--quiet", "--short", "HEAD")
	if err != nil {
		return nil, errors.New("Switch to a branch first.")
	}
	out := &ReleaseSource{Branch: strings.TrimSpace(head.out)}
	base, err := r.read(ctx, "merge-base", "HEAD", "@{upstream}")
	if err != nil {
		return nil, errors.New("Push " + out.Branch + " first. A release is made from commits that GitHub has.")
	}
	out.Commit = strings.TrimSpace(base.out)
	subject, err := r.read(ctx, "log", "-1", "--format=%s", out.Commit)
	if err != nil {
		return nil, err
	}
	out.Subject = strings.TrimSpace(subject.out)
	for _, name := range changelogs {
		if text, err := r.read(ctx, "cat-file", "blob", out.Commit+":"+name); err == nil {
			out.Changelog = text.out
			break
		}
	}
	return out, nil
}

// SubjectsSince lists what was committed after a tag, newest first. Without the tag it
// lists the latest commits.
func (r *Repo) SubjectsSince(ctx context.Context, tag, commit string) ([]string, error) {
	if err := checkHash(commit); err != nil {
		return nil, err
	}
	args := []string{"log", "--no-merges", "--format=%s", "-n", "50"}
	if tag != "" && checkTag(tag) == nil {
		if _, err := r.read(ctx, "rev-parse", "--verify", "--quiet", "refs/tags/"+tag+"^{commit}"); err == nil {
			args = append(args, "^refs/tags/"+tag)
		}
	}
	res, err := r.read(ctx, append(args, commit)...)
	if err != nil {
		return nil, err
	}
	return strings.FieldsFunc(res.out, func(c rune) bool { return c == '\n' }), nil
}

// pushedTo finds the remote for a repository on GitHub, if one of its branches has a commit.
func (r *Repo) pushedTo(ctx context.Context, commit string, slug Slug) (*githubRemote, error) {
	if err := checkHash(commit); err != nil {
		return nil, err
	}
	remotes, err := r.githubRemotes(ctx)
	if err != nil {
		return nil, err
	}
	for _, remote := range remotes {
		if !remote.slug.Same(slug) {
			continue
		}
		res, err := r.read(ctx, "for-each-ref", "--count=1", "--contains="+commit, "--format=%(refname)", "refs/remotes/"+remote.name+"/")
		if err == nil && strings.TrimSpace(res.out) != "" {
			return &remote, nil
		}
	}
	return nil, errors.New("This computer doesn't have that commit on any branch from " + slug.Owner + "/" + slug.Name + ". Fetch, then try again.")
}

// PushedFile reads a file from a commit that is on one of slug's branches. It is nil if
// the commit has no such file.
func (r *Repo) PushedFile(ctx context.Context, commit string, slug Slug, name string) ([]byte, error) {
	if _, err := r.pushedTo(ctx, commit, slug); err != nil {
		return nil, err
	}
	return r.FileAt(ctx, commit, name)
}

// FileAt reads a file as it was in a commit. It is nil if there was no such file.
func (r *Repo) FileAt(ctx context.Context, commit, name string) ([]byte, error) {
	if err := checkHash(commit); err != nil {
		return nil, err
	}
	found, err := r.read(ctx, "ls-tree", "--name-only", commit, "--", name)
	if err != nil || strings.TrimSpace(found.out) == "" {
		return nil, err
	}
	text, err := r.read(ctx, "cat-file", "blob", commit+":"+name)
	return []byte(text.out), err
}

// GitHubURL is where repositories are fetched from. Tests change it.
var GitHubURL = "https://github.com/"

var (
	ownerPart = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9-]*$`)
	namePart  = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)
)

// FetchCommit gets a repository from GitHub into dir, which has to be empty, without
// putting any files there yet. The commit must be on one of its branches: GitHub would
// also give out ones that only a fork has.
func FetchCommit(ctx context.Context, slug Slug, commit, dir string) (*Repo, error) {
	if err := checkHash(commit); err != nil {
		return nil, err
	}
	if !ownerPart.MatchString(slug.Owner) || !namePart.MatchString(slug.Name) || strings.Trim(slug.Name, ".") == "" {
		return nil, errors.New("That isn't a repository on GitHub.")
	}
	for _, args := range [][]string{
		{"init", "-q", "--template=", "."},
		{"remote", "add", "origin", GitHubURL + slug.Owner + "/" + slug.Name},
		{"fetch", "-q", "--no-tags", "origin", "+refs/heads/*:refs/remotes/origin/*", "+refs/tags/*:refs/tags/*"},
	} {
		if _, err := run(ctx, dir, slowTimeout, "", args...); err != nil {
			if strings.Contains(err.Error(), "not found") {
				err = errors.New(slug.Owner + "/" + slug.Name + " could not be found on GitHub. If it is private, sign in to GitHub on that computer.")
			}
			return nil, err
		}
	}
	r, err := Open(ctx, dir)
	if err != nil {
		return nil, err
	}
	res, err := r.read(ctx, "for-each-ref", "--count=1", "--contains="+commit, "--format=%(refname)", "refs/remotes/origin/")
	if err != nil || strings.TrimSpace(res.out) == "" {
		return nil, errors.New("That commit isn't on any branch of " + slug.Owner + "/" + slug.Name + ".")
	}
	return r, nil
}

// PutFiles puts a commit's files into a repository that has none.
func (r *Repo) PutFiles(ctx context.Context, commit string) error {
	return putFiles(ctx, r.Path, commit)
}

func putFiles(ctx context.Context, dir, commit string) error {
	if _, err := run(ctx, dir, slowTimeout, "", "checkout", "-q", "--detach", commit); err != nil {
		return err
	}
	if _, err := os.Stat(filepath.Join(dir, ".gitmodules")); err == nil {
		_, err = run(ctx, dir, slowTimeout, "", "submodule", "--quiet", "update", "--init", "--recursive")
		return err
	}
	return nil
}

// withoutPassword leaves out a password or token that is part of an address. With https the
// name can be a token as well, but ssh needs it to connect.
func withoutPassword(address string) string {
	u, err := url.Parse(address)
	if err != nil || u.User == nil {
		return address
	}
	if u.Scheme == "ssh" {
		u.User = url.User(u.User.Username())
	} else {
		u.User = nil
	}
	return u.String()
}

// FreshCopy puts a commit that is on one of slug's branches into a new repository in dir.
// It has nothing from the user's own folder: no changes, ignored files or hooks.
func (r *Repo) FreshCopy(ctx context.Context, commit string, slug Slug, dir string) error {
	remote, err := r.pushedTo(ctx, commit, slug)
	if err != nil {
		return err
	}
	refs := "refs/remotes/" + remote.name + "/*"
	for _, args := range [][]string{
		{"init", "-q", "--template=", "."},
		{"fetch", "-q", "--no-tags", "--update-shallow", r.Path, "+" + refs + ":refs/remotes/origin/*", "+refs/tags/*:refs/tags/*"},
		{"remote", "add", "origin", withoutPassword(remote.address)},
	} {
		if _, err := run(ctx, dir, slowTimeout, "", args...); err != nil {
			return err
		}
	}
	return putFiles(ctx, dir, commit)
}
