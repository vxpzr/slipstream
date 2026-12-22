package git

import (
	"fmt"
	"strings"
	"testing"
)

// broken makes a branch of twelve commits, where the one at index 6 broke it.
func broken(t *testing.T) (*Repo, []string) {
	r := newRepo(t)
	var all []string
	for i := range 12 {
		text := "works\n"
		if i >= 6 {
			text = "broken\n"
		}
		write(t, r, "app.txt", text+fmt.Sprint(i))
		all = append(all, commit(t, r, fmt.Sprintf("Change %d", i), "app.txt"))
	}
	return r, all
}

func answer(t *testing.T, r *Repo) *Bisect {
	t.Helper()
	b := status(t, r).Bisect
	text, err := r.readFile("app.txt")
	must(t, err)
	say := "good"
	if strings.HasPrefix(text, "broken") {
		say = "bad"
	}
	must(t, r.AnswerBisect(ctx, b.Testing.Hash, say))
	return status(t, r).Bisect
}

func refuses(t *testing.T, want string, err error) {
	t.Helper()
	if err == nil || !strings.Contains(err.Error(), want) {
		t.Errorf("got %v, wanted %q", err, want)
	}
}

func TestBisect(t *testing.T) {
	r, all := broken(t)
	must(t, r.CreateBranch(ctx, "side/line"))
	r.Notice(ctx)
	p, err := r.PlanBisect(ctx, all[0])
	must(t, err)
	if p.Commits != 11 || p.Changed != 0 {
		t.Errorf("%+v", p)
	}
	must(t, r.StartBisect(ctx, all[0]))
	s := status(t, r)
	b := s.Bisect
	if s.Operation != "bisect" || b.From != "side/line" || b.Left != 11 || b.Testing == nil || b.Testing.Hash != s.Head || b.Bad != all[11] || len(b.Good) != 1 || b.Answers != 0 {
		t.Fatalf("%+v %+v", s, b)
	}
	// History still shows the whole branch, without Git's own markers.
	list, err := r.Log(ctx, false, 0, 50)
	must(t, err)
	if len(list) != 12 || strings.Contains(fmt.Sprint(list), "refs/bisect") {
		t.Errorf("%d %v", len(list), list)
	}
	refuses(t, "another commit now", r.AnswerBisect(ctx, all[11], "good")) // not what is being tested
	refuses(t, "not an answer", r.AnswerBisect(ctx, b.Testing.Hash, "reset"))
	refuses(t, "Finish looking", r.CreateBranch(ctx, "x"))
	refuses(t, "Finish looking", r.SwitchBranch(ctx, "main", false))
	refuses(t, "Finish looking", r.BranchFrom(ctx, "x", all[1]))
	refuses(t, "Finish looking", r.UndoCommit(ctx, s.Head))
	_, err = r.Commit(ctx, "x", "")
	refuses(t, "Finish looking", err)
	_, err = r.Continue(ctx)
	refuses(t, "Finish looking", err)
	refuses(t, "no answer", r.UndoAnswer(ctx))

	first := b.Testing.Hash
	b = answer(t, r)
	if b.Answers != 1 || b.Left >= 11 || b.Testing.Hash == first {
		t.Errorf("%+v", b)
	}
	must(t, r.UndoAnswer(ctx))
	if b = status(t, r).Bisect; b.Answers != 0 || b.Left != 11 || b.Testing.Hash != first || b.From != "side/line" {
		t.Errorf("undone: %+v", b)
	}
	for i := 0; b.Found == nil; i++ {
		if i == 5 {
			t.Fatal("it takes too long")
		}
		b = answer(t, r)
	}
	if b.Found.Hash != all[6] || b.Testing != nil {
		t.Errorf("%+v", b)
	}
	refuses(t, "", r.AnswerBisect(ctx, all[6], "bad"))
	must(t, r.UndoAnswer(ctx)) // also once it has been found
	if b = answer(t, r); b.Found == nil || b.Found.Hash != all[6] {
		t.Errorf("%+v", b)
	}
	must(t, r.Abort(ctx))
	if s = status(t, r); s.Operation != "" || s.Bisect != nil || s.Branch != "side/line" || s.Head != all[11] {
		t.Errorf("%+v", s)
	}
	steps, err := r.Timeline(ctx)
	must(t, err)
	if len(steps) != 0 {
		t.Errorf("%+v", steps)
	}
}

