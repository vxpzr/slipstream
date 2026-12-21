package git

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"regexp"
	"strconv"
	"strings"
)

// rawLine is a line of a diff with its exact bytes, including how it ends.
// Its place in the list matches the one in Diff.Lines.
type rawLine struct {
	kind     string
	text     string
	old, new int // its number on each side or, on the side it isn't on, the next one's
}

var hunkHeader = regexp.MustCompile(`^@@ -(\d+)(?:,(\d+))? \+(\d+)(?:,(\d+))? @@`)

var errPickWhole = errors.New("Lines can't be picked from this file. Use the whole file instead.")

func parseRaw(out string) ([]rawLine, error) {
	var lines []rawLine
	var oldNo, newNo, sections int
	inHunk := false
	for raw := range strings.SplitSeq(strings.TrimSuffix(out, "\n"), "\n") {
		switch {
		case strings.HasPrefix(raw, "diff --"):
			inHunk = false
			sections++
		case strings.HasPrefix(raw, "@@"):
			m := hunkHeader.FindStringSubmatch(raw)
			if m == nil || sections != 1 {
				return nil, errPickWhole // a merge conflict, or a file that became another type
			}
			start := func(no, count string) int {
				n, _ := strconv.Atoi(no)
				if count == "0" {
					n++ // an empty side is named after the line before it
				}
				return n
			}
			inHunk = true
			oldNo, newNo = start(m[1], m[2]), start(m[3], m[4])
			lines = append(lines, rawLine{kind: LineHunk})
		case !inHunk:
		case strings.HasPrefix(raw, "\\"):
			if n := len(lines) - 1; n >= 0 {
				lines[n].text = strings.TrimSuffix(lines[n].text, "\n")
			}
			lines = append(lines, rawLine{kind: LineNote})
		default:
			l := rawLine{kind: LineContext, text: "\n", old: oldNo, new: newNo}
			if raw != "" {
				l.kind, l.text = raw[:1], raw[1:]+"\n"
			}
			if l.kind != LineAdd {
				oldNo++
			}
			if l.kind != LineDelete {
				newNo++
			}
			lines = append(lines, l)
		}
	}
	return lines, nil
}

// rebuild applies the picked lines of a diff to base, which is the diff's old
// side. In reverse, base is the new side and the picked lines are taken back out.
func rebuild(base string, lines []rawLine, picked map[int]bool, reverse bool) (string, error) {
	src := strings.SplitAfter(base, "\n")
	if src[len(src)-1] == "" {
		src = src[:len(src)-1]
	}
	gone, came := LineDelete, LineAdd
	if reverse {
		gone, came = came, gone
	}
	number := func(l rawLine) int {
		if reverse {
			return l.new
		}
		return l.old
	}

	// The diff has to describe base exactly. Only Windows line endings, which Git
	// may have converted, can differ.
	crlf := false
	for _, l := range lines {
		if l.kind != LineContext && l.kind != gone {
			continue
		}
		n := number(l)
		if n < 1 || n > len(src) || strings.TrimRight(src[n-1], "\r\n") != strings.TrimRight(l.text, "\r\n") {
			return "", errPickWhole
		}
		crlf = crlf || strings.HasSuffix(src[n-1], "\r\n") && !strings.HasSuffix(l.text, "\r\n")
	}

	var out strings.Builder
	ended := true
	emit := func(s string) {
		if !ended {
			// What was the last line no longer is.
			if crlf {
				out.WriteString("\r")
			}
			out.WriteString("\n")
		}
		out.WriteString(s)
		ended = strings.HasSuffix(s, "\n")
	}
	pos := 0
	copyTo := func(end int) {
		for ; pos < min(end, len(src)); pos++ {
			emit(src[pos])
		}
	}
	for i, l := range lines {
		switch l.kind {
		case LineContext:
			copyTo(number(l))
		case gone:
			copyTo(number(l) - 1)
			if picked[i] {
				pos++
			} else {
				copyTo(number(l))
			}
		case came:
			copyTo(number(l) - 1)
			if picked[i] {
				text := l.text
				if crlf && strings.HasSuffix(text, "\n") && !strings.HasSuffix(text, "\r\n") {
					text = strings.TrimSuffix(text, "\n") + "\r\n"
				}
				emit(text)
			}
		}
	}
	copyTo(len(src))
	return out.String(), nil
}

