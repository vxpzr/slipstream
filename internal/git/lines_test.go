package git

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func disk(t *testing.T, r *Repo, name string) string {
	t.Helper()
	data, err := os.ReadFile(filepath.Join(r.Path, name))
	if os.IsNotExist(err) {
		return "(none)"
	}
	must(t, err)
	return string(data)
}

func staged(t *testing.T, r *Repo, name string) string {
	t.Helper()
	res, err := r.read(ctx, "show", ":"+name)
	must(t, err)
	return res.out
}

// lines finds lines in a diff by their sign and text, such as "+new".
func lines(t *testing.T, r *Repo, f File, isStaged bool, want ...string) (string, []int) {
	t.Helper()
	d, err := r.Diff(ctx, f, isStaged, "")
	must(t, err)
	var out []int
	for _, w := range want {
		n := len(out)
		for i, l := range d.Lines {
			if l.Kind+l.Text == w {
				out = append(out, i)
			}
		}
		if len(out) == n {
			t.Fatalf("no line %q in %+v", w, d.Lines)
		}
	}
	return d.Tag, out
}

func TestStageLines(t *testing.T) {
	r := newRepo(t)
	write(t, r, "f", "1\n2\n3\n4\n5\n6\n7\n8\n9\n10\n11\n12")
	commit(t, r, "first", "f")
	write(t, r, "f", "zero\n1\n2\nTHREE\n4\n5\n6\n7\n8\n9\n10\n11\n12\n13\n")
	f := File{Path: "f", Kind: "modified"}

	tag, pick := lines(t, r, f, false, "+THREE", "+13")
	must(t, r.StageLines(ctx, f, false, tag, pick))
	if got := staged(t, r, "f"); got != "1\n2\n3\nTHREE\n4\n5\n6\n7\n8\n9\n10\n11\n12\n13\n" {
		t.Fatalf("staged %q", got)
	}
	if err := r.StageLines(ctx, f, false, tag, pick); err == nil {
		t.Error("used line numbers from an old diff")
	}
	tag, pick = lines(t, r, f, true, "+13")
	must(t, r.StageLines(ctx, f, true, tag, pick))
	if got := staged(t, r, "f"); got != "1\n2\n3\nTHREE\n4\n5\n6\n7\n8\n9\n10\n11\n12\n" && got != "1\n2\n3\nTHREE\n4\n5\n6\n7\n8\n9\n10\n11\n12" {
		t.Fatalf("after unstaging: %q", got)
	}
	if got := disk(t, r, "f"); !strings.HasPrefix(got, "zero\n1\n2\nTHREE\n4") {
		t.Fatalf("the file itself changed: %q", got)
	}
	// Picking every line is the same as picking the file.
	var all []int
	d, err := r.Diff(ctx, f, false, "")
	must(t, err)
	for i := range d.Lines {
		all = append(all, i)
	}
	must(t, r.StageLines(ctx, f, false, d.Tag, all))
	if s := status(t, r); len(s.Unstaged) != 0 || staged(t, r, "f") != disk(t, r, "f") {
		t.Errorf("%+v", s)
	}
}

func TestStageLinesOfNewAndDeletedFiles(t *testing.T) {
	r := newRepo(t)
	write(t, r, "gone", "a\nb\nc\n")
	commit(t, r, "first", "gone")
	must(t, os.Remove(filepath.Join(r.Path, "gone")))
	write(t, r, "sub/new file", "x\ny\nz")

	f := File{Path: "sub/new file", Kind: "untracked"}
	tag, pick := lines(t, r, f, false, "+z")
	must(t, r.StageLines(ctx, f, false, tag, pick))
	f = File{Path: "gone", Kind: "deleted"}
	tag, pick = lines(t, r, f, false, "-b")
	must(t, r.StageLines(ctx, f, false, tag, pick))
	if a, b := staged(t, r, "sub/new file"), staged(t, r, "gone"); a != "z" || b != "a\nc\n" {
		t.Errorf("%q %q", a, b)
	}
}

func TestLinesWithWindowsLineEndings(t *testing.T) {
	r := newRepo(t)
	gitIn(t, r.Path, "config", "core.autocrlf", "true")
	write(t, r, "f", "1\r\n2\r\n3\r\n")
	commit(t, r, "first", "f")
	write(t, r, "f", "1\r\nTWO\r\n3\r\n4\r\n")
	write(t, r, "new", "a\r\nb\r\n")

	f := File{Path: "f", Kind: "modified"}
	tag, pick := lines(t, r, f, false, "+4")
	must(t, r.StageLines(ctx, f, false, tag, pick))
	n := File{Path: "new", Kind: "untracked"}
	tag, pick = lines(t, r, n, false, "+b")
	must(t, r.StageLines(ctx, n, false, tag, pick))
	if a, b := staged(t, r, "f"), staged(t, r, "new"); a != "1\n2\n3\n4\n" || b != "b\n" {
		t.Errorf("staged %q %q", a, b)
	}
	tag, pick = lines(t, r, f, false, "-2")
	_, err := r.DiscardLines(ctx, f, tag, pick)
	must(t, err)
	if got := disk(t, r, "f"); got != "1\r\n2\r\nTWO\r\n3\r\n4\r\n" {
		t.Errorf("on disk %q", got)
	}
}

