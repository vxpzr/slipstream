package git

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
)

// Conflict is a file that two sides changed in ways Git can't combine.
type Conflict struct {
	Tag string `json:"tag"` // identifies this exact content
	// Whole means that one side has to be taken as it is: the file is not text, or
	// one side deleted it.
	Whole         bool    `json:"whole"`
	OursDeleted   bool    `json:"oursDeleted"`
	TheirsDeleted bool    `json:"theirsDeleted"`
	TheirsLabel   string  `json:"theirsLabel"` // Git's name for the other side
	Blocks        []Block `json:"blocks"`
	Open          int     `json:"open"` // conflicts still in the file
}

// Block is either a conflict or the lines between two of them.
type Block struct {
	Conflict bool     `json:"conflict"`
	Ours     []string `json:"ours"`
	Theirs   []string `json:"theirs"`
	Line     int      `json:"line"`   // number of the first line
	Before   []string `json:"before"` // the start of the lines in between
	Hidden   int      `json:"hidden"` // how many of them were left out
	After    []string `json:"after"`  // the end of them
}

const contextLines = 4

// piece is a part of a file with conflict markers, with its exact bytes.
type piece struct {
	conflict     bool
	same         []string
	ours, theirs []string
}

func splitConflicts(text string) (pieces []piece, label string, ok bool) {
	const inSame, inOurs, inBase, inTheirs = 0, 1, 2, 3
	at := inSame
	cur := piece{}
	flush := func() {
		if cur.conflict || len(cur.same) > 0 {
			pieces = append(pieces, cur)
		}
		cur = piece{}
	}
	for line := range strings.SplitAfterSeq(text, "\n") {
		if line == "" {
			continue
		}
		bare := strings.TrimRight(line, "\r\n")
		switch {
		case at == inSame && strings.HasPrefix(bare, "<<<<<<< "):
			flush()
			cur.conflict = true
			at = inOurs
		case at == inOurs && (strings.HasPrefix(bare, "||||||| ") || bare == "|||||||"):
			at = inBase
		case (at == inOurs || at == inBase) && bare == "=======":
			at = inTheirs
		case at == inTheirs && strings.HasPrefix(bare, ">>>>>>> "):
			label = strings.TrimPrefix(bare, ">>>>>>> ")
			flush()
			at = inSame
		case at == inSame:
			cur.same = append(cur.same, line)
		case at == inOurs:
			cur.ours = append(cur.ours, line)
		case at == inTheirs:
			cur.theirs = append(cur.theirs, line)
		}
	}
	flush()
	return pieces, label, at == inSame
}

// sides reports which sides of a conflict still have the file.
func (r *Repo) sides(ctx context.Context, path string) (ours, theirs bool, err error) {
	res, err := r.read(ctx, "ls-files", "-u", "-z", "--", path)
	if err != nil {
		return false, false, err
	}
	if res.out == "" {
		return false, false, fmt.Errorf("%s has no conflicts any more.", path)
	}
	for rec := range strings.SplitSeq(res.out, "\x00") {
		entry, _, _ := strings.Cut(rec, "\t")
		if f := strings.Fields(entry); len(f) == 3 {
			ours = ours || f[2] == "2"
			theirs = theirs || f[2] == "3"
		}
	}
	return ours, theirs, nil
}

func (r *Repo) readFile(path string) (string, error) {
	root, err := os.OpenRoot(r.Path)
	if err != nil {
		return "", err
	}
	defer root.Close()
	info, err := root.Lstat(local(path))
	if err != nil {
		return "", err
	}
	if !info.Mode().IsRegular() || info.Size() > maxOutput {
		return "", errors.New("This is not a file that can be shown here.")
	}
	f, err := root.Open(local(path))
	if err != nil {
		return "", err
	}
	defer f.Close()
	data, err := io.ReadAll(f)
	return string(data), err
}

