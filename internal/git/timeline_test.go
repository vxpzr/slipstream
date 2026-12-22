package git

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func read(t *testing.T, r *Repo, name string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(r.Path, name))
	if os.IsNotExist(err) {
		return "(none)"
	}
	must(t, err)
	return string(data)
}

func steps(t *testing.T, r *Repo) []Step {
	t.Helper()
	list, err := r.Timeline(ctx)
	must(t, err)
	return list
}

func titles(t *testing.T, r *Repo) string {
	out := []string{}
	for _, s := range steps(t, r) {
		out = append(out, s.Kind+": "+s.Title)
	}
	return strings.Join(out, "\n")
}

func step(t *testing.T, r *Repo, kind, title string, fn func() error) {
	t.Helper()
	must(t, r.Step(ctx, kind, title, fn))
}

func save(t *testing.T, r *Repo, summary, file, text string) string {
	t.Helper()
	write(t, r, file, text)
	must(t, r.Stage(ctx, []string{file}))
	step(t, r, "commit", summary, func() error { _, err := r.Commit(ctx, summary, ""); return err })
	return status(t, r).Head
}

func back(t *testing.T, r *Repo, title string) string {
	t.Helper()
	for _, s := range steps(t, r) {
		if s.Title == title {
			id, err := r.GoBack(ctx, s.ID)
			must(t, err)
			return id
		}
	}
	t.Fatalf("no step called %s in\n%s", title, titles(t, r))
	return ""
}

func started(t *testing.T) *Repo {
	r := newRepo(t)
	write(t, r, "f", "1\n")
	commit(t, r, "base", "f")
	r.Notice(ctx)
	return r
}

func TestGoBackBeforeCommits(t *testing.T) {
	r := started(t)
	base := status(t, r).Head
	save(t, r, "one", "f", "1\n2\n")
	two := save(t, r, "two", "g", "new\n")
	write(t, r, "f", "1\n2\nnot committed\n")

	list := steps(t, r)
	p, err := r.Before(ctx, list[1].ID)
	must(t, err)
	if !p.Soft || len(p.Leaves) != 2 || p.Pushed != 0 || p.Problem != "" || p.To != (Place{"main", base}) {
		t.Fatalf("%+v", p)
	}
	id := back(t, r, "one")
	s := status(t, r)
	if s.Branch != "main" || s.Head != base || len(s.Staged) != 2 || read(t, r, "f") != "1\n2\nnot committed\n" || read(t, r, "g") != "new\n" {
		t.Fatalf("%+v", s)
	}
	// Taking that back returns both commits, and still leaves the other work alone.
	if _, err = r.GoBack(ctx, id); err != nil {
		t.Fatal(err)
	}
	s = status(t, r)
	if s.Branch != "main" || s.Head != two || len(s.Staged) != 0 || len(s.Unstaged) != 1 || read(t, r, "f") != "1\n2\nnot committed\n" {
		t.Fatalf("%+v", s)
	}
}

func TestGoBackAfterDiscarding(t *testing.T) {
	r := started(t)
	one := save(t, r, "one", "f", "1\n2\n")
	id := back(t, r, "one")
	gitIn(t, r.Path, "reset", "-q", "--hard")
	if read(t, r, "f") != "1\n" {
		t.Fatal("not discarded")
	}
	_, err := r.GoBack(ctx, id)
	must(t, err)
	if got := titles(t, r); got != "back: Undid going back\nback: Went back to before: one\ncommit: one" {
		t.Fatal(got)
	}
	if s := status(t, r); s.Head != one || len(s.Staged)+len(s.Unstaged) != 0 || read(t, r, "f") != "1\n2\n" {
		t.Fatalf("%+v", s)
	}
}