// pick checks a choice of lines against the file as it is now. The numbers are
// places in Diff.Lines, and tag is the Tag of the diff they were chosen from.
func (r *Repo) pick(ctx context.Context, file File, staged bool, tag string, numbers []int) (lines []rawLine, picked map[int]bool, all bool, err error) {
	if file.Kind == "conflicted" || strings.HasSuffix(file.Path, "/") {
		return nil, nil, false, errPickWhole
	}
	res, err := r.rawDiff(ctx, file, staged)
	if err != nil {
		return nil, nil, false, err
	}
	if tagOf(res) != tag {
		return nil, nil, false, fmt.Errorf("%s has changed since. Look again, then pick the lines.", file.Path)
	}
	if res.truncated {
		return nil, nil, false, errPickWhole
	}
	if lines, err = parseRaw(res.out); err != nil {
		return nil, nil, false, err
	}
	picked = map[int]bool{}
	for _, n := range numbers {
		if n >= 0 && n < len(lines) && (lines[n].kind == LineAdd || lines[n].kind == LineDelete) {
			picked[n] = true
		}
	}
	if len(picked) == 0 {
		return nil, nil, false, errors.New("Pick at least one changed line.")
	}
	changed := 0
	for _, l := range lines {
		if l.kind == LineAdd || l.kind == LineDelete {
			changed++
		}
	}
	return lines, picked, len(picked) == changed, nil
}

// StageLines adds the picked lines of an unstaged diff to the next commit. For a
// staged diff, it takes them out again. The file on disk is not touched.
func (r *Repo) StageLines(ctx context.Context, file File, staged bool, tag string, numbers []int) error {
	lines, picked, all, err := r.pick(ctx, file, staged, tag, numbers)
	if err != nil {
		return err
	}
	if all {
		if staged {
			return r.Unstage(ctx, file.paths())
		}
		return r.Stage(ctx, file.paths())
	}

	r.write.Lock()
	defer r.write.Unlock()
	res, err := r.read(ctx, "ls-files", "-s", "-z", "--", file.Path)
	if err != nil {
		return err
	}
	mode, base := "100644", ""
	if entry, _, found := strings.Cut(res.out, "\t"); found {
		f := strings.Fields(entry)
		if len(f) != 3 || f[2] != "0" || !strings.HasPrefix(f[0], "100") {
			return errPickWhole
		}
		mode = f[0]
		blob, err := r.read(ctx, "cat-file", "blob", f[1])
		if err != nil {
			return err
		}
		if blob.truncated {
			return errPickWhole
		}
		base = blob.out
	} else if file.Kind != "untracked" {
		return errPickWhole // staged as deleted, so there is nothing to put lines into
	} else if info, err := os.Lstat(r.abs(file.Path)); err != nil || !info.Mode().IsRegular() {
		return errPickWhole
	} else if info.Mode()&0o111 != 0 {
		mode = "100755"
	}
	text, err := rebuild(base, lines, picked, staged)
	if err != nil {
		return err
	}
	res, err = run(ctx, r.Path, quickTimeout, text, "hash-object", "-w", "--stdin")
	if err != nil {
		return err
	}
	entry := fmt.Sprintf("%s %s 0\t%s\x00", mode, strings.TrimSpace(res.out), file.Path)
	_, err = run(ctx, r.Path, quickTimeout, entry, "update-index", "--add", "-z", "--index-info")
	return err
}

// DiscardLines takes the picked lines of an unstaged diff out of the file on disk.
// It returns what UndoDiscard needs to put them back.
func (r *Repo) DiscardLines(ctx context.Context, file File, tag string, numbers []int) (string, error) {
	lines, picked, all, err := r.pick(ctx, file, false, tag, numbers)
	if err != nil {
		return "", err
	}
	if all {
		return r.Discard(ctx, []File{file})
	}
	return r.discarding([]string{file.Path}, func(root *os.Root) error {
		name := local(file.Path)
		info, err := root.Lstat(name)
		if err != nil || !info.Mode().IsRegular() || info.Size() > maxOutput {
			return errPickWhole
		}
		f, err := root.OpenFile(name, os.O_RDWR, 0)
		if err != nil {
			return err
		}
		defer f.Close()
		data, err := io.ReadAll(f)
		if err != nil {
			return err
		}
		text, err := rebuild(string(data), lines, picked, true)
		if err != nil {
			return err
		}
		if err := f.Truncate(0); err != nil {
			return err
		}
		if _, err := f.WriteAt([]byte(text), 0); err != nil {
			return err
		}
		return f.Close()
	})
}