func TestDiscardAndUndo(t *testing.T) {
	r := newRepo(t)
	write(t, r, "edited", "old\n")
	write(t, r, "deleted", "bye\n")
	write(t, r, "other", "same\n")
	commit(t, r, "first", "edited", "deleted", "other")
	write(t, r, "edited", "staged\n")
	must(t, r.Stage(ctx, []string{"edited"}))
	write(t, r, "edited", "staged\nnew \x00\xff bytes\r\n")
	must(t, os.Remove(filepath.Join(r.Path, "deleted")))
	write(t, r, "deep/er/untracked", "only copy\n")
	write(t, r, "other", "not discarded\n")

	files := []File{{Path: "edited", Kind: "modified"}, {Path: "deleted", Kind: "deleted"}, {Path: "deep/er/untracked", Kind: "untracked"}}
	id, err := r.Discard(ctx, files)
	must(t, err)
	if a, b, c, d := disk(t, r, "edited"), disk(t, r, "deleted"), disk(t, r, "deep/er/untracked"), disk(t, r, "other"); a != "staged\n" || b != "bye\n" || c != "(none)" || d != "not discarded\n" {
		t.Fatalf("%q %q %q %q", a, b, c, d)
	}
	if _, err := os.Stat(filepath.Join(r.Path, "deep")); err == nil {
		t.Error("left an empty folder behind")
	}

	// New work is never overwritten by an undo.
	write(t, r, "edited", "newer\n")
	if _, err := r.UndoDiscard(id); err == nil || disk(t, r, "edited") != "newer\n" || disk(t, r, "deleted") != "bye\n" {
		t.Fatalf("undo went ahead: %v", err)
	}
	write(t, r, "edited", "staged\n")

	again, err := Open(ctx, r.Path) // as after a restart
	must(t, err)
	n, err := again.UndoDiscard("")
	must(t, err)
	if a, b, c := disk(t, r, "edited"), disk(t, r, "deleted"), disk(t, r, "deep/er/untracked"); n != 3 || a != "staged\nnew \x00\xff bytes\r\n" || b != "(none)" || c != "only copy\n" {
		t.Fatalf("%d %q %q %q", n, a, b, c)
	}
	if _, err := r.UndoDiscard(id); err == nil {
		t.Error("brought back twice")
	}
}

func TestDiscardLinesAndRefusals(t *testing.T) {
	r := newRepo(t)
	write(t, r, "f", "1\n2\n3\n")
	commit(t, r, "first", "f")
	write(t, r, "f", "1\nTWO\n3\nfour\n")
	f := File{Path: "f", Kind: "modified"}
	tag, pick := lines(t, r, f, false, "-2", "+TWO")
	id, err := r.DiscardLines(ctx, f, tag, pick)
	must(t, err)
	if got := disk(t, r, "f"); got != "1\n2\n3\nfour\n" {
		t.Fatalf("%q", got)
	}
	_, err = r.UndoDiscard(id)
	must(t, err)
	if got := disk(t, r, "f"); got != "1\nTWO\n3\nfour\n" {
		t.Fatalf("%q", got)
	}

	for _, bad := range []File{{Path: "../outside", Kind: "untracked"}, {Path: "f", Kind: "untracked"}, {Path: "missing", Kind: "modified"}} {
		if _, err := r.Discard(ctx, []File{f, bad}); err == nil {
			t.Errorf("discarded %+v", bad)
		}
	}
	for _, id := range []string{"..", "../../x", "nonsense"} {
		if _, err := r.UndoDiscard(id); err == nil {
			t.Errorf("accepted %q", id)
		}
	}
	if got := disk(t, r, "f"); got != "1\nTWO\n3\nfour\n" {
		t.Errorf("a refusal changed the file: %q", got)
	}
}

func TestStash(t *testing.T) {
	r := newRepo(t)
	write(t, r, "f", "1\n")
	write(t, r, "g", "1\n")
	commit(t, r, "first", "f", "g")
	if list, err := r.Stashes(ctx); err != nil || len(list) != 0 {
		t.Fatal(list, err)
	}
	if r.StashSave(ctx, "") == nil {
		t.Error("stashed nothing")
	}
	write(t, r, "f", "2\n")
	must(t, r.Stage(ctx, []string{"f"}))
	write(t, r, "g", "2\n")
	write(t, r, "new", "new\n")
	must(t, r.StashSave(ctx, "Half: done"))
	if s := status(t, r); len(s.Staged)+len(s.Unstaged) != 0 {
		t.Fatalf("%+v", s)
	}
	write(t, r, "f", "3\n")
	must(t, r.StashSave(ctx, ""))

	list, err := r.Stashes(ctx)
	must(t, err)
	if len(list) != 2 || list[0].Message != "" || list[0].Branch != "main" || list[1].Message != "Half: done" || list[1].Untracked == "" {
		t.Fatalf("%+v", list)
	}
	first := list[1]
	files, err := r.StashFiles(ctx, first)
	must(t, err)
	if len(files) != 3 || files[2].Path != "new" || files[2].Kind != "untracked" {
		t.Fatalf("%+v", files)
	}
	for _, f := range files {
		if d, err := r.StashDiff(ctx, first, f); err != nil || d.Added != 1 {
			t.Errorf("%s: %+v %v", f.Path, d, err)
		}
	}

	must(t, r.StashDrop(ctx, first.Hash))
	must(t, r.StashKeep(ctx, first))
	must(t, r.StashRestore(ctx, first.Hash))
	if s := status(t, r); len(s.Staged) != 1 || len(s.Unstaged) != 2 || disk(t, r, "new") != "new\n" {
		t.Fatalf("%+v", s)
	}
	if list, _ = r.Stashes(ctx); len(list) != 1 {
		t.Fatalf("%+v", list)
	}

	commit(t, r, "second", "f", "g", "new")
	if err := r.StashRestore(ctx, list[0].Hash); err == nil || !strings.Contains(err.Error(), "conflict") {
		t.Errorf("conflict: %v", err)
	}
	if list, _ = r.Stashes(ctx); len(list) != 1 {
		t.Error("a conflicting stash was lost")
	}
}
