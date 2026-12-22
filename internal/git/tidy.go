package git

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"sync"
)

// Tidying rewrites commits that have not been pushed. The new commits are worked out
// without touching any files, and the branch only moves if every one of them fits and
// they end with exactly the same files as before. So it can't stop half way, and
// uncommitted work is never in the way.

const maxTidy = 100

// TidyList is what can be tidied on the current branch.
type TidyList struct {
	Head    string   `json:"head"`
	Commits []Commit `json:"commits"` // newest first
	Others  []string `json:"others"`  // other branches that hold some of these, and will keep the old ones
}

// TidyGroup is one commit to end up with.
type TidyGroup struct {
	Commits []string `json:"commits"` // the ones it is made of, oldest first
	Summary string   `json:"summary"` // empty to keep the message of a single commit
	Body    string   `json:"body"`
}

// TidyProblem is why commits can't be put in some order.
type TidyProblem struct {
	Commit string   `json:"commit"` // the one that doesn't fit
	Files  []string `json:"files"`  // where
}

// Tidyable lists the latest commits that are on no remote, down to the first merge.
// A repository's very first commit is left out, because everything stands on it.
func (r *Repo) Tidyable(ctx context.Context) (*TidyList, error) {
	out := &TidyList{Commits: []Commit{}, Others: []string{}}
	s, err := r.Status(ctx)
	if err != nil || s.Head == "" || s.Branch == "" || s.Operation != "" {
		return out, err
	}
	out.Head = s.Head
	list, err := r.log(ctx, 0, maxTidy, "--first-parent", s.Head, "--not", "--remotes")
	if err != nil {
		return nil, err
	}
	for _, c := range list {
		if len(c.Parents) != 1 {
			break
		}
		out.Commits = append(out.Commits, c)
	}
	if len(out.Commits) == 0 {
		return out, nil
	}
	oldest := out.Commits[len(out.Commits)-1].Hash
	res, err := r.read(ctx, "for-each-ref", "--contains", oldest, "--format=%(refname:lstrip=2)", "refs/heads")
	if err != nil {
		return nil, err
	}
	for name := range strings.FieldsSeq(res.out) {
		if name != s.Branch {
			out.Others = append(out.Others, name)
		}
	}
	return out, nil
}

// original is a commit as it is now.
type original struct {
	hash, tree, parent, name, email, date, message string
}

// originals reads the latest commits up to one, by hash.
func (r *Repo) originals(ctx context.Context, count int, head string) (map[string]original, error) {
	res, err := r.read(ctx, "log", "-z", "--no-show-signature", "--date=raw", "--max-count="+fmt.Sprint(count),
		"--format=%H%x1f%T%x1f%P%x1f%an%x1f%ae%x1f%ad%x1f%B", head, "--")
	if err != nil {
		return nil, err
	}
	commits := map[string]original{}
	for rec := range strings.SplitSeq(res.out, "\x00") {
		if f := strings.SplitN(rec, "\x1f", 7); len(f) == 7 {
			hash := strings.TrimSpace(f[0])
			commits[hash] = original{hash, f[1], f[2], f[3], f[4], f[5], f[6]}
		}
	}
	return commits, nil
}

// signing is how to sign new commits, if the user has that turned on.
func (r *Repo) signing(ctx context.Context) ([]string, error) {
	res, err := r.read(ctx, "config", "--type=bool", "--default=false", "--get", "commit.gpgsign")
	if err != nil || strings.TrimSpace(res.out) != "true" {
		return nil, err
	}
	return []string{"-S"}, nil
}

// recommit makes a commit by the same author as another one. Nothing points to it yet.
func (r *Repo) recommit(ctx context.Context, from original, tree, parent, message string, sign []string) (string, error) {
	author := withEnv(ctx, "GIT_AUTHOR_NAME="+from.name, "GIT_AUTHOR_EMAIL="+from.email, "GIT_AUTHOR_DATE=@"+from.date)
	args := append([]string{"commit-tree", tree, "-p", parent}, sign...)
	res, err := run(author, r.Path, slowTimeout, message, append(args, "-F", "-")...)
	return strings.TrimSpace(res.out), err
}

// CheckTidy says what is wrong with a new arrangement, or returns nil if it works.
func (r *Repo) CheckTidy(ctx context.Context, head string, groups []TidyGroup) (*TidyProblem, error) {
	_, problem, err := r.arrange(ctx, head, groups)
	return problem, err
}

// Tidy replaces the commits that Tidyable listed, all of them, with new ones. Head is
// the commit the list was made from. Groups come oldest first.
func (r *Repo) Tidy(ctx context.Context, head string, groups []TidyGroup) error {
	plan, problem, err := r.arrange(ctx, head, groups)
	if err != nil {
		return err
	}
	if problem != nil {
		return errors.New("Those commits can't go in that order.")
	}
	sign, err := r.signing(ctx)
	if err != nil {
		return err
	}
	tip := plan.base
	for i, g := range groups {
		first := plan.commits[g.Commits[0]]
		message := first.message
		if strings.TrimSpace(g.Summary) != "" {
			message = commitMessage(g.Summary, g.Body)
		}
		if len(g.Commits) == 1 && first.parent == tip && message == first.message {
			tip = first.hash // nothing about it has changed
			continue
		}
		if tip, err = r.recommit(ctx, first, plan.trees[i], tip, message, sign); err != nil {
			return err
		}
	}
	if tip == head {
		return errors.New("There is nothing to change.")
	}
	// Naming the old value makes Git refuse if the branch has moved in the meantime.
	return r.change(ctx, quickTimeout, "", "update-ref", "-m", "slipstream: tidy commits", "HEAD", tip, head)
}

