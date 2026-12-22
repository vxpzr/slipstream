package main

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/vxpzr/slipstream/internal/git"
	"github.com/vxpzr/slipstream/internal/github"
)

const maxAgentText = 60_000 // characters in one answer

// agentJob is one use of a tool.
type agentJob struct {
	s      *AgentService
	client string
	args   agentArgs
	repo   *git.Repo
	name   string

	did  string // what was changed, for the user
	step string // what undoes it in the timeline
}

var agentTools = map[string]func(*agentJob, context.Context) (string, error){
	"list_repositories": (*agentJob).listRepositories,
	"status":            (*agentJob).status,
	"diff":              (*agentJob).diff,
	"log":               (*agentJob).log,
	"show_commit":       (*agentJob).showCommit,
	"line_history":      (*agentJob).lineHistory,
	"branches":          (*agentJob).branches,
	"timeline":          (*agentJob).timeline,
	"pull_requests":     (*agentJob).pullRequests,
	"builds":            (*agentJob).builds,
	"commit":            (*agentJob).commit,
	"create_branch":     (*agentJob).createBranch,
	"switch_branch":     (*agentJob).switchBranch,
	"go_back":           (*agentJob).goBack,
	"pull":              (*agentJob).pull,
	"push":              (*agentJob).push,
	"open_pull_request": (*agentJob).openPullRequest,

	"search_history":       (*agentJob).searchHistory,
	"pull_request":         (*agentJob).pullRequest,
	"pull_request_changes": (*agentJob).pullRequestChanges,
	"rerun_build":          (*agentJob).rerunBuild,
	"comment":              (*agentJob).comment,
	"reply_to_review":      (*agentJob).replyToReview,
	"merge_pull_request":   (*agentJob).mergePullRequest,

	"conflicts":        (*agentJob).conflicts,
	"merge_branch":     (*agentJob).mergeBranch,
	"rebase_branch":    (*agentJob).rebaseBranch,
	"resolve_conflict": (*agentJob).resolveConflict,
	"finish_merge":     (*agentJob).finishMerge,
	"stop_merge":       (*agentJob).stopMerge,

	"stashes":          (*agentJob).stashes,
	"unpushed_commits": (*agentJob).unpushedCommits,
	"revert_commit":    (*agentJob).revertCommit,
	"copy_commit":      (*agentJob).copyCommit,
	"stash":            (*agentJob).stash,
	"restore_stash":    (*agentJob).restoreStash,
	"tidy_commits":     (*agentJob).tidyCommits,
}

func clipText(text string) string {
	if len(text) > maxAgentText {
		return strings.ToValidUTF8(text[:maxAgentText], "") + "\n\nThis was cut short, because it is too long."
	}
	return text
}

func when(unix int64) string { return time.Unix(unix, 0).Format("2006-01-02 15:04") }

func plural(n int, word string) string {
	if n == 1 {
		return "1 " + word
	}
	return fmt.Sprintf("%d %ss", n, word)
}

// --- Looking

func (j *agentJob) listRepositories(ctx context.Context) (string, error) {
	var b strings.Builder
	for i, r := range j.s.repos.Recents() {
		fmt.Fprintf(&b, "%s  %s", r.Name, r.Path)
		if i == 0 {
			b.WriteString("  (opened last)")
		}
		b.WriteString("\n")
	}
	if b.Len() == 0 {
		return "There are no repositories in Slipstream yet.", nil
	}
	return b.String(), nil
}