func TestGoBackBeforeMergeKeepsWork(t *testing.T) {
	r := forked(t)
	r.Notice(ctx)
	old := status(t, r).Head
	gitIn(t, r.Path, "switch", "-q", "-c", "other", "side")
	save(t, r, "extra", "extra", "x\n")
	step(t, r, "switch", "to main", func() error { return r.SwitchBranch(ctx, "main", false) })
	write(t, r, "h", "h\n")
	must(t, r.Stage(ctx, []string{"h"}))
	gitIn(t, r.Path, "commit", "-qm", "from a terminal")
	gitIn(t, r.Path, "revert", "--no-edit", "HEAD")
	gitIn(t, r.Path, "merge", "-q", "-X", "ours", "-s", "ours", "other")
	write(t, r, "extra2", "mine\n") // not in the way
	list := steps(t, r)
	if !list[0].Outside || list[0].Title != "Made 3 changes to main" {
		t.Fatal(titles(t, r))
	}
	write(t, r, "f", "in the way\n")
	if _, err := r.GoBack(ctx, list[0].ID); err != nil {
		t.Fatal(err) // the merge kept our side, so f is the same in both
	}
	if s := status(t, r); s.Head != old || s.Branch != "main" || read(t, r, "f") != "in the way\n" || read(t, r, "extra2") != "mine\n" {
		t.Fatalf("%+v", s)
	}
}

func TestGoBackRefusesToOverwrite(t *testing.T) {
	r := started(t)
	gitIn(t, r.Path, "switch", "-q", "-c", "side")
	save(t, r, "side work", "f", "side\n")
	step(t, r, "switch", "to main", func() error { return r.SwitchBranch(ctx, "main", false) })
	step(t, r, "merge", "merge", func() error { _, err := r.Merge(ctx, "side", false); return err })
	merged := status(t, r)
	write(t, r, "f", "precious\n")
	before := titles(t, r)
	if _, err := r.GoBack(ctx, steps(t, r)[0].ID); err == nil || !strings.Contains(err.Error(), "would be overwritten") {
		t.Fatalf("got %v", err)
	}
	if s := status(t, r); s.Head != merged.Head || s.Branch != "main" || read(t, r, "f") != "precious\n" || titles(t, r) != before {
		t.Fatalf("%+v\n%s", s, titles(t, r))
	}
}

func TestGoBackRestoresDeletedBranch(t *testing.T) {
	r := started(t)
	base := status(t, r).Head
	step(t, r, "branch", "make side", func() error { return r.CreateBranch(ctx, "side") })
	tip := save(t, r, "side work", "s", "s\n")
	step(t, r, "switch", "to main", func() error { return r.SwitchBranch(ctx, "main", false) })
	gitIn(t, r.Path, "branch", "-D", "side")
	list := steps(t, r)
	if list[0].Title != "Deleted side" || !list[0].Outside || list[0].Kind != "branch" {
		t.Fatal(titles(t, r))
	}
	p, err := r.Before(ctx, list[0].ID)
	must(t, err)
	if len(p.Branches) != 1 || p.Branches[0] != (Move{"side", "", tip}) || len(p.Leaves) != 0 {
		t.Fatalf("%+v", p)
	}
	back(t, r, "Deleted side")
	if s := status(t, r); s.Branch != "main" || s.Head != base {
		t.Fatalf("%+v", s)
	}
	// Further back, that branch was the one that was open.
	back(t, r, "to main")
	if s := status(t, r); s.Branch != "side" || s.Head != tip || read(t, r, "s") != "s\n" {
		t.Fatalf("%+v", s)
	}
	// Before it existed: back on main, but it is not deleted.
	back(t, r, "make side")
	if s := status(t, r); s.Branch != "main" || s.Head != base || !r.exists(ctx, "refs/heads/side") || read(t, r, "s") != "(none)" {
		t.Fatalf("%+v", s)
	}
}

func TestTimelineSkipsHalfDoneMerge(t *testing.T) {
	r := forked(t)
	r.Notice(ctx)
	old := status(t, r).Head
	step(t, r, "merge", "merge", func() error { _, err := r.Merge(ctx, "side", false); return err })
	if len(steps(t, r)) != 0 {
		t.Fatal(titles(t, r))
	}
	must(t, r.ResolveWhole(ctx, "gone", false))
	c, err := r.Conflict(ctx, "f")
	must(t, err)
	must(t, r.Resolve(ctx, "f", c.Tag, []string{"ours", "theirs"}))
	step(t, r, "merge", "finish", func() error { _, err := r.Continue(ctx); return err })
	if titles(t, r) != "merge: finish" {
		t.Fatal(titles(t, r))
	}
	back(t, r, "finish")
	if s := status(t, r); s.Head != old || len(s.Staged)+len(s.Unstaged) != 0 {
		t.Fatalf("%+v", s)
	}
}

