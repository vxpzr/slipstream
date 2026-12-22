package git

import (
	"context"
	"errors"
	"fmt"
	"strings"
)

// CommitInfo is a single commit.
func (r *Repo) CommitInfo(ctx context.Context, hash string) (*Commit, error) {
	if err := checkHash(hash); err != nil {
		return nil, err
	}
	list, err := r.log(ctx, 0, 1, hash)
	if err != nil {
		return nil, err
	}
	if len(list) == 0 {
		return nil, errors.New("That commit is no longer here.")
	}
	return &list[0], nil
}

// Revert adds a commit that takes back what an earlier one did.
func (r *Repo) Revert(ctx context.Context, hash string) (*Outcome, error) {
	return r.apply(ctx, "revert", hash)
}

// Pick adds a copy of a commit to the current branch.
func (r *Repo) Pick(ctx context.Context, hash string) (*Outcome, error) {
	return r.apply(ctx, "cherry-pick", hash)
}

func (r *Repo) apply(ctx context.Context, command, hash string) (*Outcome, error) {
	c, err := r.CommitInfo(ctx, hash)
	if err != nil {
		return nil, err
	}
	head, err := r.start(ctx, false)
	if err != nil {
		return nil, err
	}
	s, err := r.Status(ctx)
	if err != nil {
		return nil, err
	}
	if len(s.Staged) > 0 {
		return nil, errors.New("Commit or unstage your staged files first.")
	}
	args := []string{command}
	if command == "revert" {
		args = append(args, "--no-edit")
	}
	if len(c.Parents) > 1 {
		args = append(args, "-m", "1") // what the merge brought in
	}
	out, err := r.integrate(ctx, head, append(args, hash)...)
	if err == nil {
		return out, nil
	}
	// Git stops here without conflicts when there is nothing left to commit, or when it
	// can't make the commit. Nothing is waiting for the user, so don't leave it half done.
	_, changed := r.read(ctx, "diff", "--cached", "--quiet", "HEAD", "--")
	empty := changed == nil && strings.Contains(err.Error(), "to commit")
	if r.operation() == command {
		empty = changed == nil
		if stop := r.change(ctx, slowTimeout, "", command, "--abort"); stop != nil {
			return nil, errors.Join(err, stop)
		}
	}
	if empty {
		return &Outcome{State: "current", Before: head, After: head}, nil
	}
	return nil, err
}

// CopyTo adds a copy of a commit to another branch, without switching to it or touching
// any files. It refuses if the commit doesn't fit there. It returns false if the branch
// already has those changes.
func (r *Repo) CopyTo(ctx context.Context, hash, branch string) (bool, error) {
	if err := checkBranchName(branch); err != nil {
		return false, err
	}
	c, err := r.CommitInfo(ctx, hash)
	if err != nil {
		return false, err
	}
	if len(c.Parents) != 1 {
		return false, errors.New("Merges and the very first commit can't be copied.")
	}
	elsewhere, err := r.openElsewhere(ctx, "")
	if err != nil {
		return false, err
	}
	if elsewhere[branch] {
		return false, fmt.Errorf("%s is open in a folder, so it can't be changed from here.", branch)
	}
	ref := "refs/heads/" + branch
	res, err := r.read(ctx, "rev-parse", ref+"^{commit}", ref+"^{tree}", hash+"^{tree}", hash+"~1^{tree}")
	if err != nil {
		return false, err
	}
	at := strings.Fields(res.out)
	if len(at) != 4 {
		return false, errors.New("That branch could not be read.")
	}
	tree, clashes, err := r.mergeTrees(ctx, at[3], at[1], at[2])
	if err != nil {
		return false, err
	}
	if len(clashes) > 0 {
		more := ""
		if len(clashes) > 1 {
			more = fmt.Sprintf(" and %d more", len(clashes)-1)
		}
		return false, fmt.Errorf("This commit doesn't fit on %s. It clashes in %s%s. Switch to %s and copy it from there to sort that out.", branch, clashes[0], more, branch)
	}
	if tree == at[1] {
		return false, nil
	}
	sign, err := r.signing(ctx)
	if err != nil {
		return false, err
	}
	o, err := r.originals(ctx, 1, hash)
	if err != nil {
		return false, err
	}
	made, err := r.recommit(ctx, o[hash], tree, at[0], o[hash].message, sign)
	if err != nil {
		return false, err
	}
	return true, r.change(ctx, quickTimeout, "", "update-ref", "-m", "slipstream: copy commit", ref, made, at[0])
}

// BranchFrom starts a branch at a commit and switches to it.
func (r *Repo) BranchFrom(ctx context.Context, name, hash string) error {
	if err := errors.Join(checkBranchName(name), checkHash(hash), r.notBisecting()); err != nil {
		return err
	}
	return r.change(ctx, slowTimeout, "", "switch", "--no-track", "-c", name, hash)
}

// Tag names a commit.
func (r *Repo) Tag(ctx context.Context, name, hash string) error {
	if err := errors.Join(checkTag(name), checkHash(hash)); err != nil {
		return err
	}
	return r.change(ctx, quickTimeout, "", "tag", "-a", "-m", name, "--", name, hash)
}