func (j *agentJob) status(ctx context.Context) (string, error) {
	s, err := j.repo.Status(ctx)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	if s.Branch == "" {
		fmt.Fprintf(&b, "Not on a branch, at commit %s\n", s.Head)
	} else {
		fmt.Fprintf(&b, "On branch %s\n", s.Branch)
	}
	if s.Upstream != "" {
		fmt.Fprintf(&b, "Follows %s: %d ahead, %d behind\n", s.Upstream, s.Ahead, s.Behind)
	} else if s.Branch != "" {
		b.WriteString("Not published to a remote\n")
	}
	if s.Bisect != nil {
		fmt.Fprintf(&b, "The user is looking for the commit that broke something. The files are at a commit being tested, and they go back to %s when it is over. Only the user can answer or stop it, in Slipstream. Nothing can be committed until then.\n", s.Bisect.From)
		if f := s.Bisect.Found; f != nil {
			fmt.Fprintf(&b, "It found %s  %s\n", f.Hash, f.Subject)
		}
	} else if s.Operation != "" {
		fmt.Fprintf(&b, "A %s is in progress. Call conflicts to see what is left, then finish_merge, or stop_merge to go back.\n", s.Operation)
	}
	list := func(title string, files []git.File) {
		if len(files) > 0 {
			fmt.Fprintf(&b, "\n%s:\n", title)
		}
		for _, f := range files {
			fmt.Fprintf(&b, "  %s %s", f.Kind, f.Path)
			if f.Orig != "" {
				fmt.Fprintf(&b, " (was %s)", f.Orig)
			}
			b.WriteString("\n")
		}
	}
	if s.Operation == "" && len(s.Conflicted) > 0 {
		b.WriteString("A stash left conflicts. Call conflicts to see them.\n")
	}
	list("Conflicts", s.Conflicted)
	list("Staged", s.Staged)
	list("Not staged", s.Unstaged)
	if len(s.Conflicted)+len(s.Staged)+len(s.Unstaged) == 0 {
		b.WriteString("\nNothing to commit\n")
	}
	return b.String(), nil
}

func writeDiff(b *strings.Builder, title string, d *git.Diff) {
	fmt.Fprintf(b, "=== %s  +%d -%d\n", title, d.Added, d.Deleted)
	if d.Note != "" {
		b.WriteString(d.Note + "\n")
	}
	if d.Binary {
		b.WriteString("A binary file\n")
	}
	for _, l := range d.Lines {
		if l.Kind != git.LineHunk {
			b.WriteString(l.Kind)
		}
		b.WriteString(l.Text + "\n")
	}
	if d.Truncated {
		b.WriteString("The rest is too long to show.\n")
	}
	b.WriteString("\n")
}

// diffs writes files until the answer is full, then only names the rest.
func diffs(b *strings.Builder, files []git.File, only, note string, get func(git.File) (*git.Diff, error)) (found bool, err error) {
	only = filepath.ToSlash(only)
	for _, f := range files {
		if only != "" && f.Path != only {
			continue
		}
		found = true
		title := f.Path + " (" + f.Kind + note + ")"
		if b.Len() > maxAgentText*3/4 {
			fmt.Fprintf(b, "=== %s  not shown, ask for it by its path\n", title)
			continue
		}
		d, err := get(f)
		if err != nil {
			return found, err
		}
		writeDiff(b, title, d)
	}
	return found, nil
}

func (j *agentJob) diff(ctx context.Context) (string, error) {
	s, err := j.repo.Status(ctx)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	staged, err := diffs(&b, s.Staged, j.args.Path, ", staged", func(f git.File) (*git.Diff, error) { return j.repo.Diff(ctx, f, true, "") })
	if err != nil {
		return "", err
	}
	unstaged, err := diffs(&b, s.Unstaged, j.args.Path, "", func(f git.File) (*git.Diff, error) { return j.repo.Diff(ctx, f, false, "") })
	if err != nil {
		return "", err
	}
	if !staged && !unstaged {
		return "There are no changes to show.", nil
	}
	return b.String(), nil
}

func (j *agentJob) log(ctx context.Context) (string, error) {
	limit := j.args.Limit
	if limit <= 0 {
		limit = 20
	}
	commits, err := j.repo.Log(ctx, j.args.AllBranches, j.args.Skip, min(limit, 100))
	if err != nil {
		return "", err
	}
	if len(commits) == 0 {
		return "There are no more commits.", nil
	}
	var b strings.Builder
	for _, c := range commits {
		fmt.Fprintf(&b, "%s  %s  %s  %s", c.Hash, when(c.Time), c.Author, c.Subject)
		if len(c.Refs) > 0 {
			fmt.Fprintf(&b, "  [%s]", strings.Join(c.Refs, ", "))
		}
		b.WriteString("\n")
	}
	return b.String(), nil
}

func (j *agentJob) searchHistory(ctx context.Context) (string, error) {
	found, err := j.repo.Search(ctx, j.args.Text, j.args.Code)
	if err != nil {
		return "", err
	}
	if len(found.Hits) == 0 {
		return "Nothing was found.", nil
	}
	var b strings.Builder
	for _, c := range found.Hits {
		fmt.Fprintf(&b, "%s  %s  %s  %s\n", c.Hash, when(c.Time), c.Author, c.Subject)
	}
	if found.Partial {
		b.WriteString("There are more than these.\n")
	}
	return b.String(), nil
}

