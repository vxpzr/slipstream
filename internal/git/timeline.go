package git

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

// The timeline remembers where every local branch was before and after each change,
// so that any of them can be taken back. It holds no copies: Git itself keeps commits
// that nothing points to for about as long as the timeline does.
const (
	keepSteps = 30 * 24 * time.Hour
	maxSteps  = 300
)

// Place is where HEAD is.
type Place struct {
	Branch string `json:"branch"` // empty when HEAD is detached
	Hash   string `json:"hash"`   // empty before the first commit
}

// Move is a branch that a step created, moved or deleted.
type Move struct {
	Branch string `json:"branch"`
	From   string `json:"from"` // empty when it was created
	To     string `json:"to"`   // empty when it was deleted
}

// Step is one thing that happened to the repository.
type Step struct {
	ID      string `json:"id"`
	Time    int64  `json:"time"`
	Kind    string `json:"kind"` // commit, uncommit, tidy, merge, rebase, pull, switch, branch, back, discard, stash or other
	Title   string `json:"title"`
	Outside bool   `json:"outside"` // done with another program
	By      string `json:"by"`      // the AI app that asked for it, if one did
	From    Place  `json:"from"`
	To      Place  `json:"to"`
	Moves   []Move `json:"moves"`

	// Discarded changes and deleted stashes move no branch. They come back by themselves.
	Discard string `json:"discard"`
	Stash   *Stash `json:"stash"`
	Usable  bool   `json:"usable"` // whether they still can; only set for the interface
}

type state struct {
	Head     Place             `json:"head"`
	Branches map[string]string `json:"branches"`
}

type timeline struct {
	Now   *state `json:"now"`
	Steps []Step `json:"steps"` // oldest first
}

func (r *Repo) timelineFile() string { return filepath.Join(r.gitDir, "slipstream", "timeline.json") }

func (r *Repo) loadTimeline() *timeline {
	t := &timeline{}
	data, err := os.ReadFile(r.timelineFile())
	if err != nil {
		return t
	}
	if err := json.Unmarshal(data, t); err != nil {
		log.Printf("ignoring an unreadable timeline: %v", err)
		return &timeline{}
	}
	return t
}

func (r *Repo) saveTimeline(t *timeline) error {
	oldest := time.Now().Add(-keepSteps).Unix()
	for len(t.Steps) > maxSteps || len(t.Steps) > 0 && t.Steps[0].Time < oldest {
		t.Steps = t.Steps[1:]
	}
	data, err := json.Marshal(t)
	if err != nil {
		return err
	}
	file := r.timelineFile()
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		return err
	}
	if err := os.WriteFile(file+".new", data, 0o600); err != nil {
		return err
	}
	return os.Rename(file+".new", file)
}

func (r *Repo) state(ctx context.Context) (*state, error) {
	res, err := r.read(ctx, "for-each-ref", "--format=%(refname:lstrip=2)%1f%(objectname)%1f%(HEAD)", "refs/heads")
	if err != nil {
		return nil, err
	}
	s := &state{Branches: map[string]string{}}
	for line := range strings.Lines(res.out) {
		f := strings.Split(strings.TrimRight(line, "\r\n"), "\x1f")
		if len(f) != 3 {
			continue
		}
		s.Branches[f[0]] = f[1]
		if f[2] == "*" {
			s.Head = Place{Branch: f[0], Hash: f[1]}
		}
	}
	if s.Head.Branch != "" {
		return s, nil
	}
	if ref, err := r.read(ctx, "symbolic-ref", "--quiet", "--short", "HEAD"); err == nil {
		s.Head.Branch = strings.TrimSpace(ref.out) // a branch with no commits yet
	} else if s.Head.Hash, err = r.head(ctx); err != nil {
		return nil, err
	}
	return s, nil
}

type byKey struct{}

// By marks what is done with a context as asked for by an AI app, for the timeline.
func By(ctx context.Context, app string) context.Context {
	return context.WithValue(ctx, byKey{}, app)
}

func newStep(kind, title string) Step {
	now := time.Now().UTC()
	return Step{ID: now.Format(discardID), Time: now.Unix(), Kind: kind, Title: title, Moves: []Move{}}
}

