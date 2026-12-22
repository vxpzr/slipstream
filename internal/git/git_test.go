package git

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

var ctx = context.Background()

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func gitIn(t *testing.T, dir string, args ...string) {
	t.Helper()
	_, err := run(ctx, dir, quickTimeout, "", args...)
	must(t, err)
}

func write(t *testing.T, r *Repo, name, text string) {
	t.Helper()
	p := filepath.Join(r.Path, name)
	must(t, os.MkdirAll(filepath.Dir(p), 0o755))
	must(t, os.WriteFile(p, []byte(text), 0o644))
}

func configure(t *testing.T, dir string) {
	for _, kv := range [][2]string{{"user.name", "Test"}, {"user.email", "test@example.com"},
		{"commit.gpgsign", "false"}, {"core.autocrlf", "false"}, {"core.hooksPath", ".nohooks"}} {
		gitIn(t, dir, "config", kv[0], kv[1])
	}
}

func newRepo(t *testing.T) *Repo {
	t.Helper()
	t.Parallel()
	dir := t.TempDir()
	gitIn(t, dir, "init", "-q", "-b", "main")
	configure(t, dir)
	r, err := Open(ctx, dir)
	must(t, err)
	return r
}

func commit(t *testing.T, r *Repo, summary string, paths ...string) string {
	t.Helper()
	must(t, r.Stage(ctx, paths))
	hash, err := r.Commit(ctx, summary, "")
	must(t, err)
	return hash
}

func status(t *testing.T, r *Repo) *Status {
	t.Helper()
	s, err := r.Status(ctx)
	must(t, err)
	return s
}

func TestOpenRejectsPlainFolder(t *testing.T) {
	if _, err := Open(ctx, t.TempDir()); err == nil || !strings.Contains(err.Error(), "not a Git repository") {
		t.Fatalf("got %v", err)
	}
}

func TestFirstCommitStageAndUnstage(t *testing.T) {
	r := newRepo(t)
	if log, err := r.Log(ctx, false, 0, 10); err != nil || len(log) != 0 {
		t.Fatalf("empty repo log: %v %v", log, err)
	}
	// Names that would break naive quoting or match as a glob.
	names := []string{"a b.txt", "[x].txt", "ünï.txt", "dir/deep.txt"}
	for _, n := range names {
		write(t, r, n, "one\n")
	}
	write(t, r, "x.txt", "must stay unstaged\n")
	must(t, r.Stage(ctx, names))
	s := status(t, r)
	if len(s.Staged) != 4 || len(s.Unstaged) != 1 || s.Head != "" || s.Branch != "main" {
		t.Fatalf("%+v", s)
	}
	must(t, r.Unstage(ctx, names[:1]))
	if s = status(t, r); len(s.Staged) != 3 || len(s.Unstaged) != 2 {
		t.Fatalf("%+v", s)
	}
	if _, err := os.Stat(filepath.Join(r.Path, names[0])); err != nil {
		t.Fatal("unstaging removed the file from disk")
	}
	_, err := r.Commit(ctx, "# keep hash", "body line")
	must(t, err)
	log, err := r.Log(ctx, false, 0, 10)
	must(t, err)
	if len(log) != 1 || log[0].Subject != "# keep hash" || log[0].Body != "body line" {
		t.Fatalf("%+v", log)
	}
}

func TestDiffs(t *testing.T) {
	r := newRepo(t)
	write(t, r, "f.txt", "a\nb\nc\n")
	commit(t, r, "first", "f.txt")
	write(t, r, "f.txt", "a\nB\nc\nd")
	write(t, r, "new.txt", "x\ny\n")
	write(t, r, "bin", "\x00\x01")

	d, err := r.Diff(ctx, File{Path: "f.txt", Kind: "modified"}, false, "")
	must(t, err)
	want := []DiffLine{{Kind: "@"}, {" ", 1, 1, "a"}, {"-", 2, 0, "b"}, {"+", 0, 2, "B"}, {" ", 3, 3, "c"},
		{"+", 0, 4, "d"}, {"\\", 0, 0, "No newline at end of file"}}
	if !slices.Equal(d.Lines, want) || d.Added != 2 || d.Deleted != 1 {
		t.Fatalf("%+v", d)
	}
	again, err := r.Diff(ctx, File{Path: "f.txt", Kind: "modified"}, false, d.Tag)
	must(t, err)
	if !again.Unchanged || len(again.Lines) != 0 {
		t.Fatalf("resent an unchanged diff: %+v", again)
	}
	d, err = r.Diff(ctx, File{Path: "new.txt", Kind: "untracked"}, false, "")
	must(t, err)
	if d.Added != 2 {
		t.Fatalf("untracked: %+v", d)
	}
	d, err = r.Diff(ctx, File{Path: "bin", Kind: "untracked"}, false, "")
	must(t, err)
	if !d.Binary {
		t.Fatalf("binary: %+v", d)
	}
}

func TestRenameAndCommitDetails(t *testing.T) {
	r := newRepo(t)
	write(t, r, "old.txt", strings.Repeat("same line\n", 20))
	commit(t, r, "first", "old.txt")
	must(t, os.Rename(filepath.Join(r.Path, "old.txt"), filepath.Join(r.Path, "new.txt")))
	must(t, r.Stage(ctx, []string{"old.txt", "new.txt"}))
	want := File{Path: "new.txt", Orig: "old.txt", Kind: "renamed"}
	if s := status(t, r); len(s.Staged) != 1 || s.Staged[0] != want {
		t.Fatalf("%+v", s)
	}
	hash, err := r.Commit(ctx, "rename", "")
	must(t, err)
	files, err := r.CommitFiles(ctx, hash)
	must(t, err)
	if len(files) != 1 || files[0] != want {
		t.Fatalf("%+v", files)
	}
	d, err := r.CommitDiff(ctx, hash, files[0])
	must(t, err)
	if d.Added+d.Deleted != 0 {
		t.Fatalf("a pure rename has no line changes: %+v", d)
	}
}