func (j *agentJob) showCommit(ctx context.Context) (string, error) {
	c, err := j.repo.CommitInfo(ctx, j.args.Commit)
	if err != nil {
		return "", err
	}
	files, err := j.repo.CommitFiles(ctx, c.Hash)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%s\n%s, %s\n\n%s\n", c.Hash, c.Author, when(c.Time), c.Subject)
	if body := strings.TrimSpace(c.Body); body != "" {
		b.WriteString("\n" + body + "\n")
	}
	b.WriteString("\n")
	found, err := diffs(&b, files, j.args.Path, "", func(f git.File) (*git.Diff, error) { return j.repo.CommitDiff(ctx, c.Hash, f) })
	if err == nil && !found && j.args.Path != "" {
		err = fmt.Errorf("That commit didn't change %s.", j.args.Path)
	}
	return b.String(), err
}

func (j *agentJob) lineHistory(ctx context.Context) (string, error) {
	if !filepath.IsLocal(j.args.Path) {
		return "", errors.New("Give the file's path inside the repository.")
	}
	blame, err := j.repo.Blame(ctx, "", filepath.ToSlash(j.args.Path))
	if err != nil {
		return "", err
	}
	if blame.Binary {
		return "That is a binary file.", nil
	}
	from := max(j.args.FromLine, 1)
	to := len(blame.Lines)
	if j.args.ToLine > 0 {
		to = min(to, j.args.ToLine)
	}
	var b strings.Builder
	last := -1
	for i := from - 1; i < to; i++ {
		if c := blame.Commits[blame.From[i]]; blame.From[i] != last {
			last = blame.From[i]
			if c.Hash == "" {
				b.WriteString("--- not committed yet\n")
			} else {
				fmt.Fprintf(&b, "--- %s  %s  %s  %s\n", c.Hash, when(c.Time), c.Author, c.Subject)
			}
		}
		fmt.Fprintf(&b, "%d: %s\n", i+1, blame.Lines[i])
	}
	if b.Len() == 0 {
		return "There are no lines there.", nil
	}
	return b.String(), nil
}

func (j *agentJob) branches(ctx context.Context) (string, error) {
	list, err := j.repo.Branches(ctx)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	for _, r := range list {
		b.WriteString(r.Name)
		if r.Current {
			b.WriteString("  (current)")
		}
		if r.Remote {
			b.WriteString("  (remote)")
		} else if r.Upstream != "" {
			b.WriteString("  follows " + r.Upstream)
		}
		fmt.Fprintf(&b, "  %s\n", when(r.Time))
	}
	return b.String(), nil
}

func (j *agentJob) timeline(ctx context.Context) (string, error) {
	steps, err := j.repo.Timeline(ctx)
	if err != nil {
		return "", err
	}
	if len(steps) == 0 {
		return "Nothing has happened here yet.", nil
	}
	var b strings.Builder
	for _, t := range steps[:min(len(steps), 60)] {
		fmt.Fprintf(&b, "%s  %s  %s", t.ID, when(t.Time), t.Title)
		if t.By != "" {
			fmt.Fprintf(&b, "  (by %s)", t.By)
		}
		b.WriteString("\n")
	}
	return b.String(), nil
}

func (j *agentJob) slug(ctx context.Context) (git.Slug, error) {
	slug, err := j.repo.GitHub(ctx)
	if err != nil {
		return git.Slug{}, err
	}
	if slug == nil {
		return git.Slug{}, errors.New("This repository isn't on GitHub.")
	}
	return *slug, nil
}

func (j *agentJob) pullRequests(ctx context.Context) (string, error) {
	slug, err := j.slug(ctx)
	if err != nil {
		return "", err
	}
	page, err := j.s.pulls.List(ctx, slug, j.args.Closed, "")
	if err != nil {
		return "", err
	}
	if len(page.Pulls) == 0 {
		return "There are none.", nil
	}
	var b strings.Builder
	for _, p := range page.Pulls {
		fmt.Fprintf(&b, "#%d  %s  by %s  %s", p.Number, p.Title, p.Author.Login, p.State)
		if p.Review != "" {
			b.WriteString("  review: " + p.Review)
		}
		if p.Checks != "" {
			b.WriteString("  checks: " + p.Checks)
		}
		b.WriteString("\n")
	}
	if page.Next != "" {
		fmt.Fprintf(&b, "These are the latest of %d.\n", page.Total)
	}
	return b.String(), nil
}

