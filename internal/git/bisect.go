package git

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

const bisecting = "bisect"

const maxSuspects = 20

// Bisect is a search for the commit that broke something. Git keeps track of it, so it
// can be carried on after a restart or from a terminal.
type Bisect struct {
	From    string   `json:"from"`    // the branch to go back to, or the commit if there was none
	Testing *Commit  `json:"testing"` // what the files are at now
	Left    int      `json:"left"`    // commits that could still be the cause
	Answers int      `json:"answers"` // how many can be taken back
	Bad     string   `json:"bad"`
	Good    []string `json:"good"`
	Skipped []string `json:"skipped"`

	// One of these is set when it is over. Suspects are what is left when the commits
	// between them could not be tested.
	Found    *Commit  `json:"found"`
	Suspects []Commit `json:"suspects"`
}

func (b *Bisect) over() bool { return b.Found != nil || len(b.Suspects) > 0 }

// notBisecting keeps work from being done at a commit that is only being tested, because
// it would be left behind when the search ends.
func (r *Repo) notBisecting() error {
	if r.operation() == bisecting {
		return errors.New("Finish looking for what broke it first.")
	}
	return nil
}

// bisectTerms are the words for broken and working. Another program may have chosen its own.
func (r *Repo) bisectTerms() (bad, good string) {
	bad, good, ok := strings.Cut(strings.ReplaceAll(r.gitFile("BISECT_TERMS"), "\r", ""), "\n")
	if !ok {
		return "bad", "good"
	}
	return bad, good
}

// bisectStart is what was checked out before, as something that Git can look up.
func (r *Repo) bisectStart(ctx context.Context) string {
	from := r.gitFile("BISECT_START")
	if ref := "refs/heads/" + from; from != "" {
		if _, err := r.read(ctx, "rev-parse", "--verify", "--quiet", ref); err == nil {
			return ref
		}
	}
	if hashPattern.MatchString(from) {
		return from
	}
	return "HEAD"
}

// lastAnswer reads Git's record of the search. It gives the number of answers, the last
// one, and the record from before it.
func (r *Repo) lastAnswer() (count int, word, hash, before string) {
	at, record := 0, r.gitFile("BISECT_LOG")+"\n"
	for line := range strings.Lines(record) {
		if f := strings.Fields(line); len(f) == 4 && f[0] == "git" && f[1] == bisecting && f[2] != "start" {
			count, word, hash, before = count+1, f[2], f[3], record[:at]
		}
		at += len(line)
	}
	// Git describes each answer in a comment right above it.
	before, _, _ = cutLast(before, "# "+word+": ["+hash+"]")
	return count, word, hash, before
}

func (r *Repo) bisect(ctx context.Context) (*Bisect, error) {
	b := &Bisect{From: r.gitFile("BISECT_START"), Good: []string{}, Skipped: []string{}, Suspects: []Commit{}}
	b.Answers, _, _, _ = r.lastAnswer()
	res, err := r.read(ctx, "for-each-ref", "--format=%(objectname) %(refname:lstrip=2)", "refs/bisect")
	if err != nil {
		return b, err
	}
	bad, good := r.bisectTerms()
	for line := range strings.Lines(res.out) {
		hash, name, _ := strings.Cut(strings.TrimSpace(line), " ")
		switch {
		case name == bad:
			b.Bad = hash
		case strings.HasPrefix(name, good+"-"):
			b.Good = append(b.Good, hash)
		case strings.HasPrefix(name, "skip-"):
			b.Skipped = append(b.Skipped, hash)
		}
	}
	if b.Bad != "" && len(b.Good) > 0 {
		res, err := runWith(ctx, directGit(), r.Path, quickTimeout, strings.Join(append([]string{b.Bad, "--not"}, b.Good...), "\n")+"\n", "rev-list", "--stdin")
		if err != nil {
			return b, err
		}
		left := strings.Fields(res.out)
		b.Left = len(left)
		untested := slices.ContainsFunc(left, func(h string) bool { return h != b.Bad && !slices.Contains(b.Skipped, h) })
		if len(left) == 1 {
			b.Found, err = r.CommitInfo(ctx, b.Bad)
			return b, err
		} else if len(left) > 1 && !untested {
			b.Suspects, err = r.log(ctx, 0, maxSuspects, append([]string{"--no-walk"}, left[:min(len(left), maxSuspects)]...)...)
			return b, err
		}
	}
	head, err := r.head(ctx)
	if err != nil {
		return b, err
	}
	b.Testing, err = r.CommitInfo(ctx, head)
	return b, err
}

// BisectPlan is what looking for the cause since a commit would take.
type BisectPlan struct {
	Commits int `json:"commits"` // how many could be the cause
	Changed int `json:"changed"` // files that have to be stashed first
}