// catchUp adds a step if anything has moved since the last one. An empty title means
// that another program did it, so its own words are looked up.
func (r *Repo) catchUp(ctx context.Context, t *timeline, kind, title string) error {
	if r.operation() != "" {
		return nil // half way through; what counts is how it ends
	}
	now, err := r.state(ctx)
	if err != nil {
		return err
	}
	was := t.Now
	if was == nil {
		t.Now = now
		return r.saveTimeline(t)
	}
	step := newStep(kind, title)
	step.From, step.To = was.Head, now.Head
	for _, name := range slices.Sorted(maps.Keys(now.Branches)) {
		if from, to := was.Branches[name], now.Branches[name]; from != to {
			step.Moves = append(step.Moves, Move{name, from, to})
		}
	}
	for _, name := range slices.Sorted(maps.Keys(was.Branches)) {
		if _, ok := now.Branches[name]; !ok {
			step.Moves = append(step.Moves, Move{name, was.Branches[name], ""})
		}
	}
	if step.From == step.To && len(step.Moves) == 0 {
		return nil
	}
	if title == "" {
		step.Outside = true
		step.Kind, step.Title = r.explainStep(ctx, step)
	} else {
		step.By, _ = ctx.Value(byKey{}).(string)
	}
	t.Now = now
	t.Steps = append(t.Steps, step)
	return r.saveTimeline(t)
}

// explainStep puts what another program did into words, with help from Git's own notes.
func (r *Repo) explainStep(ctx context.Context, s Step) (kind, title string) {
	if s.From.Branch != s.To.Branch {
		if s.To.Branch == "" {
			return "switch", "Switched to commit " + s.To.Hash[:7]
		}
		return "switch", "Switched to " + s.To.Branch
	}
	if s.From.Hash == s.To.Hash {
		if len(s.Moves) > 1 {
			return "branch", fmt.Sprintf("Changed %d branches", len(s.Moves))
		}
		switch m := s.Moves[0]; {
		case m.From == "":
			return "branch", "Created " + m.Branch
		case m.To == "":
			return "branch", "Deleted " + m.Branch
		default:
			return "branch", "Moved " + m.Branch
		}
	}
	where := s.To.Branch
	if where == "" {
		where = "HEAD"
	}
	res, err := r.read(ctx, "log", "--walk-reflogs", "--no-show-signature", "--format=%H%x1f%gs", "--max-count=100", "HEAD", "--")
	if err != nil {
		return "other", "Moved " + where
	}
	var notes []string
	for line := range strings.Lines(res.out) {
		hash, note, _ := strings.Cut(strings.TrimSpace(line), "\x1f")
		if hash == s.From.Hash {
			break
		}
		notes = append(notes, note)
	}
	commits := 0
	for _, n := range notes {
		what, _, _ := strings.Cut(n, ":")
		switch {
		case strings.HasPrefix(what, "rebase"), strings.HasPrefix(what, "pull --rebase"):
			return "rebase", "Rebased " + where
		case what == "commit", what == "commit (amend)", what == "commit (initial)":
			commits++
		}
	}
	if len(notes) == 0 {
		return "other", "Moved " + where
	}
	what, rest, _ := strings.Cut(notes[0], ": ")
	switch {
	case len(notes) > 1 && commits == len(notes):
		return "commit", fmt.Sprintf("Made %d commits", commits)
	case len(notes) > 1:
		return "other", fmt.Sprintf("Made %d changes to %s", len(notes), where)
	case what == "commit (amend)":
		return "commit", "Changed the commit “" + rest + "”"
	case commits == 1:
		return "commit", "Committed “" + rest + "”"
	case what == "cherry-pick":
		return "other", "Copied the commit “" + rest + "”"
	case what == "revert":
		return "other", "Committed “" + rest + "”"
	case strings.HasPrefix(what, "merge "):
		return "merge", "Merged " + strings.TrimPrefix(what, "merge ")
	case strings.HasPrefix(what, "commit (merge)"):
		return "merge", "Finished a merge"
	case strings.HasPrefix(what, "pull"):
		return "pull", "Pulled"
	case what == "reset":
		return "other", "Reset " + where
	}
	return "other", "Moved " + where
}

