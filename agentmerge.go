package main

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"github.com/vxpzr/slipstream/internal/git"
)

// --- Joining branches

// branch finds a branch by the name an AI app gives.
func (j *agentJob) branch(ctx context.Context, name string) (git.Branch, error) {
	list, err := j.repo.Branches(ctx)
	if err != nil {
		return git.Branch{}, err
	}
	at := slices.IndexFunc(list, func(b git.Branch) bool { return b.Name == name })
	if at < 0 {
		return git.Branch{}, fmt.Errorf("There is no branch called %q. Call branches to see them.", name)
	}
	return list[at], nil
}

// ended puts how a merge or the like went into words, and corrects what the user is told.
func (j *agentJob) ended(ctx context.Context, out *git.Outcome, err error, done, current string) (string, error) {
	if err != nil {
		return "", err
	}
	switch out.State {
	case "current":
		j.did = current
		return current + ".", nil
	case "conflicts":
		s, err := j.repo.Status(ctx)
		if err != nil {
			return "", err
		}
		j.did = "Stopped at conflicts in " + plural(len(s.Conflicted), "file")
		return "It stopped at conflicts in:\n" + strings.Join(paths(s.Conflicted), "\n") + "\n\nCall conflicts to see them. Settle each file with resolve_conflict, then call finish_merge. stop_merge puts everything back.", nil
	}
	return done + ". The branch is now at " + out.After, nil
}

func (j *agentJob) mergeBranch(ctx context.Context) (string, error) {
	return j.change(ctx, func(ctx context.Context, s *git.Status) (*agentPlan, error) {
		b, err := j.branch(ctx, j.args.Name)
		if err != nil {
			return nil, err
		}
		d, err := j.repo.Compare(ctx, b.Name, b.Remote)
		if err != nil {
			return nil, err
		}
		if d.Theirs == 0 {
			return nil, fmt.Errorf("Everything in %s is already here.", b.Name)
		}
		ask := AgentAsk{Wants: "merge a branch", Label: "Merge", Local: true, Facts: []AgentFact{{"Merge", b.Name}, {"Into", from(s)}, {"Brings in", plural(d.Theirs, "commit")}}}
		return &agentPlan{ask, "Merged " + b.Name, func(ctx context.Context) (string, error) {
			out, err := j.s.repos.Merge(ctx, j.repo.Path, b.Name, b.Remote)
			return j.ended(ctx, out, err, "Merged", "Already up to date")
		}}, nil
	})
}

func (j *agentJob) rebaseBranch(ctx context.Context) (string, error) {
	return j.change(ctx, func(ctx context.Context, s *git.Status) (*agentPlan, error) {
		b, err := j.branch(ctx, j.args.Name)
		if err != nil {
			return nil, err
		}
		pushed, err := j.repo.PushedSince(ctx, b.Name, b.Remote)
		if err != nil {
			return nil, err
		}
		if pushed > 0 {
			return nil, errors.New("Some of these commits are already pushed, and rebasing would replace them. Merge instead, or ask the user to rebase in Slipstream.")
		}
		d, err := j.repo.Compare(ctx, b.Name, b.Remote)
		if err != nil {
			return nil, err
		}
		if d.Theirs == 0 {
			return nil, fmt.Errorf("Everything in %s is already here.", b.Name)
		}
		ask := AgentAsk{Wants: "rebase a branch", Label: "Rebase", Local: true, Facts: []AgentFact{{"Moves", plural(d.Ours, "commit") + " of " + from(s)}, {"Onto", b.Name}}}
		return &agentPlan{ask, "Rebased onto " + b.Name, func(ctx context.Context) (string, error) {
			out, err := j.s.repos.Rebase(ctx, j.repo.Path, b.Name, b.Remote)
			return j.ended(ctx, out, err, "Rebased", "Already up to date")
		}}, nil
	})
}

// sideNames says whose version ours and theirs are. In a rebase Git has them the other
// way round from what people expect.
func sideNames(s *git.Status) (ours, theirs string) {
	switch s.Operation {
	case "rebase":
		return "the branch it is moving onto", s.Rebasing
	case "merge":
		return s.Branch, s.Merging
	case "revert":
		return s.Branch, "the revert"
	case "":
		return "what was here", "the stash"
	}
	return s.Branch, "the copied commit"
}