// DeleteTag removes a tag from this computer. It returns what the tag was, for RestoreTag.
func (r *Repo) DeleteTag(ctx context.Context, name string) (string, error) {
	if err := checkTag(name); err != nil {
		return "", err
	}
	res, err := r.read(ctx, "rev-parse", "--verify", "refs/tags/"+name)
	if err != nil {
		return "", err
	}
	was := strings.TrimSpace(res.out)
	return was, r.change(ctx, quickTimeout, "", "update-ref", "-d", "refs/tags/"+name, was)
}

func (r *Repo) RestoreTag(ctx context.Context, name, was string) error {
	if err := errors.Join(checkTag(name), checkHash(was)); err != nil {
		return err
	}
	return r.change(ctx, quickTimeout, "", "update-ref", "refs/tags/"+name, was, strings.Repeat("0", len(was)))
}

func (r *Repo) PushTag(ctx context.Context, name string) error {
	if err := checkTag(name); err != nil {
		return err
	}
	remote, err := r.publishRemote(ctx)
	if err != nil {
		return err
	}
	return r.change(ctx, slowTimeout, "", "push", remote, "refs/tags/"+name)
}

func checkTag(name string) error {
	if name == "" || strings.HasPrefix(name, "-") {
		return fmt.Errorf("%q is not a valid tag name", name)
	}
	return nil
}

// RenameBranch renames a branch here. The remote keeps the old name, so the renamed
// branch stops following it and can be published as a new one. It returns the remote
// branch that was let go of, if any.
func (r *Repo) RenameBranch(ctx context.Context, from, to string) (string, error) {
	if err := errors.Join(checkBranchName(from), checkBranchName(to)); err != nil {
		return "", err
	}
	res, err := r.read(ctx, "for-each-ref", "--format=%(upstream:short)", "refs/heads/"+from)
	if err != nil {
		return "", err
	}
	if err := r.change(ctx, quickTimeout, "", "branch", "-m", from, to); err != nil {
		return "", err
	}
	upstream := strings.TrimSpace(res.out)
	if upstream == "" || strings.HasSuffix(upstream, "/"+to) {
		return "", nil
	}
	return upstream, r.change(ctx, quickTimeout, "", "branch", "--unset-upstream", to)
}

// BranchInfo is what to know before deleting a branch.
type BranchInfo struct {
	Only     int    `json:"only"`     // commits that are on no other branch, here or on a remote
	Upstream string `json:"upstream"` // the remote branch it follows, if that still exists
}

func (r *Repo) BranchInfo(ctx context.Context, name string) (*BranchInfo, error) {
	if err := checkBranchName(name); err != nil {
		return nil, err
	}
	ref := "refs/heads/" + name
	res, err := r.read(ctx, "rev-list", "--count", ref, "--not", "--exclude="+name, "--branches", "--remotes", "--")
	if err != nil {
		return nil, err
	}
	out := &BranchInfo{}
	if _, err := fmt.Sscan(res.out, &out.Only); err != nil {
		return nil, err
	}
	up, err := r.upstreamOf(ctx, ref)
	if err != nil {
		return nil, err
	}
	if up != nil {
		out.Upstream = up.remote + "/" + strings.TrimPrefix(up.ref, "refs/heads/")
	}
	return out, nil
}

// upstreamOf is the remote branch that a branch follows, or nil if there is none now.
func (r *Repo) upstreamOf(ctx context.Context, ref string) (*upstream, error) {
	res, err := r.read(ctx, "for-each-ref", "--format=%(upstream)%1f%(upstream:remotename)%1f%(upstream:remoteref)", ref)
	if err != nil {
		return nil, err
	}
	f := strings.Split(strings.TrimSpace(res.out), "\x1f")
	if len(f) != 3 || f[1] == "" || f[1] == "." || f[2] == "" {
		return nil, nil
	}
	tip, err := r.read(ctx, "rev-parse", "--verify", "--quiet", f[0]+"^{commit}")
	if err != nil {
		return nil, nil // deleted on the remote
	}
	return &upstream{hash: strings.TrimSpace(tip.out), remote: f[1], ref: f[2]}, nil
}

// DeleteBranch deletes a branch here.
func (r *Repo) DeleteBranch(ctx context.Context, name string) error {
	if err := checkBranchName(name); err != nil {
		return err
	}
	return r.change(ctx, quickTimeout, "", "branch", "-D", "--", name)
}

// DeleteUpstream deletes the remote branch that a branch follows. The remote refuses if
// it holds anything newer than what was last fetched.
func (r *Repo) DeleteUpstream(ctx context.Context, name string) error {
	if err := checkBranchName(name); err != nil {
		return err
	}
	up, err := r.upstreamOf(ctx, "refs/heads/"+name)
	if err != nil {
		return err
	}
	if up == nil {
		return errors.New("That branch is not on a remote.")
	}
	return r.change(ctx, slowTimeout, "", "push", "--force-with-lease="+up.ref+":"+up.hash, up.remote, ":"+up.ref)
}
