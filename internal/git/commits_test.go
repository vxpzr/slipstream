package git

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestRevert(t *testing.T) {
	r, h := tidying(t)
	write(t, r, "loose", "not committed\n")
	out, err := r.Revert(ctx, h[1])
	must(t, err)
	if out.State != "done" || strings.Contains(read(t, r, "f"), "five") || !strings.HasPrefix(subjects(t, r), `base a b c d Revert`) {
		t.Fatalf("%+v %s", out, subjects(t, r))
	}
	// There is nothing left to take back, and nothing may be left half done.
	out, err = r.Revert(ctx, h[1])
	must(t, err)
	if s := status(t, r); out.State != "current" || s.Operation != "" {
		t.Fatalf("%+v %+v", out, s)
	}
	out, err = r.Revert(ctx, h[0])
	must(t, err)
	if s := status(t, r); out.State != "conflicts" || s.Operation != "revert" {
		t.Fatalf("%+v %+v", out, s)
	}
	must(t, r.Abort(ctx))
	if read(t, r, "loose") != "not committed\n" {
		t.Fatal("lost a file")
	}
	must(t, r.Stage(ctx, []string{"loose"}))
	if _, err := r.Revert(ctx, h[2]); err == nil {
		t.Fatal("reverted over staged files")
	}
}

func TestRevertMerge(t *testing.T) {
	r := newRepo(t)
	commitFile(t, r, "f", "1\n")
	must(t, r.CreateBranch(ctx, "side"))
	commitFile(t, r, "s", "s\n")
	must(t, r.SwitchBranch(ctx, "main", false))
	commitFile(t, r, "m", "m\n")
	out, err := r.Merge(ctx, "side", false)
	must(t, err)
	_, err = r.Revert(ctx, out.After)
	must(t, err)
	if _, err := os.Stat(filepath.Join(r.Path, "s")); err == nil {
		t.Fatal("the merge is still here")
	}
}

func commitFile(t *testing.T, r *Repo, name, text string) string {
	t.Helper()
	write(t, r, name, text)
	return commit(t, r, "add "+name, name)
}

func TestCopyCommits(t *testing.T) {
	r, h := tidying(t)
	gitIn(t, r.Path, "branch", "other", h[0]+"~1")
	write(t, r, "f", strings.Replace(read(t, r, "f"), "3\n", "not committed\n", 1))
	step(t, r, "copy", "copied", func() error {
		done, err := r.CopyTo(ctx, h[2], "other")
		if !done {
			t.Error("nothing was copied")
		}
		return err
	})
	if got := show(t, r, "show", "other:f"); got != strings.TrimSpace(strings.Replace(nineLines, "9\n", "nine\n", 1)) {
		t.Fatal(got)
	}
	if got := show(t, r, "log", "--format=%s", "other"); got != "c\nbase" {
		t.Fatal(got)
	}
	if s := status(t, r); s.Head != h[3] || s.Branch != "main" || len(s.Staged) != 0 || !strings.Contains(read(t, r, "f"), "not committed") {
		t.Fatalf("%+v", s)
	}
	if done, err := r.CopyTo(ctx, h[2], "other"); done || err != nil {
		t.Fatal("copied twice", err)
	}
	if _, err := r.CopyTo(ctx, h[3], "other"); err == nil || !strings.Contains(err.Error(), "clashes in f") {
		t.Fatal(err)
	}
	if _, err := r.CopyTo(ctx, h[2], "main"); err == nil {
		t.Fatal("changed the branch that is open")
	}
	copied := show(t, r, "rev-parse", "other")
	back(t, r, "copied")
	if show(t, r, "rev-parse", "other") == copied {
		t.Fatal("not undone")
	}

	gitIn(t, r.Path, "checkout", "-q", "--", "f")
	must(t, r.SwitchBranch(ctx, "other", false))
	out, err := r.Pick(ctx, h[1])
	must(t, err)
	if out.State != "done" || !strings.Contains(read(t, r, "f"), "five") {
		t.Fatalf("%+v", out)
	}
	if out, err = r.Pick(ctx, h[1]); err != nil || out.State != "current" || status(t, r).Operation != "" {
		t.Fatalf("%+v %v", out, err)
	}
	if out, err = r.Pick(ctx, h[3]); err != nil || out.State != "conflicts" {
		t.Fatalf("%+v %v", out, err)
	}
}

