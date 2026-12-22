package git

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

// Outcome is how a merge, rebase or pull ended.
type Outcome struct {
	State  string `json:"state"`  // done, current when there was nothing to do, or conflicts
	Before string `json:"before"` // where the branch was, so that UndoMove can go back
	After  string `json:"after"`
}

func branchRef(name string, remote bool) (string, error) {
	if err := checkBranchName(name); err != nil {
		return "", err
	}
	if remote {
		return "refs/remotes/" + name, nil
	}
	return "refs/heads/" + name, nil
}

// integrate runs a command that joins histories, and tells conflicts from failures.
func (r *Repo) integrate(ctx context.Context, before string, args ...string) (*Outcome, error) {
	r.write.Lock()
	defer r.write.Unlock()
	_, runErr := run(ctx, r.Path, slowTimeout, "", args...)
	if runErr != nil {
		s, err := r.Status(ctx)
		if err == nil && len(s.Conflicted) > 0 {
			return &Outcome{State: "conflicts", Before: before}, nil
		}
		return nil, runErr
	}
	after, err := r.head(ctx)
	if err != nil {
		return nil, err
	}
	if after == before {
		return &Outcome{State: "current", Before: before, After: after}, nil
	}
	return &Outcome{State: "done", Before: before, After: after}, nil
}

// start checks that nothing is in the way of joining histories. A rebase has to
// start with no changes to tracked files.
func (r *Repo) start(ctx context.Context, rebase bool) (head string, err error) {
	s, err := r.Status(ctx)
	if err != nil {
		return "", err
	}
	switch {
	case s.Operation != "" || len(s.Conflicted) > 0:
		return "", errors.New("Finish what is in progress first.")
	case s.Head == "":
		return "", errors.New("Make a first commit before doing this.")
	case s.Branch == "":
		return "", errors.New("Switch to a branch first.")
	}
	if rebase {
		for _, f := range append(s.Staged, s.Unstaged...) {
			if f.Kind != "untracked" {
				return "", errors.New("Commit or stash your changes before rebasing.")
			}
		}
	}
	return s.Head, nil
}

// Merge brings another branch's commits into the current one.
func (r *Repo) Merge(ctx context.Context, name string, remote bool) (*Outcome, error) {
	ref, err := branchRef(name, remote)
	if err != nil {
		return nil, err
	}
	head, err := r.start(ctx, false)
	if err != nil {
		return nil, err
	}
	// The message Git would write if it were given the short name.
	message := "Merge branch '" + name + "'"
	if remote {
		message = "Merge remote-tracking branch '" + name + "'"
	}
	if res, err := r.read(ctx, "symbolic-ref", "--short", "HEAD"); err == nil {
		if into := strings.TrimSpace(res.out); into != "main" && into != "master" {
			message += " into " + into
		}
	}
	return r.integrate(ctx, head, "merge", "-m", message, ref)
}

// Rebase moves the current branch's own commits on top of another branch.
func (r *Repo) Rebase(ctx context.Context, name string, remote bool) (*Outcome, error) {
	ref, err := branchRef(name, remote)
	if err != nil {
		return nil, err
	}
	head, err := r.start(ctx, true)
	if err != nil {
		return nil, err
	}
	return r.integrate(ctx, head, "rebase", ref)
}

// PullWith pulls when both sides have new commits, by merging or by rebasing.
func (r *Repo) PullWith(ctx context.Context, rebase bool) (*Outcome, error) {
	head, err := r.start(ctx, rebase)
	if err != nil {
		return nil, err
	}
	if rebase {
		return r.integrate(ctx, head, "pull", "--rebase")
	}
	return r.integrate(ctx, head, "pull", "--no-rebase", "--no-edit")
}

// Continue carries on after the conflicts are resolved.
func (r *Repo) Continue(ctx context.Context) (*Outcome, error) {
	s, err := r.Status(ctx)
	if err != nil {
		return nil, err
	}
	if err := r.notBisecting(); err != nil {
		return nil, err
	}
	if s.Operation == "" {
		return nil, errors.New("Nothing is in progress.")
	}
	if len(s.Conflicted) > 0 {
		return nil, errors.New("Some files still have conflicts.")
	}
	before := s.Head
	if s.Operation == "rebase" {
		if orig := r.gitFile("rebase-merge", "orig-head"); hashPattern.MatchString(orig) {
			before = orig
		}
	}
	return r.integrate(ctx, before, s.Operation, "--continue")
}

// Abort goes back to how things were before the operation started.
func (r *Repo) Abort(ctx context.Context) error {
	op := r.operation()
	if op == "" {
		return errors.New("Nothing is in progress.")
	}
	if op == bisecting {
		return r.stopBisect(ctx)
	}
	return r.change(ctx, slowTimeout, "", op, "--abort")
}

