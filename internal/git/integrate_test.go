package git

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// forked has a file that main and side both changed, and one only side has.
func forked(t *testing.T) *Repo {
	r := newRepo(t)
	write(t, r, "f", "1\n2\n3\n4\n5\n6\n7\n8\n9\n10\n11\n12\nend\n")
	write(t, r, "gone", "x\n")
	commit(t, r, "base", "f", "gone")
	must(t, r.CreateBranch(ctx, "side"))
	write(t, r, "f", "one side\n2\n3\n4\n5\n6\n7\n8\n9\n10\n11\n12\nend side\n")
	write(t, r, "gone", "x side\n")
	write(t, r, "new", "new\n")
	commit(t, r, "side work", "f", "gone", "new")
	must(t, r.SwitchBranch(ctx, "main", false))
	write(t, r, "f", "one main\n2\n3\n4\n5\n6\n7\n8\n9\n10\n11\n12\nend main\n")
	must(t, os.Remove(filepath.Join(r.Path, "gone")))
	commit(t, r, "main work", "f", "gone")
	return r
}

func outcome(t *testing.T, want string, o *Outcome, err error) *Outcome {
	t.Helper()
	must(t, err)
	if o.State != want {
		t.Fatalf("got %+v, want %s", o, want)
	}
	return o
}

func TestMergeWithConflicts(t *testing.T) {
	r := forked(t)
	old := status(t, r).Head
	o, err := r.Merge(ctx, "side", false)
	outcome(t, "conflicts", o, err)
	s := status(t, r)
	if s.Operation != "merge" || s.Merging != "side" || len(s.Conflicted) != 2 {
		t.Fatalf("%+v", s)
	}
	if _, err := r.Merge(ctx, "side", false); err == nil {
		t.Error("started a second merge")
	}
	if _, err := r.Continue(ctx); err == nil {
		t.Error("continued with conflicts")
	}

	c, err := r.Conflict(ctx, "f")
	must(t, err)
	if c.Whole || c.Open != 2 || len(c.Blocks) != 3 || c.Blocks[0].Theirs[0] != "one side" || c.Blocks[1].Hidden != 3 || c.Blocks[2].Ours[0] != "end main" {
		t.Fatalf("%+v", c)
	}
	if r.Resolve(ctx, "f", c.Tag, []string{"ours"}) == nil || r.Resolve(ctx, "f", c.Tag, []string{"ours", ""}) == nil || r.Resolve(ctx, "f", "old", []string{"ours", "ours"}) == nil {
		t.Error("accepted unfinished choices")
	}
	must(t, r.Resolve(ctx, "f", c.Tag, []string{"flipped", "theirs"}))
	if got := disk(t, r, "f"); !strings.HasPrefix(got, "one side\none main\n2\n") || !strings.HasSuffix(got, "12\nend side\n") {
		t.Fatalf("%q", got)
	}
	must(t, r.Unresolve(ctx, "f"))
	if c, err = r.Conflict(ctx, "f"); err != nil || c.Open != 2 {
		t.Fatalf("%+v %v", c, err)
	}
	must(t, r.Resolve(ctx, "f", c.Tag, []string{"ours", "both"}))

	c, err = r.Conflict(ctx, "gone")
	must(t, err)
	if !c.Whole || !c.OursDeleted || c.TheirsDeleted {
		t.Fatalf("%+v", c)
	}
	must(t, r.ResolveWhole(ctx, "gone", false))
	if disk(t, r, "gone") != "(none)" {
		t.Error("kept a file that our side deleted")
	}
	must(t, r.Unresolve(ctx, "gone"))
	must(t, r.ResolveWhole(ctx, "gone", true))
	if disk(t, r, "gone") != "x side\n" {
		t.Error("did not take their file")
	}

	o, err = r.Continue(ctx)
	outcome(t, "done", o, err)
	log, err := r.Log(ctx, false, 0, 1)
	must(t, err)
	if len(log[0].Parents) != 2 || log[0].Subject != "Merge branch 'side'" || o.Before != old {
		t.Fatalf("%+v %+v", log[0], o)
	}
	o2, err := r.Merge(ctx, "side", false)
	outcome(t, "current", o2, err)

	write(t, r, "new", "unsaved\n")
	if r.UndoMove(ctx, o.Before, o.After) == nil || disk(t, r, "new") != "unsaved\n" {
		t.Fatal("undo went over uncommitted work")
	}
	write(t, r, "new", "new\n")
	must(t, r.UndoMove(ctx, o.Before, o.After))
	if s := status(t, r); s.Head != old || len(s.Unstaged)+len(s.Staged) != 0 {
		t.Fatalf("%+v", s)
	}
}