func TestUndoCommit(t *testing.T) {
	r := newRepo(t)
	write(t, r, "f", "1\n")
	first := commit(t, r, "first", "f")
	if r.UndoCommit(ctx, first) == nil {
		t.Fatal("undid the first commit")
	}
	write(t, r, "f", "2\n")
	second := commit(t, r, "second", "f")
	if r.UndoCommit(ctx, first) == nil {
		t.Fatal("undid a commit that is not the latest")
	}
	must(t, r.UndoCommit(ctx, second))
	if s := status(t, r); s.Head != first || len(s.Staged) != 1 {
		t.Fatalf("%+v", s)
	}
}

func TestConflictMarkersBlockStaging(t *testing.T) {
	r := newRepo(t)
	write(t, r, "f", "base\n")
	commit(t, r, "base", "f")
	must(t, r.CreateBranch(ctx, "side"))
	write(t, r, "f", "side\n")
	commit(t, r, "side", "f")
	must(t, r.SwitchBranch(ctx, "main", false))
	write(t, r, "f", "main\n")
	commit(t, r, "main", "f")
	if _, err := r.read(ctx, "merge", "side"); err == nil {
		t.Fatal("expected a conflict")
	}
	s := status(t, r)
	if len(s.Conflicted) != 1 || s.Operation != "merge" {
		t.Fatalf("%+v", s)
	}
	d, err := r.Diff(ctx, s.Conflicted[0], false, "")
	must(t, err)
	if d.Added == 0 {
		t.Fatalf("conflict diff is empty: %+v", d)
	}
	if r.Stage(ctx, []string{"f"}) == nil {
		t.Fatal("staged a file with conflict markers")
	}
	write(t, r, "f", "both\n")
	must(t, r.Stage(ctx, []string{"f"}))
	if s = status(t, r); len(s.Conflicted) != 0 {
		t.Fatalf("%+v", s)
	}
}

func TestPublishPushPullAndDiverge(t *testing.T) {
	r := newRepo(t)
	remote, other := t.TempDir(), t.TempDir()
	gitIn(t, remote, "init", "-q", "--bare", "-b", "main")
	gitIn(t, r.Path, "remote", "add", "origin", remote)
	write(t, r, "f", "1\n")
	commit(t, r, "first", "f")
	must(t, r.Push(ctx))
	if s := status(t, r); s.Upstream != "origin/main" || s.Ahead != 0 {
		t.Fatalf("%+v", s)
	}

	gitIn(t, other, "clone", "-q", remote, ".")
	configure(t, other)
	o, err := Open(ctx, other)
	must(t, err)
	write(t, o, "g", "1\n")
	pushed := commit(t, o, "from other", "g")
	must(t, o.Push(ctx))
	if o.UndoCommit(ctx, pushed) == nil {
		t.Fatal("undid a pushed commit")
	}

	must(t, r.Fetch(ctx))
	if s := status(t, r); s.Behind != 1 {
		t.Fatalf("%+v", s)
	}
	must(t, r.Pull(ctx))

	write(t, o, "g", "2\n")
	commit(t, o, "other again", "g")
	must(t, o.Push(ctx))
	write(t, r, "f", "2\n")
	mine := commit(t, r, "mine", "f")
	if err := r.Pull(ctx); err == nil || !strings.Contains(err.Error(), "both have new commits") {
		t.Fatalf("got %v", err)
	}
	if s := status(t, r); s.Head != mine {
		t.Fatal("a refused pull moved the branch")
	}
}

func TestBranches(t *testing.T) {
	r := newRepo(t)
	write(t, r, "f", "1\n")
	commit(t, r, "first", "f")
	must(t, r.CreateBranch(ctx, "feat/x"))
	list, err := r.Branches(ctx)
	must(t, err)
	if len(list) != 2 || !slices.ContainsFunc(list, func(b Branch) bool { return b.Name == "feat/x" && b.Current }) {
		t.Fatalf("%+v", list)
	}
	if r.CreateBranch(ctx, "--orphan") == nil {
		t.Fatal("accepted an option as a branch name")
	}
}

func TestLogOfEveryBranch(t *testing.T) {
	r := newRepo(t)
	if log, err := r.Log(ctx, true, 0, 10); err != nil || len(log) != 0 {
		t.Fatalf("empty: %v %v", log, err)
	}
	write(t, r, "f", "1\n")
	base := commit(t, r, "base", "f")
	must(t, r.CreateBranch(ctx, "side"))
	write(t, r, "s", "s\n")
	side := commit(t, r, "side", "s")
	must(t, r.SwitchBranch(ctx, "main", false))
	write(t, r, "f", "stashed\n")
	must(t, r.StashSave(ctx, "")) // not a branch
	for all, want := range map[bool]int{false: 1, true: 2} {
		log, err := r.Log(ctx, all, 0, 10)
		must(t, err)
		if len(log) != want || log[want-1].Hash != base || all && (log[0].Hash != side || log[0].Parents[0] != base) {
			t.Fatalf("all %v: %+v", all, log)
		}
	}
}