func (j *agentJob) conflicts(ctx context.Context) (string, error) {
	s, err := j.repo.Status(ctx)
	if err != nil {
		return "", err
	}
	if len(s.Conflicted) == 0 {
		if s.Operation != "" && s.Bisect == nil {
			return "No conflicts are left. Call finish_merge to finish the " + s.Operation + ".", nil
		}
		return "There are no conflicts.", nil
	}
	var b strings.Builder
	ours, theirs := sideNames(s)
	fmt.Fprintf(&b, "ours is %s, theirs is %s\n", ours, theirs)
	found := false
	for _, f := range s.Conflicted {
		if j.args.Path != "" && f.Path != filepath.ToSlash(j.args.Path) {
			continue
		}
		found = true
		fmt.Fprintf(&b, "\n=== %s\n", f.Path)
		if b.Len() > maxAgentText*3/4 {
			b.WriteString("Not shown, ask for it by its path\n")
			continue
		}
		c, err := j.repo.Conflict(ctx, f.Path)
		if err != nil {
			b.WriteString(err.Error() + "\n")
			continue
		}
		switch {
		case c.OursDeleted:
			b.WriteString("Shown as a whole: ours deleted it, and theirs changed it.\n")
		case c.TheirsDeleted:
			b.WriteString("Shown as a whole: theirs deleted it, and ours changed it.\n")
		case c.Whole:
			b.WriteString("Shown as a whole: it isn't text.\n")
		case c.Open == 0:
			b.WriteString("It has no conflict markers left. Call resolve_conflict without choices.\n")
		}
		n := 0
		for _, block := range c.Blocks {
			if !block.Conflict {
				writeLines(&b, "  ", block.Before)
				if block.Hidden > 0 {
					fmt.Fprintf(&b, "  (%d more lines)\n", block.Hidden)
				}
				writeLines(&b, "  ", block.After)
				continue
			}
			n++
			fmt.Fprintf(&b, "Conflict %d, ours:\n", n)
			writeLines(&b, "< ", block.Ours)
			fmt.Fprintf(&b, "Conflict %d, theirs:\n", n)
			writeLines(&b, "> ", block.Theirs)
		}
	}
	if !found {
		return "", fmt.Errorf("%s has no conflicts.", j.args.Path)
	}
	return b.String(), nil
}

func writeLines(b *strings.Builder, start string, lines []string) {
	for _, l := range lines {
		b.WriteString(start + l + "\n")
	}
}

func (j *agentJob) resolveConflict(ctx context.Context) (string, error) {
	path := filepath.ToSlash(j.args.Path)
	return j.during(ctx, func(ctx context.Context, s *git.Status) (*agentPlan, error) {
		if !slices.Contains(paths(s.Conflicted), path) {
			return nil, fmt.Errorf("%s has no conflicts. Call conflicts to see which files do.", path)
		}
		c, err := j.repo.Conflict(ctx, path)
		if err != nil {
			return nil, err
		}
		want := c.Open
		if c.Whole {
			want = 1
		}
		choices := j.args.Choices
		if len(choices) != want {
			return nil, fmt.Errorf("%s needs %s, not %d.", path, plural(want, "choice"), len(choices))
		}
		ours, theirs := sideNames(s)
		words := map[string]string{"ours": "Keep the version from " + ours, "theirs": "Keep the version from " + theirs,
			"both": "Keep both, " + ours + " first", "flipped": "Keep both, " + theirs + " first"}
		ask := AgentAsk{Wants: "resolve conflicts", Label: "Resolve", Local: true, Facts: []AgentFact{{"File", path}}}
		if want == 0 {
			ask.Facts = append(ask.Facts, AgentFact{"How", "As the file is now, edited by hand or by the app"})
		}
		for i, choice := range choices {
			text, ok := words[choice]
			if !ok || c.Whole && choice != "ours" && choice != "theirs" {
				return nil, fmt.Errorf("%q isn't a choice here.", choice)
			}
			if c.Whole && (choice == "ours" && c.OursDeleted || choice == "theirs" && c.TheirsDeleted) {
				text = "Delete the file"
			}
			if want > 1 {
				text = fmt.Sprintf("Conflict %d: %s", i+1, text)
			}
			ask.Items = append(ask.Items, text)
		}
		return &agentPlan{ask, "Resolved " + path, func(ctx context.Context) (string, error) {
			// The user was shown this version of the file.
			now, err := j.repo.Conflict(ctx, path)
			if err == nil && now.Tag != c.Tag {
				err = fmt.Errorf("%s has changed since. Look at it again.", path)
			}
			if err == nil && c.Whole {
				err = j.repo.ResolveWhole(ctx, path, choices[0] == "theirs")
			} else if err == nil {
				err = j.repo.Resolve(ctx, path, c.Tag, choices)
			}
			if err != nil {
				return "", err
			}
			left, err := j.repo.Status(ctx)
			if err != nil {
				return "", err
			}
			if n := len(left.Conflicted); n > 0 {
				return fmt.Sprintf("Resolved. %s left with conflicts.", plural(n, "file")), nil
			}
			if left.Operation == "" {
				return "Resolved, and no conflicts are left.", nil
			}
			return "Resolved, and no conflicts are left. Call finish_merge.", nil
		}}, nil
	})
}