func TestAbortAndRebase(t *testing.T) {
	r := forked(t)
	old := status(t, r).Head
	o, err := r.Merge(ctx, "side", false)
	outcome(t, "conflicts", o, err)
	must(t, r.Abort(ctx))
	if s := status(t, r); s.Head != old || s.Operation != "" || len(s.Conflicted) != 0 {
		t.Fatalf("%+v", s)
	}
	if d, err := r.Compare(ctx, "side", false); err != nil || d.Ours != 1 || d.Theirs != 1 {
		t.Fatalf("%+v %v", d, err)
	}

	write(t, r, "f", "dirty\n")
	if _, err := r.Rebase(ctx, "side", false); err == nil || !strings.Contains(err.Error(), "stash") {
		t.Fatalf("rebased over changes: %v", err)
	}
	_, err = r.Discard(ctx, []File{{Path: "f", Kind: "modified"}})
	must(t, err)

	o, err = r.Rebase(ctx, "side", false)
	outcome(t, "conflicts", o, err)
	if s := status(t, r); s.Operation != "rebase" || s.Rebasing != "main" || s.Step != 1 || s.Steps != 1 {
		t.Fatalf("%+v", s)
	}
	must(t, r.ResolveWhole(ctx, "f", true)) // during a rebase, theirs is the commit being moved
	must(t, r.ResolveWhole(ctx, "gone", true))
	o, err = r.Continue(ctx)
	outcome(t, "done", o, err)
	log, err := r.Log(ctx, false, 0, 5)
	must(t, err)
	if o.Before != old || len(log) != 3 || log[0].Subject != "main work" || log[1].Subject != "side work" || disk(t, r, "gone") != "(none)" {
		t.Fatalf("%+v %+v", o, log)
	}
	must(t, r.UndoMove(ctx, o.Before, o.After))
	if status(t, r).Head != old {
		t.Error("rebase was not undone")
	}
}

func TestPullWithAndReplaceRemote(t *testing.T) {
	r := newRepo(t)
	bare := t.TempDir()
	gitIn(t, bare, "init", "-q", "--bare", "-b", "main")
	gitIn(t, r.Path, "remote", "add", "origin", bare)
	write(t, r, "f", "1\n")
	commit(t, r, "first", "f")
	must(t, r.Push(ctx))

	// A second person pushes.
	other := t.TempDir()
	gitIn(t, other, "clone", "-q", bare, ".")
	configure(t, other)
	o2, err := Open(ctx, other)
	must(t, err)
	write(t, o2, "theirs", "1\n")
	commit(t, o2, "theirs", "theirs")
	must(t, o2.Push(ctx))

	write(t, r, "mine", "1\n")
	commit(t, r, "mine", "mine")
	must(t, r.Fetch(ctx))
	if r.Pull(ctx) == nil {
		t.Fatal("pulled without asking how")
	}
	if w, err := r.Rewritten(ctx); err != nil || w.Possible {
		t.Fatalf("someone else's commit looks like ours: %v", err)
	}
	if r.ReplaceRemote(ctx) == nil {
		t.Fatal("replaced someone else's commit")
	}
	o, err := r.PullWith(ctx, true)
	outcome(t, "done", o, err)
	must(t, r.Push(ctx))

	// Now rewrite a pushed commit.
	gitIn(t, r.Path, "commit", "-q", "--amend", "-m", "mine, better")
	if w, err := r.Rewritten(ctx); err != nil || !w.Possible || w.Others != 0 {
		t.Fatalf("not noticed: %v", err)
	}
	must(t, r.ReplaceRemote(ctx))
	if s := status(t, r); s.Ahead != 0 || s.Behind != 0 {
		t.Fatalf("%+v", s)
	}

	// The remote moves again without us knowing: the replacement must be refused.
	must(t, o2.Fetch(ctx))
	gitIn(t, other, "reset", "-q", "--hard", "origin/main")
	write(t, o2, "theirs", "2\n")
	commit(t, o2, "theirs again", "theirs")
	must(t, o2.Push(ctx))
	gitIn(t, r.Path, "commit", "-q", "--amend", "-m", "mine, best")
	if r.ReplaceRemote(ctx) == nil {
		t.Error("overwrote a commit that was never fetched")
	}

	// Someone else's commit was here for a while, then the user went back.
	gitIn(t, r.Path, "fetch", "-q")
	gitIn(t, r.Path, "reset", "-q", "--hard", "origin/main")
	gitIn(t, r.Path, "reset", "-q", "--hard", "HEAD~1")
	gitIn(t, r.Path, "config", "user.email", "me@example.com")
	write(t, r, "mine", "2\n")
	commit(t, r, "more", "mine")
	if w, err := r.Rewritten(ctx); err != nil || !w.Possible || w.Others != 1 {
		t.Errorf("%+v %v", w, err)
	}
}

