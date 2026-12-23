package git

import (
	"context"
	"errors"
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