func (j *agentJob) finishMerge(ctx context.Context) (string, error) {
	return j.during(ctx, func(ctx context.Context, s *git.Status) (*agentPlan, error) {
		if len(s.Conflicted) > 0 {
			return nil, errors.New("These files still have conflicts: " + strings.Join(paths(s.Conflicted), ", "))
		}
		op := s.Operation
		ask := AgentAsk{Wants: "finish a " + op, Label: "Finish", Local: true, Items: paths(s.Staged)}
		if branch := from(s); op != "rebase" {
			ask.Facts = append(ask.Facts, AgentFact{"Branch", branch})
		} else {
			ask.Facts = append(ask.Facts, AgentFact{"Branch", s.Rebasing})
		}
		return &agentPlan{ask, "Finished the " + op, func(ctx context.Context) (string, error) {
			out, err := j.s.repos.Continue(ctx, j.repo.Path)
			return j.ended(ctx, out, err, "Finished", "Finished with nothing to add")
		}}, nil
	})
}

func (j *agentJob) stopMerge(ctx context.Context) (string, error) {
	return j.during(ctx, func(ctx context.Context, s *git.Status) (*agentPlan, error) {
		if s.Operation == "" {
			return nil, errors.New("Nothing is in progress. These conflicts came from a stash.")
		}
		// Conflicts resolved so far can't be brought back, so this always asks.
		ask := AgentAsk{Wants: "stop a " + s.Operation, Label: "Stop it", Text: "Your branch goes back to how it was before. Conflicts that were resolved since are lost."}
		return &agentPlan{ask, "Stopped the " + s.Operation, func(ctx context.Context) (string, error) {
			return "Stopped. The branch is back where it was.", j.s.repos.Abort(ctx, j.repo.Path)
		}}, nil
	})
}

// --- Cleaning up commits

func (j *agentJob) stashes(ctx context.Context) (string, error) {
	list, err := j.repo.Stashes(ctx)
	if err != nil {
		return "", err
	}
	if len(list) == 0 {
		return "There are no stashes.", nil
	}
	var b strings.Builder
	for _, s := range list {
		files, err := j.repo.StashFiles(ctx, s)
		if err != nil {
			return "", err
		}
		fmt.Fprintf(&b, "%s  %s  from %s  %s\n%s\n", s.Hash, when(s.Time), s.Branch, s.Message, indent(strings.Join(paths(files), "\n")))
	}
	return b.String(), nil
}

func (j *agentJob) unpushedCommits(ctx context.Context) (string, error) {
	list, err := j.repo.Tidyable(ctx)
	if err != nil {
		return "", err
	}
	if len(list.Commits) == 0 {
		return "There are no commits to tidy. They have to be on this branch, not pushed, and newer than the last merge.", nil
	}
	var b strings.Builder
	for _, c := range slices.Backward(list.Commits) {
		fmt.Fprintf(&b, "%s  %s  %s\n", c.Hash, c.Author, c.Subject)
		if body := strings.TrimSpace(c.Body); body != "" {
			b.WriteString(indent(body))
		}
	}
	return b.String(), nil
}

func (j *agentJob) revertCommit(ctx context.Context) (string, error) {
	return j.change(ctx, func(ctx context.Context, s *git.Status) (*agentPlan, error) {
		c, err := j.repo.CommitInfo(ctx, j.args.Commit)
		if err != nil {
			return nil, err
		}
		ask := AgentAsk{Wants: "revert a commit", Label: "Revert", Local: true, Text: c.Subject, Facts: []AgentFact{{"Branch", from(s)}, {"Commit", c.Hash[:7] + " by " + c.Author}}}
		return &agentPlan{ask, "Reverted " + quote(c.Subject), func(ctx context.Context) (string, error) {
			out, err := j.s.repos.Revert(ctx, j.repo.Path, c.Hash)
			return j.ended(ctx, out, err, "Reverted", "There was nothing left to revert")
		}}, nil
	})
}

func (j *agentJob) copyCommit(ctx context.Context) (string, error) {
	return j.change(ctx, func(ctx context.Context, s *git.Status) (*agentPlan, error) {
		c, err := j.repo.CommitInfo(ctx, j.args.Commit)
		if err != nil {
			return nil, err
		}
		to := j.args.Branch
		here := to == "" || to == s.Branch
		if here {
			to = from(s)
		} else if b, err := j.branch(ctx, to); err != nil {
			return nil, err
		} else if b.Remote {
			return nil, errors.New("That is a remote branch. Choose a local one.")
		}
		ask := AgentAsk{Wants: "copy a commit", Label: "Copy", Local: true, Text: c.Subject, Facts: []AgentFact{{"Commit", c.Hash[:7] + " by " + c.Author}, {"To", to}}}
		return &agentPlan{ask, "Copied " + quote(c.Subject) + " to " + to, func(ctx context.Context) (string, error) {
			if here {
				out, err := j.s.repos.Pick(ctx, j.repo.Path, c.Hash)
				return j.ended(ctx, out, err, "Copied", "Those changes are already here")
			}
			fresh, err := j.s.repos.CopyTo(ctx, j.repo.Path, c.Hash, to)
			if err == nil && !fresh {
				j.did = to + " already has those changes"
				return j.did + ".", nil
			}
			return "Copied to " + to + ".", err
		}}, nil
	})
}