func TestSplitConflicts(t *testing.T) {
	p, label, ok := splitConflicts("a\r\n<<<<<<< HEAD\r\nx\r\n||||||| base\r\nold\r\n=======\r\n>>>>>>> side\r\nend")
	if !ok || label != "side" || len(p) != 3 || !slices.Equal(p[1].ours, []string{"x\r\n"}) || len(p[1].theirs) != 0 || p[2].same[0] != "end" {
		t.Errorf("%+v %q %v", p, label, ok)
	}
	if _, _, ok := splitConflicts("<<<<<<< HEAD\nx\n"); ok {
		t.Error("accepted half a conflict")
	}
}

func TestClone(t *testing.T) {
	r := newRepo(t)
	write(t, r, "f", "1\n")
	commit(t, r, "first", "f")
	from := "file://" + filepath.ToSlash(r.Path)
	if !strings.HasPrefix(filepath.ToSlash(r.Path), "/") {
		from = "file:///" + filepath.ToSlash(r.Path)
	}
	to := filepath.Join(t.TempDir(), "copy")
	quiet := func(string, int) {}
	must(t, Clone(ctx, from, to, quiet))
	if data, err := os.ReadFile(filepath.Join(to, "f")); err != nil || len(data) == 0 {
		t.Fatal(err)
	}
	if err := Clone(ctx, from, to, quiet); err == nil || !strings.Contains(err.Error(), "already has files") {
		t.Errorf("cloned over files: %v", err)
	}
	missing := filepath.Join(t.TempDir(), "missing")
	if Clone(ctx, from+"-nothing-here", missing, quiet) == nil {
		t.Error("cloned nothing")
	}
	stopped, cancel := context.WithCancel(ctx)
	cancel()
	if Clone(stopped, from, missing, quiet) == nil {
		t.Error("cloned after being cancelled")
	}
	if _, err := os.Stat(missing); err == nil {
		t.Error("left a folder behind")
	}
}

func TestCloneSource(t *testing.T) {
	for in, want := range map[string]string{
		"cli/cli": "https://github.com/cli/cli cli", " https://github.com/a/b.git/ ": "https://github.com/a/b.git/ b",
		"git@github.com:a/b.git": "git@github.com:a/b.git b", "ssh://git@host/x/y": "ssh://git@host/x/y y",
	} {
		if address, name, err := CloneSource(in); err != nil || address+" "+name != want {
			t.Errorf("%q: %q %q %v", in, address, name, err)
		}
	}
	for _, bad := range []string{"", "-u/x", "--upload-pack=x", "ext::sh -c x", "C:\\x", "just words", "a/b/c"} {
		if address, _, err := CloneSource(bad); err == nil {
			t.Errorf("accepted %q as %q", bad, address)
		}
	}
}