// UndoMove takes the current branch back to an earlier commit. It refuses if the
// branch has moved since, and never touches uncommitted work.
func (r *Repo) UndoMove(ctx context.Context, before, after string) error {
	if err := errors.Join(checkHash(before), checkHash(after)); err != nil {
		return err
	}
	head, err := r.start(ctx, false)
	if err != nil {
		return err
	}
	if head != after {
		return errors.New("The branch has moved since, so this can't be undone here.")
	}
	// Git compares file times here, which can be out of date for files that are unchanged.
	_ = r.change(ctx, quickTimeout, "", "update-index", "-q", "--refresh")
	return r.change(ctx, quickTimeout, "", "reset", "-q", "--keep", before)
}

// Distance is how two branches differ.
type Distance struct {
	Ours   int `json:"ours"`   // commits only the current branch has
	Theirs int `json:"theirs"` // commits only the other one has
}

func (r *Repo) Compare(ctx context.Context, name string, remote bool) (*Distance, error) {
	ref, err := branchRef(name, remote)
	if err != nil {
		return nil, err
	}
	res, err := r.read(ctx, "rev-list", "--left-right", "--count", "HEAD..."+ref, "--")
	if err != nil {
		return nil, err
	}
	d := &Distance{}
	_, err = fmt.Sscan(res.out, &d.Ours, &d.Theirs)
	return d, err
}

type upstream struct{ hash, remote, ref string }

// rewritten returns the current branch's upstream if the branch used to contain
// all of it. That usually means the user has rewritten commits they had pushed.
func (r *Repo) rewritten(ctx context.Context) (*upstream, error) {
	s, err := r.Status(ctx)
	if err != nil || s.Branch == "" || s.Upstream == "" || s.Behind == 0 {
		return nil, err
	}
	branch := "refs/heads/" + s.Branch
	up, err := r.upstreamOf(ctx, branch)
	if err != nil || up == nil {
		return nil, err
	}
	log, err := r.read(ctx, "reflog", "show", "--format=%H", branch, "--")
	if err != nil {
		return nil, err
	}
	for h := range strings.FieldsSeq(log.out) {
		if h == up.hash {
			return up, nil
		}
	}
	return nil, nil
}

// Rewrite says whether the remote branch is an older version of this one.
type Rewrite struct {
	Possible bool `json:"possible"`
	Others   int  `json:"others"` // commits by other people that replacing it would remove
}

func (r *Repo) Rewritten(ctx context.Context) (*Rewrite, error) {
	up, err := r.rewritten(ctx)
	if err != nil || up == nil {
		return &Rewrite{}, err
	}
	// Commits that are still here in a new form are not lost, so leave them out.
	res, err := r.read(ctx, "log", "--cherry-pick", "--right-only", "--no-merges", "--format=%ae", "HEAD..."+up.hash, "--")
	if err != nil {
		return nil, err
	}
	me, _ := r.read(ctx, "config", "user.email") // fails when it is not set
	out := &Rewrite{Possible: true}
	for email := range strings.FieldsSeq(res.out) {
		if !strings.EqualFold(email, strings.TrimSpace(me.out)) {
			out.Others++
		}
	}
	return out, nil
}

// ReplaceRemote pushes a rewritten branch over its old version. The remote
// refuses if it holds anything other than what was last fetched.
func (r *Repo) ReplaceRemote(ctx context.Context) error {
	up, err := r.rewritten(ctx)
	if err != nil {
		return err
	}
	if up == nil {
		return errors.New("The remote has commits that were never on this branch, so it can't be replaced.")
	}
	return r.change(ctx, slowTimeout, "", "push", "--force-with-lease="+up.ref+":"+up.hash, up.remote, "HEAD:"+up.ref)
}

func (r *Repo) gitFile(parts ...string) string {
	data, err := os.ReadFile(filepath.Join(append([]string{r.gitDir}, parts...)...))
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(data))
}

var quoted = regexp.MustCompile(`'([^']+)'`)

// describe fills in the details of what is in progress.
func (r *Repo) describe(s *Status) {
	switch s.Operation = r.operation(); s.Operation {
	case "rebase":
		s.Rebasing = strings.TrimPrefix(r.gitFile("rebase-merge", "head-name"), "refs/heads/")
		s.Step, _ = strconv.Atoi(r.gitFile("rebase-merge", "msgnum"))
		s.Steps, _ = strconv.Atoi(r.gitFile("rebase-merge", "end"))
	case "merge":
		first, _, _ := strings.Cut(r.gitFile("MERGE_MSG"), "\n")
		if m := quoted.FindStringSubmatch(first); m != nil {
			s.Merging = m[1]
		}
	}
}

// PushedSince counts the commits that a rebase onto another branch would rewrite although
// they are already on a remote.
func (r *Repo) PushedSince(ctx context.Context, name string, remote bool) (int, error) {
	ref, err := branchRef(name, remote)
	if err != nil {
		return 0, err
	}
	var all, unpushed int
	for out, args := range map[*int][]string{&all: {ref}, &unpushed: {ref, "--remotes"}} {
		res, err := r.read(ctx, append([]string{"rev-list", "--count", "HEAD", "--not"}, args...)...)
		if err != nil {
			return 0, err
		}
		if _, err := fmt.Sscan(res.out, out); err != nil {
			return 0, err
		}
	}
	return all - unpushed, nil
}
