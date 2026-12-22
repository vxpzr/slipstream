package main

import (
	"context"
	"errors"
	"fmt"
	"html"
	"path/filepath"
	"regexp"
	"slices"
	"strings"

	"github.com/vxpzr/slipstream/internal/git"
	"github.com/vxpzr/slipstream/internal/github"
)

var (
	htmlBreak = regexp.MustCompile(`(?i)<br\s*/?>|</(p|div|li|h[1-6]|pre|tr|blockquote|summary)>`)
	htmlItem  = regexp.MustCompile(`(?i)<li[^>]*>`)
	htmlTag   = regexp.MustCompile(`<[^>]*>`)
	manyLines = regexp.MustCompile(`\n\s*\n\s*\n+`)
)

// plainText is what a comment says, without GitHub's HTML.
func plainText(text string) string {
	text = htmlBreak.ReplaceAllString(htmlItem.ReplaceAllString(text, "- "), "\n")
	text = html.UnescapeString(htmlTag.ReplaceAllString(text, ""))
	return strings.TrimSpace(manyLines.ReplaceAllString(text, "\n\n"))
}

func indent(text string) string { return "  " + strings.ReplaceAll(text, "\n", "\n  ") + "\n" }

func (j *agentJob) detail(ctx context.Context) (git.Slug, *github.PullDetail, error) {
	slug, err := j.slug(ctx)
	if err != nil {
		return slug, nil, err
	}
	if j.args.Number < 1 {
		return slug, nil, errors.New("Give the pull request's number.")
	}
	d, err := j.s.pulls.Detail(ctx, slug, j.args.Number)
	return slug, d, err
}

func (j *agentJob) pullRequest(ctx context.Context) (string, error) {
	_, d, err := j.detail(ctx)
	if err != nil {
		return "", err
	}
	var b strings.Builder
	fmt.Fprintf(&b, "#%d %s\n%s, by %s, %s into %s\n%s\n", d.Number, d.Title, d.State, d.Author.Login, d.Head, d.Base, d.URL)
	fmt.Fprintf(&b, "%d files, +%d -%d\nMerging: %s\n", d.Files, d.Added, d.Deleted, d.Merge.State)
	for _, c := range d.CheckRuns {
		fmt.Fprintf(&b, "Check %s: %s\n", c.State, c.Name)
	}
	if body := plainText(d.Body); body != "" {
		b.WriteString("\nDescription:\n" + indent(body))
	}
	for _, e := range d.Events {
		fmt.Fprintf(&b, "\n%s, %s, %s:\n", e.Author.Login, e.Kind, e.Time.Local().Format("2006-01-02 15:04"))
		if body := plainText(e.Body); body != "" {
			b.WriteString(indent(body))
		}
	}
	for _, t := range d.Threads {
		state := "open"
		if t.Resolved {
			state = "resolved"
		}
		fmt.Fprintf(&b, "\nConversation %s about %s, line %d, %s:\n", t.ID, t.Path, t.Line, state)
		for _, c := range t.Comments {
			fmt.Fprintf(&b, "  %s:\n%s", c.Author.Login, indent(plainText(c.Body)))
		}
	}
	if d.Partial {
		b.WriteString("\nThere is more on GitHub than this.\n")
	}
	return b.String(), nil
}

func (j *agentJob) pullRequestChanges(ctx context.Context) (string, error) {
	slug, err := j.slug(ctx)
	if err != nil {
		return "", err
	}
	files, err := j.s.pulls.Files(ctx, slug, j.args.Number)
	if err != nil {
		return "", err
	}
	list, by := []git.File{}, map[string]*git.Diff{}
	for _, f := range files.Files {
		list = append(list, f.File)
		by[f.Path] = f.Diff
	}
	var b strings.Builder
	found, err := diffs(&b, list, j.args.Path, "", func(f git.File) (*git.Diff, error) {
		if d := by[f.Path]; d != nil {
			return d, nil
		}
		return &git.Diff{Note: "GitHub doesn't show this one."}, nil
	})
	if err != nil {
		return "", err
	}
	if !found {
		return "", fmt.Errorf("That pull request doesn't change %s.", filepath.ToSlash(j.args.Path))
	}
	if files.Partial {
		b.WriteString("There are more files than this on GitHub.\n")
	}
	return b.String(), nil
}

// publish does something on GitHub once the user has allowed it. It never becomes
// something they aren't asked about, because other people see it.
func (j *agentJob) publish(ctx context.Context, ask AgentAsk, did string, do func(ctx context.Context) (string, error)) (string, error) {
	ask.Client, ask.Repo, ask.Path, ask.Local = j.client, j.name, j.repo.Path, false
	if err := j.s.permit(ctx, ask); err != nil {
		return "", err
	}
	j.s.changing.Lock()
	defer j.s.changing.Unlock()
	text, err := do(context.WithoutCancel(ctx))
	if err == nil {
		j.did = did
	}
	return text, err
}