// Step runs something that may move branches, and adds it to the timeline. Trouble with
// the timeline is only logged, because it must never stand in the way of the work itself.
func (r *Repo) Step(ctx context.Context, kind, title string, fn func() error) error {
	r.timing.Lock()
	defer r.timing.Unlock()
	record := context.WithoutCancel(ctx)
	t := r.loadTimeline()
	if err := r.catchUp(record, t, "", ""); err != nil {
		log.Printf("timeline: %v", err)
	}
	err := fn()
	if err := r.catchUp(record, t, kind, title); err != nil {
		log.Printf("timeline: %v", err)
	}
	return err
}

// Notice adds whatever other programs have done since the last step.
func (r *Repo) Notice(ctx context.Context) {
	if !r.timing.TryLock() {
		return // something is running, and will do this itself
	}
	defer r.timing.Unlock()
	if err := r.catchUp(ctx, r.loadTimeline(), "", ""); err != nil {
		log.Printf("timeline: %v", err)
	}
}

func (r *Repo) note(step Step) {
	r.timing.Lock()
	defer r.timing.Unlock()
	t := r.loadTimeline()
	if t.Now != nil {
		step.From, step.To = t.Now.Head, t.Now.Head
	}
	t.Steps = append(t.Steps, step)
	if err := r.saveTimeline(t); err != nil {
		log.Printf("timeline: %v", err)
	}
}

// NoteDiscard adds a discard, which UndoDiscard can bring back.
func (r *Repo) NoteDiscard(id, title string) {
	step := newStep("discard", title)
	step.Discard = id
	r.note(step)
}

// NoteStashDrop adds a deleted stash, which StashKeep can bring back.
func (r *Repo) NoteStashDrop(s Stash) {
	name := "a stash"
	if s.Message != "" {
		name = "the stash “" + s.Message + "”"
	} else if s.Branch != "" {
		name = "a stash from " + s.Branch
	}
	step := newStep("stash", "Deleted "+name)
	step.Stash = &s
	r.note(step)
}

// Timeline lists what happened here, newest first.
func (r *Repo) Timeline(ctx context.Context) ([]Step, error) {
	r.Notice(ctx)
	steps := r.loadTimeline().Steps
	var kept map[string]bool
	for i := range steps {
		s := &steps[i]
		if s.Discard != "" {
			_, err := os.Stat(r.discardedDir(s.Discard, manifestName))
			s.Usable = err == nil
		}
		if s.Stash != nil {
			if kept == nil {
				list, err := r.Stashes(ctx)
				if err != nil {
					return nil, err
				}
				kept = map[string]bool{}
				for _, k := range list {
					kept[k.Hash] = true
				}
			}
			s.Usable = !kept[s.Stash.Hash] && r.have(ctx, s.Stash.Hash) == nil
		}
	}
	slices.Reverse(steps)
	if steps == nil {
		steps = []Step{}
	}
	return steps, nil
}

// have fails unless Git still has every one of these commits.
func (r *Repo) have(ctx context.Context, hashes ...string) error {
	if len(hashes) == 0 {
		return nil
	}
	for _, h := range hashes {
		if err := checkHash(h); err != nil {
			return err
		}
	}
	res, err := runWith(ctx, directGit(), r.Path, quickTimeout, strings.Join(hashes, "\n")+"\n", "cat-file", "--batch-check")
	if err != nil {
		return err
	}
	if strings.Contains(res.out, " missing") {
		return errors.New("Git has already cleared away some of those commits.")
	}
	return nil
}

// Return is what going back to before a step would do.
type Return struct {
	To       Place    `json:"to"`
	Soft     bool     `json:"soft"`     // files stay as they are, so undone commits become changes again
	Leaves   []Commit `json:"leaves"`   // commits that come off the current branch, at most 100
	Returns  []Commit `json:"returns"`  // commits that come back, at most 100
	Pushed   int      `json:"pushed"`   // how many of those that leave are already on a remote
	Branches []Move   `json:"branches"` // other branches that move or come back
	Problem  string   `json:"problem"`  // why it can't be done, if it can't
}