func (j *agentJob) builds(ctx context.Context) (string, error) {
	slug, err := j.slug(ctx)
	if err != nil {
		return "", err
	}
	branch := j.args.Branch
	if branch == "" {
		s, err := j.repo.Status(ctx)
		if err != nil {
			return "", err
		}
		branch = s.Branch
	}
	list, err := j.s.pulls.Builds(ctx, slug, branch)
	if err != nil {
		return "", err
	}
	if len(list) == 0 {
		return "There are no builds of " + branch + ".", nil
	}
	var b strings.Builder
	for _, r := range list[:min(len(list), 10)] {
		fmt.Fprintf(&b, "%s  %s #%d  id %d  %s  %s  %s\n", r.State, r.Name, r.Number, r.ID, r.SHA, r.Title, r.URL)
	}
	jobs, err := j.s.pulls.Jobs(ctx, slug, list[0].ID)
	if err != nil {
		return "", err
	}
	b.WriteString("\nJobs of the newest one:\n")
	logs := 0
	for _, r := range jobs {
		fmt.Fprintf(&b, "%s  %s\n", r.State, r.Name)
		for _, step := range r.Steps {
			if step.State != "failed" || logs == 4 {
				continue
			}
			logs++
			fmt.Fprintf(&b, "  Failed at: %s\n", step.Name)
			log, err := j.s.pulls.StepLog(ctx, slug, r.ID, step)
			if err != nil {
				fmt.Fprintf(&b, "  Its log can't be read: %v\n", err)
				continue
			}
			for _, l := range log.Lines[max(0, len(log.Lines)-120):] {
				b.WriteString("    " + l.Text + "\n")
			}
		}
	}
	return b.String(), nil
}

// --- Changing. Each of these shows the user what will happen, and then makes sure that
// it is still what they were shown.

const searching = "The user is looking for the commit that broke something. They have to finish that in Slipstream first."

type agentPlan struct {
	ask AgentAsk
	did string
	do  func(ctx context.Context) (string, error)
}

func (j *agentJob) change(ctx context.Context, prepare func(ctx context.Context, s *git.Status) (*agentPlan, error)) (string, error) {
	before, err := j.repo.Status(ctx)
	if err != nil {
		return "", err
	}
	if before.Bisect != nil {
		return "", errors.New(searching)
	}
	if before.Operation != "" {
		return "", fmt.Errorf("A %s is in progress. Finish or stop it first.", before.Operation)
	}
	return j.changeFrom(ctx, before, prepare)
}

// during is change, for what can only be done in the middle of a merge or the like.
func (j *agentJob) during(ctx context.Context, prepare func(ctx context.Context, s *git.Status) (*agentPlan, error)) (string, error) {
	before, err := j.repo.Status(ctx)
	if err != nil {
		return "", err
	}
	if before.Bisect != nil {
		return "", errors.New(searching)
	}
	if before.Operation == "" && len(before.Conflicted) == 0 { // restoring a stash can leave conflicts by themselves
		return "", errors.New("Nothing is in progress.")
	}
	return j.changeFrom(ctx, before, prepare)
}

func (j *agentJob) changeFrom(ctx context.Context, before *git.Status, prepare func(ctx context.Context, s *git.Status) (*agentPlan, error)) (string, error) {
	plan, err := prepare(ctx, before)
	if err != nil {
		return "", err
	}
	plan.ask.Client, plan.ask.Repo, plan.ask.Path = j.client, j.name, j.repo.Path
	if err := j.s.permit(ctx, plan.ask); err != nil {
		return "", err
	}
	j.s.changing.Lock()
	defer j.s.changing.Unlock()
	// The user has said yes. Stopping half way would be worse than finishing.
	ctx = git.By(context.WithoutCancel(ctx), j.client)
	now, err := j.repo.Status(ctx)
	if err != nil {
		return "", err
	}
	if now.Head != before.Head || now.Branch != before.Branch || now.Operation != before.Operation || now.Step != before.Step {
		return "", errors.New("The repository changed while the user was deciding, so nothing was done. Look at it again first.")
	}
	last := j.lastStep(ctx)
	text, err := plan.do(ctx)
	if err != nil {
		return "", err
	}
	if step := j.lastStep(ctx); step != last {
		j.step = step
	}
	if j.did == "" {
		j.did = plan.did
	}
	return text, nil
}