func (j *agentJob) rerunBuild(ctx context.Context) (string, error) {
	slug, err := j.slug(ctx)
	if err != nil {
		return "", err
	}
	if j.args.Build < 1 {
		return "", errors.New("Give the build's id. Call builds to see it.")
	}
	build, err := j.s.pulls.github.Build(ctx, slug, j.args.Build)
	if err != nil {
		return "", err
	}
	if build.State == "running" || build.State == "waiting" {
		return "", errors.New("That build hasn't finished yet.")
	}
	failed := !j.args.AllJobs
	if failed && build.State != "failed" && build.State != "stopped" {
		return "", errors.New("Nothing failed in that build. Ask for all jobs to run the whole of it again.")
	}
	jobs := "Every job"
	if failed {
		jobs = "Only the ones that failed"
	}
	ask := AgentAsk{Wants: "run a build again", Label: "Run again", Text: build.Title, Facts: []AgentFact{
		{"Build", fmt.Sprintf("%s #%d", build.Name, build.Number)}, {"Branch", build.Branch}, {"Jobs", jobs}, {"Cost", "It can use up your GitHub Actions minutes"}}}
	return j.publish(ctx, ask, fmt.Sprintf("Started build #%d again", build.Number), func(ctx context.Context) (string, error) {
		return "It has started. Call builds in a few minutes to see how it went.", j.s.pulls.Rerun(ctx, slug, build.ID, failed)
	})
}

// speaker is who a comment will be from.
func (j *agentJob) speaker() AgentFact {
	name := "You"
	if u, err := j.s.pulls.github.CurrentUser(); err == nil && u != nil {
		name = u.Login
	}
	return AgentFact{"Posted as", name}
}

func pullFact(d *github.PullDetail) AgentFact {
	return AgentFact{"Pull request", fmt.Sprintf("#%d %s", d.Number, d.Title)}
}

func (j *agentJob) comment(ctx context.Context) (string, error) {
	text := strings.TrimSpace(j.args.Text)
	if text == "" {
		return "", errors.New("Write the comment first.")
	}
	slug, d, err := j.detail(ctx)
	if err != nil {
		return "", err
	}
	ask := AgentAsk{Wants: "comment on a pull request", Label: "Post comment", Text: text, Facts: []AgentFact{pullFact(d), j.speaker()}}
	return j.publish(ctx, ask, fmt.Sprintf("Commented on #%d", d.Number), func(ctx context.Context) (string, error) {
		return "Posted.", j.s.pulls.Comment(ctx, slug, d.Number, text)
	})
}

func (j *agentJob) replyToReview(ctx context.Context) (string, error) {
	text := strings.TrimSpace(j.args.Text)
	if text == "" {
		return "", errors.New("Write the reply first.")
	}
	slug, d, err := j.detail(ctx)
	if err != nil {
		return "", err
	}
	at := slices.IndexFunc(d.Threads, func(t github.Thread) bool { return t.ID == j.args.Thread })
	if at < 0 {
		return "", errors.New("There is no such conversation. Call pull_request to see them.")
	}
	t := d.Threads[at]
	ask := AgentAsk{Wants: "reply to a review", Label: "Post reply", Text: text, Facts: []AgentFact{pullFact(d), {"About", fmt.Sprintf("%s, line %d", t.Path, t.Line)}, j.speaker()}}
	if n := len(t.Comments); n > 0 {
		last := t.Comments[n-1]
		words := []rune(plainText(last.Body))
		if len(words) > 200 {
			words = append(words[:200], '…')
		}
		ask.Facts = append(ask.Facts, AgentFact{"In answer to", last.Author.Login + ": " + string(words)})
	}
	return j.publish(ctx, ask, fmt.Sprintf("Replied on #%d", d.Number), func(ctx context.Context) (string, error) {
		return "Posted.", j.s.pulls.Reply(ctx, slug, d.Number, t.ID, text)
	})
}

func (j *agentJob) mergePullRequest(ctx context.Context) (string, error) {
	slug, d, err := j.detail(ctx)
	if err != nil {
		return "", err
	}
	if d.State != "open" && d.State != "draft" {
		return "", fmt.Errorf("That pull request is already %s.", d.State)
	}
	if !d.Merge.Allowed {
		return "", errors.New("The user isn't allowed to merge in this repository.")
	}
	checks := "Nothing is in the way"
	switch d.Merge.State {
	case "ready":
	case "unstable":
		checks = "Some checks haven't passed"
	case "conflicts":
		return "", errors.New("It has conflicts, which have to be resolved on its branch first.")
	case "draft":
		return "", errors.New("It is a draft. The user has to mark it as ready first.")
	case "behind":
		return "", errors.New("Its branch has to be brought up to date first.")
	case "checking":
		return "", errors.New("GitHub is still working out whether it can be merged. Try again in a moment.")
	default:
		return "", errors.New("The repository's rules don't let it be merged yet. It may need an approval or a check to pass.")
	}
	method := j.args.Method
	if method == "" {
		if method = j.s.settings.Get().MergeMethod; !slices.Contains(d.Merge.Methods, method) {
			method = d.Merge.Default
		}
	}
	if !slices.Contains(d.Merge.Methods, method) {
		return "", fmt.Errorf("This repository allows only these methods: %s.", strings.Join(d.Merge.Methods, ", "))
	}
	how := map[string]string{"merge": "With a merge commit", "squash": "Squashed into one commit", "rebase": "By rebasing its commits"}[method]
	ask := AgentAsk{Wants: "merge a pull request", Label: "Merge", Facts: []AgentFact{pullFact(d), {"Merges", d.Head + " into " + d.Base}, {"How", how},
		{"Changes", fmt.Sprintf("%s, +%d −%d", plural(d.Files, "file"), d.Added, d.Deleted)}, {"Checks", checks}}}
	return j.publish(ctx, ask, fmt.Sprintf("Merged #%d", d.Number), func(ctx context.Context) (string, error) {
		return "Merged.", j.s.pulls.Merge(ctx, slug, d.Number, d.HeadSHA, method) // GitHub refuses if it was pushed to since
	})
}