func TestBisectSkipped(t *testing.T) {
	r, all := broken(t)
	must(t, r.StartBisect(ctx, all[4]))
	for range 10 {
		b := status(t, r).Bisect
		if b.over() {
			break
		}
		switch h := b.Testing.Hash; h {
		case all[5], all[6], all[7]:
			must(t, r.AnswerBisect(ctx, h, "skip"))
		default:
			answer(t, r)
		}
	}
	b := status(t, r).Bisect
	if b.Found != nil || b.Testing != nil || len(b.Suspects) != 4 || len(b.Skipped) != 3 {
		t.Fatalf("%+v", b)
	}
	must(t, r.UndoAnswer(ctx))
	if b = status(t, r).Bisect; b.Testing == nil {
		t.Errorf("%+v", b)
	}
	must(t, r.Abort(ctx))

	// With only one commit since, there is nothing to test.
	must(t, r.StartBisect(ctx, all[10]))
	if b = status(t, r).Bisect; b.Found == nil || b.Found.Hash != all[11] {
		t.Errorf("%+v", b)
	}
	must(t, r.Abort(ctx))
}

func TestBisectWithChanges(t *testing.T) {
	r, all := broken(t)
	write(t, r, "app.txt", "mine")
	if p, err := r.PlanBisect(ctx, all[0]); err != nil || p.Changed != 1 {
		t.Errorf("%+v %v", p, err)
	}
	refuses(t, "Commit or stash", r.StartBisect(ctx, all[0]))
	must(t, r.StashSave(ctx, ""))
	_, err := r.PlanBisect(ctx, all[11])
	refuses(t, "newest", err)
	must(t, r.StartBisect(ctx, all[0]))
	_, err = r.PlanBisect(ctx, all[0])
	refuses(t, "in progress", err)

	// Testing can change files. Git won't move on over them, and the answer still counts.
	b := status(t, r).Bisect
	write(t, r, "app.txt", "changed by a test")
	refuses(t, "would be overwritten", r.AnswerBisect(ctx, b.Testing.Hash, "good"))
	refuses(t, "another answer", r.AnswerBisect(ctx, b.Testing.Hash, "bad"))
	refuses(t, "would be overwritten", r.Abort(ctx))
	must(t, r.StashSave(ctx, ""))
	must(t, r.AnswerBisect(ctx, b.Testing.Hash, "good"))
	if now := status(t, r).Bisect; now.Answers != 1 || now.Testing.Hash == b.Testing.Hash {
		t.Errorf("%+v", now)
	}
	must(t, r.Abort(ctx))

	must(t, r.BranchFrom(ctx, "old", all[3]))
	write(t, r, "b.txt", "b")
	apart := commit(t, r, "Apart", "b.txt")
	must(t, r.SwitchBranch(ctx, "main", false))
	_, err = r.PlanBisect(ctx, apart)
	refuses(t, "isn't part of main", err)
}

// A search that was started in a terminal, with words of its own.
func TestBisectFromATerminal(t *testing.T) {
	r, all := broken(t)
	gitIn(t, r.Path, "bisect", "start", "--term-new=slow", "--term-old=fast")
	gitIn(t, r.Path, "bisect", "slow")
	if b := status(t, r).Bisect; b.Left != 0 || b.Testing == nil || b.Testing.Hash != all[11] || b.Bad != all[11] || b.over() {
		t.Errorf("%+v", b)
	}
	gitIn(t, r.Path, "bisect", "fast", all[2])
	b := status(t, r).Bisect
	for range 6 {
		if !b.over() {
			b = answer(t, r)
		}
	}
	if b.Found == nil || b.Found.Hash != all[6] {
		t.Errorf("%+v", b)
	}
	must(t, r.UndoAnswer(ctx))
	if b = status(t, r).Bisect; b.over() {
		t.Errorf("%+v", b)
	}
	must(t, r.Abort(ctx))
}