func (j *agentJob) lastStep(ctx context.Context) string {
	if steps, err := j.repo.Timeline(ctx); err == nil && len(steps) > 0 {
		return steps[0].ID
	}
	return ""
}

func paths(files []git.File) []string {
	out := make([]string, len(files))
	for i, f := range files {
		out[i] = f.Path
	}
	return out
}

func (j *agentJob) commit(ctx context.Context) (string, error) {
	summary, body := strings.TrimSpace(j.args.Summary), strings.TrimSpace(j.args.Description)
	if summary == "" || strings.ContainsAny(summary, "\r\n") {
		return "", errors.New("Give a summary of one line.")
	}
	var files []string
	for _, f := range j.args.Files {
		if f = strings.TrimPrefix(filepath.ToSlash(f), "./"); !slices.Contains(files, f) {
			files = append(files, f)
		}
	}
	if len(files) == 0 {
		return "", errors.New("List the files to commit.")
	}
	return j.change(ctx, func(ctx context.Context, s *git.Status) (*agentPlan, error) {
		staged, unstaged := paths(s.Staged), paths(s.Unstaged)
		for _, f := range files {
			if !slices.Contains(staged, f) && !slices.Contains(unstaged, f) {
				return nil, fmt.Errorf("%s has no changes to commit. Call status to see which files do.", f)
			}
		}
		// Whatever is staged goes into a commit, so nothing may be there that isn't listed.
		only := func(staged []string) error {
			for _, f := range staged {
				if !slices.Contains(files, f) {
					return fmt.Errorf("The user has already staged %s, which would go into this commit too. List it as well, or ask them to unstage it.", f)
				}
			}
			return nil
		}
		if err := only(staged); err != nil {
			return nil, err
		}
		where := s.Branch
		if where == "" {
			where = "no branch"
		}
		text := summary
		if body != "" {
			text += "\n\n" + body
		}
		ask := AgentAsk{Wants: "commit " + plural(len(files), "file"), Label: "Commit", Local: true,
			Facts: []AgentFact{{"Branch", where}}, Text: text, Items: files}
		return &agentPlan{ask, "Committed " + quote(summary), func(ctx context.Context) (string, error) {
			if err := j.stage(ctx, files, only); err != nil {
				return "", err
			}
			hash, err := j.s.repos.Commit(ctx, j.repo.Path, summary, body)
			if err != nil {
				return "", err
			}
			return "Committed as " + hash, nil
		}}, nil
	})
}

// stage gets exactly these files ready to commit. If they may not be, it puts everything
// back to how it was staged before.
func (j *agentJob) stage(ctx context.Context, files []string, only func([]string) error) error {
	before, err := j.repo.Status(ctx)
	if err != nil {
		return err
	}
	if err := only(paths(before.Staged)); err != nil {
		return err
	}
	var add []string
	for _, f := range paths(before.Unstaged) {
		if slices.Contains(files, f) {
			add = append(add, f)
		}
	}
	if len(add) > 0 {
		if err := j.repo.Stage(ctx, add); err != nil {
			return err
		}
	}
	undo := func(err error) error {
		fresh := slices.DeleteFunc(add, func(f string) bool { return slices.Contains(paths(before.Staged), f) })
		if len(fresh) > 0 {
			err = errors.Join(err, j.repo.Unstage(ctx, fresh))
		}
		return err
	}
	if !j.s.settings.Get().CheckCommit {
		return nil
	}
	found, err := j.repo.CheckStaged(ctx)
	if err != nil {
		return undo(err)
	}
	if len(found) > 0 {
		var b strings.Builder
		b.WriteString("Nothing was committed, because of what Slipstream found in these files:\n")
		for _, f := range found {
			switch f.Kind {
			case "secret":
				fmt.Fprintf(&b, "%s, line %d: looks like %s\n", f.Path, f.Line, f.What)
			case "private":
				fmt.Fprintf(&b, "%s: a file like this %s\n", f.Path, f.What)
			default:
				fmt.Fprintf(&b, "%s: %s\n", f.Path, f.What)
			}
		}
		b.WriteString("Leave them out, or ask the user to commit them in Slipstream if they are sure.")
		return undo(errors.New(b.String()))
	}
	return nil
}

