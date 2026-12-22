package git

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const nineLines = "1\n2\n3\n4\n5\n6\n7\n8\n9\n"

// tidying has a pushed commit, then a, b and c, which change different parts of f, and
// then d, which changes the same line as a.
func tidying(t *testing.T) (*Repo, []string) {
	r := newRepo(t)
	write(t, r, "f", nineLines)
	commit(t, r, "base", "f")
	dir := t.TempDir()
	gitIn(t, dir, "init", "-q", "--bare")
	gitIn(t, r.Path, "remote", "add", "origin", dir)
	must(t, r.Push(ctx))
	text := nineLines
	hashes := []string{}
	for _, s := range [][3]string{{"a", "1\n", "one\n"}, {"b", "5\n", "five\n"}, {"c", "9\n", "nine\n"}, {"d", "one\n", "ONE\n"}} {
		text = strings.Replace(text, s[1], s[2], 1)
		write(t, r, "f", text)
		hashes = append(hashes, commit(t, r, s[0], "f"))
	}
	return r, hashes
}

func subjects(t *testing.T, r *Repo) string {
	t.Helper()
	log, err := r.Log(ctx, false, 0, 20)
	must(t, err)
	out := []string{}
	for _, c := range log {
		out = append(out, c.Subject)
	}
	slices.Reverse(out)
	return strings.Join(out, " ")
}

func one(hash string) TidyGroup { return TidyGroup{Commits: []string{hash}} }

func show(t *testing.T, r *Repo, args ...string) string {
	t.Helper()
	res, err := r.read(ctx, args...)
	must(t, err)
	return strings.TrimSpace(res.out)
}

func TestTidyReordersCombinesAndRenames(t *testing.T) {
	r, h := tidying(t)
	gitIn(t, r.Path, "-c", "user.name=Someone", "-c", "user.email=s@example.com", "commit", "-q", "--amend", "--reset-author",
		"--date=2020-01-02T03:04:05+0100", "-m", "d")
	head := status(t, r).Head
	h[3] = head
	write(t, r, "f", strings.Replace(read(t, r, "f"), "7\n", "not committed\n", 1))
	write(t, r, "new", "staged\n")
	must(t, r.Stage(ctx, []string{"new"}))
	before := status(t, r)
	list, err := r.Tidyable(ctx)
	must(t, err)
	if len(list.Commits) != 4 || list.Commits[0].Hash != head || len(list.Others) != 0 {
		t.Fatalf("%+v", list)
	}
	step(t, r, "tidy", "tidied", func() error {
		return r.Tidy(ctx, head, []TidyGroup{
			one(h[2]), one(h[0]), {Commits: []string{h[3]}, Summary: "renamed", Body: "why"}, {Commits: []string{h[1]}},
		})
	})
	if got := subjects(t, r); got != "base c a renamed b" {
		t.Fatal(got)
	}
	if got := show(t, r, "log", "-1", "--skip=1", "--format=%an %ae %aI|%cn|%B"); got != "Someone s@example.com 2020-01-02T03:04:05+01:00|Test|renamed\n\nwhy" {
		t.Fatal(got)
	}
	if show(t, r, "diff", head, "HEAD") != "" {
		t.Fatal("the files changed")
	}
	after := status(t, r)
	if after.Branch != "main" || !slices.Equal(after.Staged, before.Staged) || !slices.Equal(after.Unstaged, before.Unstaged) || !strings.Contains(read(t, r, "f"), "not committed") {
		t.Fatalf("%+v", after)
	}
	back(t, r, "tidied")
	if s := status(t, r); s.Head != head || s.Branch != "main" || !strings.Contains(read(t, r, "f"), "not committed") || len(s.Staged) != 1 {
		t.Fatalf("%+v", s)
	}
}

func TestTidyCombinesApartCommits(t *testing.T) {
	r, h := tidying(t)
	must(t, r.Tidy(ctx, h[3], []TidyGroup{{Commits: []string{h[0], h[3]}, Summary: "a and d"}, one(h[1]), one(h[2])}))
	if got := subjects(t, r); got != "base a and d b c" {
		t.Fatal(got)
	}
	if got := show(t, r, "show", "HEAD~2:f"); got != strings.TrimSpace(strings.Replace(nineLines, "1\n", "ONE\n", 1)) {
		t.Fatal(got)
	}
}