func (j *agentJob) stash(ctx context.Context) (string, error) {
	return j.change(ctx, func(ctx context.Context, s *git.Status) (*agentPlan, error) {
		files := paths(s.Staged)
		for _, f := range paths(s.Unstaged) {
			if !slices.Contains(files, f) {
				files = append(files, f)
			}
		}
		if len(files) == 0 {
			return nil, errors.New("There are no changes to stash.")
		}
		message := strings.TrimSpace(j.args.Message)
		ask := AgentAsk{Wants: "stash your changes", Label: "Stash", Local: true, Text: message, Items: files}
		return &agentPlan{ask, "Stashed " + plural(len(files), "file"), func(ctx context.Context) (string, error) {
			return "Stashed. Call stashes for its id.", j.s.repos.StashSave(ctx, j.repo.Path, message)
		}}, nil
	})
}

func (j *agentJob) restoreStash(ctx context.Context) (string, error) {
	return j.change(ctx, func(ctx context.Context, s *git.Status) (*agentPlan, error) {
		list, err := j.repo.Stashes(ctx)
		if err != nil {
			return nil, err
		}
		at := slices.IndexFunc(list, func(s git.Stash) bool { return s.Hash == j.args.Stash })
		if at < 0 {
			return nil, errors.New("There is no such stash. Call stashes to see them.")
		}
		files, err := j.repo.StashFiles(ctx, list[at])
		if err != nil {
			return nil, err
		}
		ask := AgentAsk{Wants: "restore a stash", Label: "Restore", Local: true, Text: list[at].Message, Items: paths(files), Facts: []AgentFact{{"Made", when(list[at].Time)}}}
		return &agentPlan{ask, "Restored a stash", func(ctx context.Context) (string, error) {
			err := j.s.repos.StashRestore(ctx, j.repo.Path, list[at].Hash)
			if now, look := j.repo.Status(ctx); err != nil && look == nil && len(now.Conflicted) > 0 {
				j.did = "Restored a stash, with conflicts in " + plural(len(now.Conflicted), "file")
				return err.Error() + " Call conflicts to see them, and settle each with resolve_conflict.", nil
			}
			return "The changes are back.", err
		}}, nil
	})
}

func (j *agentJob) tidyCommits(ctx context.Context) (string, error) {
	return j.change(ctx, func(ctx context.Context, s *git.Status) (*agentPlan, error) {
		list, err := j.repo.Tidyable(ctx)
		if err != nil {
			return nil, err
		}
		subject := map[string]string{}
		for _, c := range list.Commits {
			subject[c.Hash] = c.Subject
		}
		var groups []git.TidyGroup
		ask := AgentAsk{Wants: "tidy your commits", Label: "Tidy", Local: true,
			Facts: []AgentFact{{"Branch", from(s)}, {"Result", fmt.Sprintf("%s become %d, oldest first", plural(len(list.Commits), "commit"), len(j.args.Result))}}}
		for _, g := range j.args.Result {
			if strings.ContainsAny(g.Summary, "\r\n") {
				return nil, errors.New("A summary has to be one line.")
			}
			groups = append(groups, git.TidyGroup{Commits: g.Commits, Summary: g.Summary, Body: g.Description})
			old := make([]string, len(g.Commits))
			for i, hash := range g.Commits {
				old[i] = quote(subject[hash])
			}
			text := strings.Join(old, " and ")
			if g.Summary != "" {
				text = quote(g.Summary) + ", from " + text
			}
			ask.Items = append(ask.Items, text)
		}
		problem, err := j.repo.CheckTidy(ctx, list.Head, groups)
		if err != nil {
			return nil, err
		}
		if problem != nil {
			return nil, fmt.Errorf("That order doesn't work. %s doesn't fit there, because of: %s", quote(subject[problem.Commit]), strings.Join(problem.Files, ", "))
		}
		if len(list.Others) > 0 {
			ask.Facts = append(ask.Facts, AgentFact{"Unchanged on", strings.Join(list.Others, ", ")})
		}
		return &agentPlan{ask, "Tidied commits", func(ctx context.Context) (string, error) {
			if err := j.s.repos.Tidy(ctx, j.repo.Path, list.Head, groups); err != nil {
				return "", err
			}
			return j.unpushedCommits(ctx)
		}}, nil
	})
}