type arrangement struct {
	base    string   // the commit that all of them stand on
	trees   []string // the files of each new commit
	commits map[string]original
}

// arrange works out the files of each new commit, without changing anything.
func (r *Repo) arrange(ctx context.Context, head string, groups []TidyGroup) (*arrangement, *TidyProblem, error) {
	fail := func(text string) (*arrangement, *TidyProblem, error) {
		return nil, nil, errors.New(text)
	}
	list, err := r.Tidyable(ctx)
	if err != nil {
		return nil, nil, err
	}
	if list.Head != head {
		return fail("The branch has changed since. Look again before tidying it.")
	}
	var want, have []string
	for _, g := range groups {
		if len(g.Commits) == 0 || len(g.Commits) > 1 && strings.TrimSpace(g.Summary) == "" {
			return fail("Write a summary for every commit.")
		}
		want = append(want, g.Commits...)
	}
	for _, c := range list.Commits {
		have = append(have, c.Hash)
	}
	slices.Sort(want)
	slices.Sort(have)
	if len(want) == 0 || !slices.Equal(want, have) {
		return fail("The branch has changed since. Look again before tidying it.")
	}

	commits, err := r.originals(ctx, len(list.Commits), head)
	if err != nil {
		return nil, nil, err
	}
	base := commits[list.Commits[len(list.Commits)-1].Hash].parent
	at, err := r.read(ctx, "rev-parse", "--verify", base+"^{tree}")
	if err != nil {
		return nil, nil, err
	}
	first := strings.TrimSpace(at.out)
	treeBefore := func(c original) string {
		if c.parent == base {
			return first
		}
		return commits[c.parent].tree
	}

	tree := first
	trees := []string{}
	for _, g := range groups {
		for _, hash := range g.Commits {
			c, ok := commits[hash]
			if !ok {
				return fail("The branch has changed since. Look again before tidying it.")
			}
			next, files, err := r.mergeTrees(ctx, treeBefore(c), tree, c.tree)
			if err != nil {
				return nil, nil, err
			}
			if len(files) > 0 {
				return nil, &TidyProblem{Commit: hash, Files: files}, nil
			}
			tree = next
		}
		trees = append(trees, tree)
	}
	if tree != commits[head].tree {
		// Each commit fits, but together they would not give the same files.
		return nil, &TidyProblem{Commit: groups[len(groups)-1].Commits[0], Files: []string{}}, nil
	}
	return &arrangement{base, trees, commits}, nil, nil
}

// mergeTrees makes the change from base to theirs on top of ours. It returns the new
// tree, or the files that clash.
func (r *Repo) mergeTrees(ctx context.Context, base, ours, theirs string) (tree string, clashes []string, err error) {
	switch {
	case base == ours || ours == theirs:
		return theirs, nil, nil
	case base == theirs:
		return ours, nil, nil
	}
	// Git only takes commits here until version 2.45, so wrap the trees in some. Nothing
	// points to them, and Git clears them away in time.
	wrap := func(tree string, parents ...string) (string, error) {
		who := withEnv(ctx, "GIT_AUTHOR_NAME=Slipstream", "GIT_AUTHOR_EMAIL=none", "GIT_AUTHOR_DATE=@1 +0000",
			"GIT_COMMITTER_NAME=Slipstream", "GIT_COMMITTER_EMAIL=none", "GIT_COMMITTER_DATE=@1 +0000")
		args := []string{"commit-tree", tree, "-m", "temporary"}
		for _, p := range parents {
			args = append(args, "-p", p)
		}
		res, err := r.read(who, args...)
		return strings.TrimSpace(res.out), err
	}
	from, err := wrap(base)
	if err != nil {
		return "", nil, err
	}
	var a, b string
	var errA, errB error
	var wg sync.WaitGroup
	wg.Go(func() { a, errA = wrap(ours, from) })
	wg.Go(func() { b, errB = wrap(theirs, from) })
	wg.Wait()
	if err := errors.Join(errA, errB); err != nil {
		return "", nil, err
	}
	res, err := r.read(ctx, "merge-tree", "--write-tree", "--no-messages", "--name-only", "-z", a, b)
	f := strings.Split(strings.TrimRight(res.out, "\x00"), "\x00")
	if err == nil {
		return f[0], nil, nil
	}
	var failed *Error
	if errors.As(err, &failed) && failed.Code == 1 && hashPattern.MatchString(f[0]) {
		if len(f) == 1 {
			return "", nil, err
		}
		return "", slices.Compact(f[1:]), nil
	}
	if errors.As(err, &failed) && failed.Code == 129 {
		return "", nil, errors.New("Moving commits needs Git 2.38 or newer. Update Git, then try again.")
	}
	return "", nil, err
}