func TestTidyKeepsUntouchedCommits(t *testing.T) {
	r, h := tidying(t)
	must(t, r.Tidy(ctx, h[3], []TidyGroup{one(h[0]), one(h[1]), {Commits: []string{h[2]}, Summary: "C"}, one(h[3])}))
	if show(t, r, "rev-parse", "HEAD~2") != h[1] || subjects(t, r) != "base a b C d" {
		t.Fatal(subjects(t, r))
	}
	if err := r.Tidy(ctx, status(t, r).Head, nil); err == nil {
		t.Fatal("tidied into nothing")
	}
}

func TestTidyRefuses(t *testing.T) {
	r, h := tidying(t)
	p, err := r.CheckTidy(ctx, h[3], []TidyGroup{one(h[3]), one(h[0]), one(h[1]), one(h[2])})
	must(t, err)
	if p == nil || p.Commit != h[3] || !slices.Equal(p.Files, []string{"f"}) {
		t.Fatalf("%+v", p)
	}
	for name, groups := range map[string][]TidyGroup{
		"a clash":            {one(h[3]), one(h[0]), one(h[1]), one(h[2])},
		"a missing commit":   {one(h[0]), one(h[1]), one(h[2])},
		"a doubled commit":   {one(h[0]), one(h[1]), one(h[2]), one(h[3]), one(h[3])},
		"no name":            {one(h[0]), {Commits: []string{h[1], h[2]}}, one(h[3])},
		"an empty group":     {one(h[0]), one(h[1]), one(h[2]), one(h[3]), {}},
		"nothing to do":      {one(h[0]), one(h[1]), one(h[2]), one(h[3])},
		"a commit elsewhere": {one(h[0]), one(h[1]), one(h[2]), one(strings.Repeat("a", 40))},
	} {
		if r.Tidy(ctx, h[3], groups) == nil {
			t.Error("accepted", name)
		}
	}
	if r.Tidy(ctx, h[2], []TidyGroup{one(h[0]), {Commits: []string{h[1]}, Summary: "B"}, one(h[2])}) == nil {
		t.Error("accepted an old list")
	}
	if s := status(t, r); s.Head != h[3] || len(s.Unstaged)+len(s.Staged) != 0 {
		t.Fatalf("%+v", s)
	}
}

func TestTidyableStops(t *testing.T) {
	r := newRepo(t)
	count := func(want int, others ...string) {
		t.Helper()
		list, err := r.Tidyable(ctx)
		must(t, err)
		if len(list.Commits) != want || !slices.Equal(list.Others, append([]string{}, others...)) {
			t.Fatalf("got %+v, want %d", list, want)
		}
	}
	count(0)
	write(t, r, "f", "1\n")
	commit(t, r, "first", "f")
	count(0) // everything stands on it
	write(t, r, "f", "2\n")
	commit(t, r, "second", "f")
	must(t, r.CreateBranch(ctx, "side"))
	count(1, "main")
	write(t, r, "s", "s\n")
	commit(t, r, "third", "s")
	count(2, "main")
	must(t, r.SwitchBranch(ctx, "main", false))
	write(t, r, "m", "m\n")
	commit(t, r, "main work", "m")
	_, err := r.Merge(ctx, "side", false)
	must(t, err)
	count(0) // a merge is on top
	write(t, r, "m", "more\n")
	commit(t, r, "after", "m")
	count(1)
}

func TestTidyRenamesAcrossFiles(t *testing.T) {
	r := newRepo(t)
	write(t, r, "old", nineLines)
	commit(t, r, "base", "old")
	must(t, os.Rename(filepath.Join(r.Path, "old"), filepath.Join(r.Path, "ü new")))
	move := commit(t, r, "move", "old", "ü new")
	write(t, r, "ü new", strings.Replace(nineLines, "5", "five", 1))
	edit := commit(t, r, "edit", "ü new")
	must(t, r.Tidy(ctx, edit, []TidyGroup{one(edit), one(move)}))
	if subjects(t, r) != "base edit move" || !strings.Contains(show(t, r, "show", "HEAD~1:old"), "five") {
		t.Fatal(show(t, r, "log", "--stat"))
	}
}