func (j *agentJob) createBranch(ctx context.Context) (string, error) {
	name := strings.TrimSpace(j.args.Name)
	return j.change(ctx, func(ctx context.Context, s *git.Status) (*agentPlan, error) {
		list, err := j.repo.Branches(ctx)
		if err != nil {
			return nil, err
		}
		if name == "" || slices.ContainsFunc(list, func(b git.Branch) bool { return !b.Remote && b.Name == name }) {
			return nil, errors.New("Give a name that no other branch has.")
		}
		ask := AgentAsk{Wants: "create a branch", Label: "Create branch", Local: true, Facts: []AgentFact{{"New branch", name}, {"From", from(s)}}}
		return &agentPlan{ask, "Created " + name, func(ctx context.Context) (string, error) {
			return "Now on " + name, j.s.repos.CreateBranch(ctx, j.repo.Path, name)
		}}, nil
	})
}

func from(s *git.Status) string {
	if s.Branch != "" {
		return s.Branch
	}
	return s.Head[:min(7, len(s.Head))]
}

func (j *agentJob) switchBranch(ctx context.Context) (string, error) {
	return j.change(ctx, func(ctx context.Context, s *git.Status) (*agentPlan, error) {
		list, err := j.repo.Branches(ctx)
		if err != nil {
			return nil, err
		}
		at := slices.IndexFunc(list, func(b git.Branch) bool { return b.Name == j.args.Name })
		if at < 0 {
			return nil, fmt.Errorf("There is no branch called %q. Call branches to see them.", j.args.Name)
		}
		b := list[at]
		if b.Current {
			return nil, errors.New("Already on " + b.Name + ".")
		}
		if b.Remote && b.Taken {
			return nil, errors.New("There is a local branch with that name. Switch to that one instead.")
		}
		ask := AgentAsk{Wants: "switch branch", Label: "Switch", Local: true, Facts: []AgentFact{{"From", from(s)}, {"To", b.Name}}}
		return &agentPlan{ask, "Switched to " + b.Name, func(ctx context.Context) (string, error) {
			return "Now on " + b.Name, j.s.repos.SwitchBranch(ctx, j.repo.Path, b.Name, b.Remote)
		}}, nil
	})
}

func (j *agentJob) goBack(ctx context.Context) (string, error) {
	return j.change(ctx, func(ctx context.Context, s *git.Status) (*agentPlan, error) {
		steps, err := j.repo.Timeline(ctx)
		if err != nil {
			return nil, err
		}
		at := slices.IndexFunc(steps, func(t git.Step) bool { return t.ID == j.args.Step })
		if at < 0 {
			return nil, errors.New("There is no such step. Call timeline to see them.")
		}
		if steps[at].Discard != "" || steps[at].Stash != nil {
			return nil, errors.New("Only the user can bring that back, in Slipstream's timeline.")
		}
		back, err := j.repo.Before(ctx, j.args.Step)
		if err != nil {
			return nil, err
		}
		if back.Problem != "" {
			return nil, errors.New(back.Problem)
		}
		ask := AgentAsk{Wants: "undo something", Label: "Go back", Local: true, Facts: []AgentFact{{"Back to before", steps[at].Title}}}
		for _, c := range back.Leaves {
			ask.Items = append(ask.Items, "Undoes "+quote(c.Subject))
		}
		for _, c := range back.Returns {
			ask.Items = append(ask.Items, "Brings back "+quote(c.Subject))
		}
		for _, m := range back.Branches {
			ask.Items = append(ask.Items, "Moves the branch "+m.Branch)
		}
		return &agentPlan{ask, "Went back to before: " + steps[at].Title, func(ctx context.Context) (string, error) {
			_, err := j.s.repos.GoBack(ctx, j.repo.Path, j.args.Step)
			return "Everything is back to how it was before that step.", err
		}}, nil
	})
}

