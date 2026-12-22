package git

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

func (r *Repo) hasHead(ctx context.Context) bool {
	_, err := r.read(ctx, "rev-parse", "--verify", "--quiet", "HEAD")
	return err == nil
}

func (r *Repo) head(ctx context.Context) (string, error) {
	res, err := r.read(ctx, "rev-parse", "--verify", "HEAD")
	return strings.TrimSpace(res.out), err
}

// Stage adds the files' current contents to the next commit. A conflicted file
// is only accepted once its conflict markers are gone.
func (r *Repo) Stage(ctx context.Context, paths []string) error {
	if len(paths) == 0 {
		return nil
	}
	res, err := r.read(ctx, "diff", "--name-only", "--diff-filter=U", "-z")
	if err != nil {
		return err
	}
	conflicted := map[string]bool{}
	for p := range strings.SplitSeq(res.out, "\x00") {
		conflicted[p] = true
	}
	for _, p := range paths {
		if p != "" && conflicted[p] && hasConflictMarkers(filepath.Join(r.Path, filepath.FromSlash(p))) {
			return fmt.Errorf("%s still has conflict markers. Resolve them first.", p)
		}
	}
	return r.change(ctx, quickTimeout, nulList(paths), "add", "-A", "--pathspec-from-file=-", "--pathspec-file-nul")
}

func hasConflictMarkers(path string) bool {
	data, err := os.ReadFile(path)
	if err != nil {
		return false // deleting the file is a valid resolution
	}
	for line := range strings.SplitSeq(string(data), "\n") {
		if strings.HasPrefix(line, "<<<<<<< ") || strings.HasPrefix(line, ">>>>>>> ") {
			return true
		}
	}
	return false
}

// Unstage takes files out of the next commit. The files on disk are not touched.
func (r *Repo) Unstage(ctx context.Context, paths []string) error {
	if len(paths) == 0 {
		return nil
	}
	args := []string{"reset", "-q"}
	if !r.hasHead(ctx) {
		args = []string{"rm", "--cached", "-r", "-q"}
	}
	return r.change(ctx, quickTimeout, nulList(paths), append(args, "--pathspec-from-file=-", "--pathspec-file-nul")...)
}

func nulList(paths []string) string { return strings.Join(paths, "\x00") + "\x00" }

func commitMessage(summary, body string) string {
	message := strings.TrimSpace(summary) + "\n"
	if body = strings.TrimSpace(body); body != "" {
		message += "\n" + body + "\n"
	}
	return message
}

// Commit records the staged files and returns the new commit's hash.
func (r *Repo) Commit(ctx context.Context, summary, body string) (string, error) {
	if strings.TrimSpace(summary) == "" {
		return "", errors.New("Write a summary first.")
	}
	if err := r.notBisecting(); err != nil {
		return "", err
	}
	if err := r.change(ctx, slowTimeout, commitMessage(summary, body), "commit", "--cleanup=whitespace", "-F", "-"); err != nil {
		return "", err
	}
	return r.head(ctx)
}

// UndoCommit removes the given commit and leaves its changes staged. It refuses
// unless that commit is still the latest one and has not been pushed.
func (r *Repo) UndoCommit(ctx context.Context, hash string) error {
	if err := errors.Join(checkHash(hash), r.notBisecting()); err != nil {
		return err
	}
	head, err := r.head(ctx)
	if err != nil {
		return err
	}
	if head != hash {
		return errors.New("There are newer commits, so this one can't be undone here.")
	}
	res, err := r.read(ctx, "rev-list", "--parents", "-n", "1", hash)
	if err != nil {
		return err
	}
	parents := strings.Fields(res.out)[1:]
	if len(parents) != 1 {
		return errors.New("The first commit and merge commits can't be undone here.")
	}
	res, err = r.read(ctx, "for-each-ref", "--contains", hash, "--count=1", "refs/remotes")
	if err != nil {
		return err
	}
	if strings.TrimSpace(res.out) != "" {
		return errors.New("This commit is already pushed. Revert it instead of undoing it.")
	}
	// Naming the old value makes Git refuse if HEAD moved in the meantime.
	return r.change(ctx, quickTimeout, "", "update-ref", "-m", "slipstream: undo commit", "HEAD", parents[0], hash)
}