func (r *Repo) Conflict(ctx context.Context, path string) (*Conflict, error) {
	ours, theirs, err := r.sides(ctx, path)
	if err != nil {
		return nil, err
	}
	c := &Conflict{Blocks: []Block{}, OursDeleted: !ours, TheirsDeleted: !theirs, Whole: !ours || !theirs}
	text, err := r.readFile(path)
	c.Tag = fmt.Sprintf("%x", sha256.Sum256([]byte(text)))
	if c.Whole {
		return c, nil
	}
	if err != nil || strings.Contains(text[:min(len(text), 8000)], "\x00") {
		c.Whole = true
		return c, nil
	}
	pieces, label, ok := splitConflicts(text)
	if !ok {
		return nil, fmt.Errorf("The conflict markers in %s are incomplete. Fix the file in your editor.", path)
	}
	c.TheirsLabel = strings.TrimPrefix(strings.TrimPrefix(label, "refs/heads/"), "refs/remotes/")
	line := 1
	for _, p := range pieces {
		b := Block{Conflict: p.conflict, Line: line, Ours: clean(p.ours), Theirs: clean(p.theirs), Before: []string{}, After: []string{}}
		if p.conflict {
			c.Open++
			line += len(p.ours)
		} else {
			line += len(p.same)
			n := len(p.same)
			if n <= 2*contextLines+1 {
				b.Before = clean(p.same)
			} else {
				b.Before, b.After, b.Hidden = clean(p.same[:contextLines]), clean(p.same[n-contextLines:]), n-2*contextLines
			}
		}
		c.Blocks = append(c.Blocks, b)
	}
	return c, nil
}

func clean(lines []string) []string {
	out := make([]string, len(lines))
	for i, l := range lines {
		out[i] = cleanText(strings.TrimSuffix(l, "\n"))
	}
	return out
}

// Resolve writes the chosen side of every conflict in a file, then stages it. Each
// choice is ours, theirs, both, or flipped for both with theirs first.
func (r *Repo) Resolve(ctx context.Context, path, tag string, choices []string) error {
	if _, _, err := r.sides(ctx, path); err != nil {
		return err
	}
	text, err := r.readFile(path)
	if err != nil {
		return err
	}
	if fmt.Sprintf("%x", sha256.Sum256([]byte(text))) != tag {
		return fmt.Errorf("%s has changed since. Look again, then choose.", path)
	}
	pieces, _, ok := splitConflicts(text)
	if !ok {
		return errors.New("The conflict markers are incomplete.")
	}
	var out strings.Builder
	emit := func(lines []string) {
		for _, l := range lines {
			if s := out.String(); s != "" && !strings.HasSuffix(s, "\n") {
				out.WriteString("\n")
			}
			out.WriteString(l)
		}
	}
	n := 0
	for _, p := range pieces {
		if !p.conflict {
			emit(p.same)
			continue
		}
		if n >= len(choices) {
			return errors.New("Choose a side for every conflict first.")
		}
		switch choices[n] {
		case "ours":
			emit(p.ours)
		case "theirs":
			emit(p.theirs)
		case "both":
			emit(p.ours)
			emit(p.theirs)
		case "flipped":
			emit(p.theirs)
			emit(p.ours)
		default:
			return errors.New("Choose a side for every conflict first.")
		}
		n++
	}
	if n != len(choices) {
		return errors.New("The conflicts have changed. Look again, then choose.")
	}
	if n > 0 {
		root, err := os.OpenRoot(r.Path)
		if err != nil {
			return err
		}
		defer root.Close()
		f, err := root.OpenFile(local(path), os.O_WRONLY|os.O_TRUNC, 0)
		if err != nil {
			return err
		}
		_, err = f.WriteString(out.String())
		if err := errors.Join(err, f.Close()); err != nil {
			return err
		}
	}
	return r.Stage(ctx, []string{path})
}

// ResolveWhole takes one side's version of a whole file, which may mean deleting it.
func (r *Repo) ResolveWhole(ctx context.Context, path string, theirs bool) error {
	hasOurs, hasTheirs, err := r.sides(ctx, path)
	if err != nil {
		return err
	}
	side, has := "--ours", hasOurs
	if theirs {
		side, has = "--theirs", hasTheirs
	}
	if !has {
		return r.change(ctx, quickTimeout, "", "rm", "-q", "-f", "--", path)
	}
	if err := r.change(ctx, quickTimeout, "", "checkout", side, "--", path); err != nil {
		return err
	}
	return r.change(ctx, quickTimeout, "", "add", "--", path)
}

// Unresolve brings a resolved file's conflicts back.
func (r *Repo) Unresolve(ctx context.Context, path string) error {
	if err := r.change(ctx, quickTimeout, "", "update-index", "--unresolve", "--", path); err != nil {
		return err
	}
	ours, theirs, err := r.sides(ctx, path)
	if err != nil {
		return err
	}
	if !ours || !theirs {
		// There are no lines to compare. Show the version that is left.
		side := "--ours"
		if !ours {
			side = "--theirs"
		}
		return r.change(ctx, quickTimeout, "", "checkout", side, "--", path)
	}
	return r.change(ctx, quickTimeout, "", "checkout", "--merge", "--", path)
}