func TestTags(t *testing.T) {
	r, h := tidying(t)
	must(t, r.Tag(ctx, "v1", h[0]))
	if r.Tag(ctx, "v1", h[1]) == nil || r.Tag(ctx, "a b", h[1]) == nil || r.Tag(ctx, "-d", h[1]) == nil {
		t.Fatal("accepted a bad tag")
	}
	must(t, r.PushTag(ctx, "v1"))
	was, err := r.DeleteTag(ctx, "v1")
	must(t, err)
	if show(t, r, "tag") != "" {
		t.Fatal("still there")
	}
	must(t, r.RestoreTag(ctx, "v1", was))
	if show(t, r, "rev-parse", "v1^{commit}") != h[0] {
		t.Fatal("moved")
	}
}

func TestRenameAndDeleteBranches(t *testing.T) {
	r, h := tidying(t)
	must(t, r.BranchFrom(ctx, "work", h[1]))
	if s := status(t, r); s.Branch != "work" || s.Head != h[1] || s.Upstream != "" {
		t.Fatalf("%+v", s)
	}
	must(t, r.Push(ctx))
	was, err := r.RenameBranch(ctx, "work", "better")
	must(t, err)
	if s := status(t, r); was != "origin/work" || s.Branch != "better" || s.Upstream != "" {
		t.Fatalf("%q %+v", was, s)
	}
	must(t, r.Push(ctx)) // publishes it under its new name
	if _, err := r.RenameBranch(ctx, "better", "main"); err == nil {
		t.Fatal("replaced main")
	}
	commitFile(t, r, "own", "x\n")
	info, err := r.BranchInfo(ctx, "better")
	must(t, err)
	if *info != (BranchInfo{Only: 1, Upstream: "origin/better"}) {
		t.Fatalf("%+v", info)
	}
	if r.DeleteBranch(ctx, "better") == nil {
		t.Fatal("deleted the open branch")
	}
	must(t, r.SwitchBranch(ctx, "main", false))
	must(t, r.DeleteUpstream(ctx, "better"))
	tip := show(t, r, "rev-parse", "better")
	step(t, r, "branch", "deleted", func() error { return r.DeleteBranch(ctx, "better") })
	if show(t, r, "branch", "--list", "better") != "" || strings.Contains(show(t, r, "ls-remote", "origin"), "better") {
		t.Fatal("still there")
	}
	back(t, r, "deleted")
	if show(t, r, "rev-parse", "better") != tip {
		t.Fatal("not brought back")
	}
}

func TestDeleteUpstreamKeepsNewWork(t *testing.T) {
	r, _ := tidying(t)
	must(t, r.CreateBranch(ctx, "shared"))
	must(t, r.Push(ctx))
	other := t.TempDir()
	gitIn(t, other, "clone", "-q", show(t, r, "remote", "get-url", "origin"), ".")
	gitIn(t, other, "switch", "-q", "shared")
	gitIn(t, other, "-c", "user.name=O", "-c", "user.email=o@example.com", "commit", "-q", "--allow-empty", "-m", "theirs")
	gitIn(t, other, "push", "-q")
	if r.DeleteUpstream(ctx, "shared") == nil {
		t.Fatal("deleted someone else's work")
	}
}

func TestBlame(t *testing.T) {
	r, h := tidying(t)
	write(t, r, "f", strings.Replace(read(t, r, "f"), "3\n", "mine\n", 1))
	b, err := r.Blame(ctx, "", "f")
	must(t, err)
	from := func(i int) BlameCommit { return b.Commits[b.From[i]] }
	if len(b.Lines) != 9 || from(0).Hash != h[3] || from(0).Subject != "d" || from(0).Before != h[2] || from(0).BeforePath != "f" ||
		from(2).Hash != "" || b.Lines[2] != "mine" || from(1).Before != "" || from(1).Author != "Test" || from(1).Time == 0 {
		t.Fatalf("%+v", b)
	}
	b, err = r.Blame(ctx, h[2], "f")
	must(t, err)
	if from(0).Hash != h[0] || b.Lines[0] != "one" {
		t.Fatalf("%+v", b)
	}
	must(t, os.Rename(filepath.Join(r.Path, "f"), filepath.Join(r.Path, "ü new")))
	commit(t, r, "move", "f", "ü new")
	write(t, r, "ü new", "top\n"+read(t, r, "ü new"))
	last := commit(t, r, "after", "ü new")
	b, err = r.Blame(ctx, last, "ü new")
	must(t, err)
	if from(0).BeforePath != "ü new" || !slices.Contains(b.Lines, "ONE") {
		t.Fatalf("%+v", b)
	}
	write(t, r, "new", "x\n")
	if _, err := r.Blame(ctx, "", "new"); err == nil || !strings.Contains(err.Error(), "no history") {
		t.Fatal(err)
	}
	write(t, r, "bin", "a\x00b\n")
	commit(t, r, "bin", "bin")
	if b, err = r.Blame(ctx, "", "bin"); err != nil || !b.Binary {
		t.Fatal(b, err)
	}
}