// PlanBisect checks that a search can start from a commit where things still worked.
func (r *Repo) PlanBisect(ctx context.Context, good string) (*BisectPlan, error) {
	if err := checkHash(good); err != nil {
		return nil, err
	}
	s, err := r.Status(ctx)
	if err != nil {
		return nil, err
	}
	switch {
	case s.Operation != "" || len(s.Conflicted) > 0:
		return nil, errors.New("Finish what is in progress first.")
	case s.Branch == "" || s.Head == "":
		return nil, errors.New("Switch to a branch first.")
	case s.Head == good:
		return nil, errors.New("That is the newest commit. Choose an older one, from when it still worked.")
	}
	if _, err := r.read(ctx, "merge-base", "--is-ancestor", good, s.Head); err != nil {
		return nil, fmt.Errorf("That commit isn't part of %s. Choose one that is.", s.Branch)
	}
	res, err := r.read(ctx, "rev-list", "--count", good+".."+s.Head, "--")
	if err != nil {
		return nil, err
	}
	p := &BisectPlan{}
	p.Commits, _ = strconv.Atoi(strings.TrimSpace(res.out))
	changed := map[string]bool{}
	for _, f := range append(s.Staged, s.Unstaged...) {
		if f.Kind != "untracked" {
			changed[f.Path] = true
		}
	}
	p.Changed = len(changed)
	return p, nil
}

// StartBisect puts the files half way between a commit that worked and the current one.
func (r *Repo) StartBisect(ctx context.Context, good string) error {
	p, err := r.PlanBisect(ctx, good)
	if err != nil {
		return err
	}
	if p.Changed > 0 {
		return errors.New("Commit or stash your changes first, so that they don't affect the tests.")
	}
	head, err := r.head(ctx)
	if err != nil {
		return err
	}
	if err := r.change(ctx, slowTimeout, "", "bisect", "start", head, good, "--"); err != nil {
		if r.operation() == bisecting {
			err = errors.Join(err, r.stopBisect(ctx))
		}
		return err
	}
	return nil
}

// AnswerBisect says how the commit being tested did: good, bad or skip. It is named, so
// that an answer can't land on another one.
func (r *Repo) AnswerBisect(ctx context.Context, hash, answer string) error {
	if r.operation() != bisecting {
		return errors.New("That search is already over.")
	}
	b, err := r.bisect(ctx)
	if err != nil {
		return err
	}
	if b.Testing == nil || b.Testing.Hash != hash {
		return errors.New("Your files are at another commit now. Look at which one before answering.")
	}
	bad, good := r.bisectTerms()
	was := ""
	switch {
	case b.Bad == hash:
		was = "bad"
	case slices.Contains(b.Good, hash):
		was = "good"
	case slices.Contains(b.Skipped, hash):
		was = "skip"
	}
	word, ok := map[string]string{"good": good, "bad": bad, "skip": "skip"}[answer]
	args := []string{"bisect", word, hash}
	if !ok {
		return fmt.Errorf("%q is not an answer", answer)
	}
	if was == answer {
		args = []string{"bisect", "next"} // something was in the way of moving on last time
	} else if was != "" {
		return errors.New("You already gave another answer for this commit. Take that back first.")
	}
	err = r.change(ctx, slowTimeout, "", args...)
	if err != nil {
		// Git also fails when only commits that were skipped are left. That is an answer.
		if now, e := r.bisect(ctx); e == nil && now.over() {
			return nil
		}
	}
	return err
}

// UndoAnswer takes back the last answer, and goes back to the commit it was about. Git can
// replay its own record for this, but then it forgets which branch to return to.
func (r *Repo) UndoAnswer(ctx context.Context) error {
	if r.operation() != bisecting {
		return errors.New("That search is already over.")
	}
	count, word, hash, before := r.lastAnswer()
	if count == 0 {
		return errors.New("There is no answer to take back.")
	}
	if err := checkHash(hash); err != nil {
		return err
	}
	// First what can be refused, because of changed files.
	if err := r.change(ctx, slowTimeout, "", "checkout", "-q", "--detach", hash, "--"); err != nil {
		return err
	}
	args := []string{"update-ref", "-d", "refs/bisect/" + word + "-" + hash}
	if bad, _ := r.bisectTerms(); word == bad {
		args = []string{"update-ref", "-d", "refs/bisect/" + bad}
		// Back to what was the oldest broken one before, if there was one.
		if _, rest, ok := cutLast(before, "# "+bad+": ["); ok {
			was, _, _ := strings.Cut(rest, "]")
			if err := checkHash(was); err != nil {
				return err
			}
			args = []string{"update-ref", "refs/bisect/" + bad, was}
		}
	}
	return errors.Join(r.change(ctx, quickTimeout, "", args...),
		os.WriteFile(filepath.Join(r.gitDir, "BISECT_LOG"), []byte(before), 0o644),
		os.WriteFile(filepath.Join(r.gitDir, "BISECT_EXPECTED_REV"), []byte(hash+"\n"), 0o644))
}

func cutLast(s, sep string) (before, after string, found bool) {
	i := strings.LastIndex(s, sep)
	if i < 0 {
		return s, "", false
	}
	return s[:i], s[i+len(sep):], true
}

func (r *Repo) stopBisect(ctx context.Context) error {
	return r.change(ctx, slowTimeout, "", "bisect", "reset")
}

// addBisect fills in how the search is going. Trouble with that must not hide the files.
func (r *Repo) addBisect(ctx context.Context, s *Status) {
	if s.Operation != bisecting {
		return
	}
	b, err := r.bisect(ctx)
	if err != nil {
		log.Printf("bisect: %v", err)
	}
	s.Bisect = b
}