// plan works out how to go back to before a step.
func (r *Repo) plan(ctx context.Context, t *timeline, id string) (*Return, *state, error) {
	at := slices.IndexFunc(t.Steps, func(s Step) bool { return s.ID == id })
	if at < 0 || t.Now == nil {
		return nil, nil, errors.New("That is no longer on the timeline.")
	}
	want := &state{Head: t.Now.Head, Branches: maps.Clone(t.Now.Branches)}
	out := &Return{Leaves: []Commit{}, Returns: []Commit{}, Branches: []Move{}, Soft: t.Steps[at].Kind == "commit"}
	for i := len(t.Steps) - 1; i >= at; i-- {
		s := t.Steps[i]
		if s.Discard != "" || s.Stash != nil {
			continue
		}
		out.Soft = out.Soft && (s.Kind == "commit" || s.Kind == "uncommit" || s.Kind == "tidy")
		want.Head = s.From
		for _, m := range s.Moves {
			if m.From == "" {
				delete(want.Branches, m.Branch)
			} else {
				want.Branches[m.Branch] = m.From
			}
		}
	}
	out.To = want.Head
	now := t.Now.Head
	if r.operation() != "" {
		out.Problem = "Finish what is in progress first."
		return out, want, nil
	}
	if out.To.Hash == "" || now.Hash == "" {
		out.Problem = "There was no commit yet, so there is nothing to go back to."
		return out, want, nil
	}
	need := []string{out.To.Hash}
	for _, name := range slices.Sorted(maps.Keys(want.Branches)) {
		from, to := t.Now.Branches[name], want.Branches[name]
		if from == to {
			continue
		}
		need = append(need, to)
		if name != now.Branch || out.To.Branch != now.Branch {
			out.Branches = append(out.Branches, Move{name, from, to})
		}
	}
	if err := r.have(ctx, need...); err != nil {
		out.Problem = err.Error()
		return out, want, nil
	}
	elsewhere, err := r.openElsewhere(ctx, now.Branch)
	if err != nil {
		return nil, nil, err
	}
	for name := range elsewhere {
		if name == out.To.Branch || want.Branches[name] != "" && want.Branches[name] != t.Now.Branches[name] {
			out.Problem = name + " is open in another folder, so it can't be moved from here."
			return out, want, nil
		}
	}
	if out.To.Hash == now.Hash {
		return out, want, nil
	}
	if out.Leaves, err = r.log(ctx, 0, 100, out.To.Hash+".."+now.Hash); err != nil {
		return nil, nil, err
	}
	if out.Returns, err = r.log(ctx, 0, 100, now.Hash+".."+out.To.Hash); err != nil {
		return nil, nil, err
	}
	if len(out.Leaves) > 0 {
		count := func(args ...string) (n int, err error) {
			res, err := r.read(ctx, append([]string{"rev-list", "--count", out.To.Hash + ".." + now.Hash}, args...)...)
			if err == nil {
				n, err = strconv.Atoi(strings.TrimSpace(res.out))
			}
			return n, err
		}
		all, err := count()
		if err != nil {
			return nil, nil, err
		}
		unpushed, err := count("--not", "--remotes")
		if err != nil {
			return nil, nil, err
		}
		out.Pushed = all - unpushed
	}
	return out, want, nil
}

// openElsewhere lists branches that are checked out in other folders.
func (r *Repo) openElsewhere(ctx context.Context, here string) (map[string]bool, error) {
	res, err := r.read(ctx, "worktree", "list", "--porcelain")
	if err != nil {
		return nil, err
	}
	out := map[string]bool{}
	for line := range strings.Lines(res.out) {
		if name, ok := strings.CutPrefix(strings.TrimSpace(line), "branch refs/heads/"); ok && name != here {
			out[name] = true
		}
	}
	return out, nil
}

// Before says what going back to before a step would do, without doing it.
func (r *Repo) Before(ctx context.Context, id string) (*Return, error) {
	out, _, err := r.plan(ctx, r.loadTimeline(), id)
	return out, err
}