func (j *agentJob) pull(ctx context.Context) (string, error) {
	return j.change(ctx, func(ctx context.Context, s *git.Status) (*agentPlan, error) {
		if s.Upstream == "" {
			return nil, errors.New("This branch doesn't follow a remote one, so there is nothing to pull.")
		}
		ask := AgentAsk{Wants: "pull", Label: "Pull", Local: true, Facts: []AgentFact{{"From", s.Upstream}, {"Into", s.Branch}}}
		return &agentPlan{ask, "Pulled " + s.Branch, func(ctx context.Context) (string, error) {
			if err := j.s.repos.Pull(ctx, j.repo.Path); err != nil {
				return "", err
			}
			return j.status(ctx)
		}}, nil
	})
}

func (j *agentJob) push(ctx context.Context) (string, error) {
	return j.change(ctx, func(ctx context.Context, s *git.Status) (*agentPlan, error) {
		switch {
		case s.Branch == "" || s.Head == "":
			return nil, errors.New("Switch to a branch with commits first.")
		case !s.HasRemote:
			return nil, errors.New("This repository has no remote to push to.")
		case s.Upstream != "" && s.Behind > 0:
			return nil, errors.New("The remote has commits that aren't here. Pull first.")
		case s.Upstream != "" && s.Ahead == 0:
			return nil, errors.New("Everything is already pushed.")
		}
		ask := AgentAsk{Wants: "push " + plural(s.Ahead, "commit"), Label: "Push", Facts: []AgentFact{{"Branch", s.Branch}, {"To", s.Upstream}}}
		if s.Upstream == "" {
			ask.Wants, ask.Facts[1].Text = "publish a branch", "A new branch on the remote"
		} else {
			commits, err := j.repo.Unpushed(ctx, 50)
			if err != nil {
				return nil, err
			}
			for _, c := range commits {
				ask.Items = append(ask.Items, c.Subject)
			}
		}
		return &agentPlan{ask, "Pushed " + s.Branch, func(ctx context.Context) (string, error) {
			return "Pushed " + s.Branch, j.s.repos.Push(ctx, j.repo.Path)
		}}, nil
	})
}

func (j *agentJob) openPullRequest(ctx context.Context) (string, error) {
	slug, err := j.slug(ctx)
	if err != nil {
		return "", err
	}
	title := strings.TrimSpace(j.args.Title)
	return j.change(ctx, func(ctx context.Context, s *git.Status) (*agentPlan, error) {
		if title == "" {
			return nil, errors.New("Give the pull request a title.")
		}
		if s.Upstream == "" || s.Ahead > 0 {
			return nil, errors.New("Push the branch first.")
		}
		start, err := j.s.pulls.Start(ctx, j.repo.Path, slug)
		if err != nil {
			return nil, err
		}
		if start.Open != 0 {
			return nil, fmt.Errorf("This branch already has a pull request, #%d.", start.Open)
		}
		source, base := start.Source, j.args.Base
		if base == "" {
			base = start.Default
		}
		if !slices.Contains(source.Bases, base) {
			return nil, fmt.Errorf("There is no branch called %q on GitHub to merge into.", base)
		}
		commits, err := j.s.pulls.CommitsSince(ctx, j.repo.Path, source.Remote, base)
		if err != nil {
			return nil, err
		}
		if len(commits) == 0 {
			return nil, fmt.Errorf("There is nothing here that isn't already in %s.", base)
		}
		head := source.Head.Owner + ":" + source.HeadBranch
		text := title
		if body := strings.TrimSpace(j.args.Description); body != "" {
			text += "\n\n" + body
		}
		ask := AgentAsk{Wants: "open a pull request", Label: "Open pull request", Text: text,
			Facts: []AgentFact{{"On GitHub", slug.Owner + "/" + slug.Name}, {"Merges", head + " into " + base}}}
		if j.args.Draft {
			ask.Wants = "open a draft pull request"
		}
		for _, c := range commits {
			ask.Items = append(ask.Items, c.Subject)
		}
		return &agentPlan{ask, "Opened a pull request", func(ctx context.Context) (string, error) {
			number, err := j.s.pulls.Create(ctx, slug, github.NewPull{Title: title, Body: j.args.Description, Head: head, Base: base, Draft: j.args.Draft})
			return fmt.Sprintf("Opened https://github.com/%s/%s/pull/%d", slug.Owner, slug.Name, number), err
		}}, nil
	})
}