type Branch struct {
	Name     string `json:"name"`
	Remote   bool   `json:"remote"`
	Taken    bool   `json:"taken"` // a remote branch with the same name as a local one
	Current  bool   `json:"current"`
	Upstream string `json:"upstream"`
	Time     int64  `json:"time"`
}

// Branches lists local branches, then remote ones, newest first.
func (r *Repo) Branches(ctx context.Context) ([]Branch, error) {
	res, err := r.read(ctx, "for-each-ref", "--sort=-committerdate",
		"--format=%(refname)%1f%(HEAD)%1f%(upstream:short)%1f%(committerdate:unix)%1f%(symref)", "refs/heads", "refs/remotes")
	if err != nil {
		return nil, err
	}
	local, remote := []Branch{}, []Branch{}
	have := map[string]bool{}
	for line := range strings.SplitSeq(strings.TrimSpace(res.out), "\n") {
		f := strings.Split(strings.TrimSuffix(line, "\r"), "\x1f")
		if len(f) != 5 || f[4] != "" { // skip pointers such as origin/HEAD
			continue
		}
		b := Branch{Current: f[1] == "*", Upstream: f[2]}
		fmt.Sscan(f[3], &b.Time)
		if name, ok := strings.CutPrefix(f[0], "refs/heads/"); ok {
			b.Name = name
			have[name] = true
			local = append(local, b)
		} else {
			b.Name, b.Remote = strings.TrimPrefix(f[0], "refs/remotes/"), true
			remote = append(remote, b)
		}
	}
	for _, b := range remote {
		_, short, _ := strings.Cut(b.Name, "/")
		b.Taken = have[short]
		local = append(local, b)
	}
	return local, nil
}

func (r *Repo) SwitchBranch(ctx context.Context, name string, remote bool) error {
	if err := checkBranchName(name); err != nil {
		return err
	}
	if err := r.notBisecting(); err != nil {
		return err
	}
	if remote {
		return r.change(ctx, slowTimeout, "", "switch", "--track", name)
	}
	return r.change(ctx, slowTimeout, "", "switch", "--no-guess", name)
}

func (r *Repo) CreateBranch(ctx context.Context, name string) error {
	if err := checkBranchName(name); err != nil {
		return err
	}
	if err := r.notBisecting(); err != nil {
		return err
	}
	return r.change(ctx, quickTimeout, "", "switch", "-c", name)
}

func checkBranchName(name string) error {
	if name == "" || strings.HasPrefix(name, "-") {
		return fmt.Errorf("%q is not a valid branch name", name)
	}
	return nil
}

func (r *Repo) Fetch(ctx context.Context) error {
	return r.change(ctx, slowTimeout, "", "fetch", "--all", "--prune")
}

// Pull only fast-forwards. When both sides have new commits, the user has to
// choose how to combine them, so nothing is merged behind their back.
func (r *Repo) Pull(ctx context.Context) error {
	err := r.change(ctx, slowTimeout, "", "pull", "--ff-only")
	if err != nil && (strings.Contains(err.Error(), "Not possible to fast-forward") || strings.Contains(err.Error(), "Diverging branches")) {
		return errors.New("You and the remote both have new commits. Choose how to combine them.")
	}
	return err
}

// Push sends the current branch, publishing it first if it has no upstream.
func (r *Repo) Push(ctx context.Context) error {
	s, err := r.Status(ctx)
	if err != nil {
		return err
	}
	if s.Branch == "" {
		return errors.New("Switch to a branch before pushing.")
	}
	if s.Upstream != "" {
		return r.change(ctx, slowTimeout, "", "push")
	}
	remote, err := r.publishRemote(ctx)
	if err != nil {
		return err
	}
	return r.change(ctx, slowTimeout, "", "push", "--set-upstream", remote, "HEAD")
}

// publishRemote is where a new branch goes: "origin", or else the first remote.
func (r *Repo) publishRemote(ctx context.Context) (string, error) {
	res, err := r.read(ctx, "remote")
	if err != nil {
		return "", err
	}
	remotes := strings.Fields(res.out)
	if len(remotes) == 0 {
		return "", errors.New("This repository has no remote to publish to.")
	}
	if slices.Contains(remotes, "origin") {
		return "origin", nil
	}
	return remotes[0], nil
}