// GoBack puts HEAD and the local branches back to where they were before a step.
// Branches made since then stay. Uncommitted work is never overwritten: Git refuses
// instead. It is a step of its own, whose id it returns, so it can be taken back too.
func (r *Repo) GoBack(ctx context.Context, id string) (string, error) {
	r.timing.Lock()
	defer r.timing.Unlock()
	ctx = context.WithoutCancel(ctx) // stopping half way would be worse than finishing
	t := r.loadTimeline()
	if err := r.catchUp(ctx, t, "", ""); err != nil {
		return "", err
	}
	plan, want, err := r.plan(ctx, t, id)
	if err != nil {
		return "", err
	}
	if plan.Problem != "" {
		return "", errors.New(plan.Problem)
	}
	title := ""
	for _, s := range t.Steps {
		if s.ID == id {
			title = "Went back to before: " + s.Title
			if s.Kind == "back" {
				title = "Undid going back"
			}
		}
	}
	steps := len(t.Steps)
	if err := r.moveTo(ctx, t.Now, want, plan); err != nil {
		return "", err
	}
	if err := r.catchUp(ctx, t, "back", title); err != nil {
		return "", err
	}
	if len(t.Steps) == steps {
		return "", errors.New("Everything is already as it was then.")
	}
	return t.Steps[len(t.Steps)-1].ID, nil
}

func (r *Repo) moveTo(ctx context.Context, now, want *state, plan *Return) error {
	r.write.Lock()
	defer r.write.Unlock()
	git := func(stdin string, args ...string) error {
		_, err := run(ctx, r.Path, slowTimeout, stdin, args...)
		return err
	}
	if s, err := r.Status(ctx); err != nil {
		return err
	} else if len(s.Conflicted) > 0 {
		return errors.New("Resolve the conflicts first.")
	}
	// Let go of the branch first, so that every branch can then be moved in one go. This
	// is also the only part that touches files, and Git refuses if work would be lost.
	const why = "slipstream: go back"
	if plan.Soft {
		if err := git("", "update-ref", "--no-deref", "-m", why, "HEAD", want.Head.Hash, now.Head.Hash); err != nil {
			return err
		}
	} else if err := git("", "switch", "--quiet", "--detach", want.Head.Hash); err != nil {
		return err
	}
	var moves strings.Builder
	for _, name := range slices.Sorted(maps.Keys(want.Branches)) {
		// Naming the old place makes Git refuse if anything has moved in the meantime.
		if from, to := now.Branches[name], want.Branches[name]; from == "" {
			fmt.Fprintf(&moves, "create refs/heads/%s %s\n", name, to)
		} else if from != to {
			fmt.Fprintf(&moves, "update refs/heads/%s %s %s\n", name, to, from)
		}
	}
	var err error
	if moves.Len() > 0 {
		err = git(moves.String(), "update-ref", "-m", why, "--stdin")
	}
	if err == nil && want.Head.Branch != "" {
		err = git("", "symbolic-ref", "-m", why, "HEAD", "refs/heads/"+want.Head.Branch)
	}
	if err == nil {
		return nil
	}
	// The branches did not move, so go back to the one that was open.
	var back error
	if !plan.Soft {
		back = git("", "switch", "--quiet", "--detach", now.Head.Hash)
	}
	if back == nil && now.Head.Branch != "" {
		back = git("", "symbolic-ref", "-m", why, "HEAD", "refs/heads/"+now.Head.Branch)
	} else if back == nil && plan.Soft {
		back = git("", "update-ref", "--no-deref", "-m", why, "HEAD", now.Head.Hash)
	}
	return errors.Join(err, back)
}

// Subject is the first line of a commit's message.
func (r *Repo) Subject(ctx context.Context, hash string) string {
	if checkHash(hash) != nil {
		return ""
	}
	res, err := r.read(ctx, "log", "-1", "--no-show-signature", "--format=%s", hash, "--")
	if err != nil {
		return ""
	}
	return strings.TrimSpace(res.out)
}