func TestTimelineNamesOutsideWork(t *testing.T) {
	r := started(t)
	do := func(want string, args ...string) {
		t.Helper()
		gitIn(t, r.Path, args...)
		if got := steps(t, r)[0]; got.Title != want || !got.Outside {
			t.Errorf("got %q, want %q", got.Title, want)
		}
	}
	write(t, r, "f", "2\n")
	do("Committed “a: b”", "commit", "-qam", "a: b")
	do("Changed the commit “c”", "commit", "-q", "--amend", "-m", "c")
	do("Created x", "branch", "x")
	do("Switched to x", "switch", "-q", "x")
	do("Reset x", "reset", "-q", "--hard", "HEAD~1")
	do("Merged main", "merge", "-q", "main")
	do("Deleted main", "branch", "-D", "main")
}

func TestGoBackLeavesOtherFoldersAlone(t *testing.T) {
	r := started(t)
	gitIn(t, r.Path, "branch", "side")
	r.Notice(ctx)
	save(t, r, "one", "f", "2\n")
	gitIn(t, r.Path, "branch", "-f", "side")
	r.Notice(ctx)
	gitIn(t, r.Path, "worktree", "add", "-q", filepath.Join(t.TempDir(), "w"), "side")
	if _, err := r.GoBack(ctx, steps(t, r)[0].ID); err == nil || !strings.Contains(err.Error(), "side is open in another folder") {
		t.Fatalf("got %v", err)
	}
	if s := status(t, r); s.Branch != "main" {
		t.Fatalf("%+v", s)
	}
}

func TestTimelineBringsBackDiscardsAndStashes(t *testing.T) {
	r := started(t)
	write(t, r, "f", "changed\n")
	id, err := r.Discard(ctx, []File{{Path: "f", Kind: "modified"}})
	must(t, err)
	r.NoteDiscard(id, "Discarded f")
	write(t, r, "f", "stashed\n")
	must(t, r.StashSave(ctx, "for later"))
	list, err := r.Stashes(ctx)
	must(t, err)
	must(t, r.StashDrop(ctx, list[0].Hash))
	r.NoteStashDrop(list[0])
	got := steps(t, r)
	if len(got) != 2 || !got[0].Usable || !got[1].Usable || got[0].Title != "Deleted the stash “for later”" {
		t.Fatalf("%+v", got)
	}
	must(t, r.StashKeep(ctx, *got[0].Stash))
	_, err = r.UndoDiscard(got[1].Discard)
	must(t, err)
	if got = steps(t, r); got[0].Usable || got[1].Usable || read(t, r, "f") != "changed\n" {
		t.Fatalf("%+v", got)
	}
}

func TestBeforeFirstCommitAndPushed(t *testing.T) {
	r := newRepo(t)
	r.Notice(ctx)
	save(t, r, "first", "f", "1\n")
	p, err := r.Before(ctx, steps(t, r)[0].ID)
	must(t, err)
	if p.Problem == "" {
		t.Fatalf("%+v", p)
	}
	dir := t.TempDir()
	gitIn(t, dir, "init", "-q", "--bare")
	gitIn(t, r.Path, "remote", "add", "origin", dir)
	save(t, r, "second", "f", "2\n")
	must(t, r.Push(ctx))
	save(t, r, "third", "f", "3\n")
	list := steps(t, r)
	if p, err = r.Before(ctx, list[1].ID); err != nil || p.Pushed != 1 || len(p.Leaves) != 2 {
		t.Fatalf("%+v %v", p, err)
	}
	if !slices.IsSortedFunc(list, func(a, b Step) int { return strings.Compare(b.ID, a.ID) }) {
		t.Fatal("not newest first")
	}
}
