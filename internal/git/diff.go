package git

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"unicode/utf8"
)

const (
	maxDiffLines = 200_000
	maxLineBytes = 2_000
)

// Line kinds, kept short because a diff can hold a great many of them.
const (
	LineContext = " "
	LineAdd     = "+"
	LineDelete  = "-"
	LineHunk    = "@"
	LineNote    = "\\"
)

type DiffLine struct {
	Kind string `json:"k"`
	Old  int    `json:"o"` // 0 when the line is not on that side
	New  int    `json:"n"`
	Text string `json:"t"`
}

type Diff struct {
	// Tag identifies this exact content. Unchanged means the caller already has it,
	// so Lines was left out.
	Tag       string     `json:"tag"`
	Unchanged bool       `json:"unchanged"`
	Lines     []DiffLine `json:"lines"`
	Added     int        `json:"added"`
	Deleted   int        `json:"deleted"`
	Binary    bool       `json:"binary"`
	Truncated bool       `json:"truncated"`
	Note      string     `json:"note"`
	// The contents on each side, for Picture. Empty when the file is not there.
	OldBlob string `json:"oldBlob"`
	NewBlob string `json:"newBlob"`
}

var diffFlags = []string{"--no-color", "--no-ext-diff", "--no-textconv", "-M", "--full-index"}

// Diff shows one file's staged or unstaged changes. Pass the Tag of the diff
// already on screen as known to avoid sending the same lines again.
func (r *Repo) Diff(ctx context.Context, file File, staged bool, known string) (*Diff, error) {
	if file.Kind == "untracked" && strings.HasSuffix(file.Path, "/") {
		return &Diff{Lines: []DiffLine{}, Note: "This folder is a separate Git repository."}, nil
	}
	res, err := r.rawDiff(ctx, file, staged)
	if err != nil {
		return nil, err
	}
	return tagged(res, known), nil
}

func (r *Repo) rawDiff(ctx context.Context, file File, staged bool) (result, error) {
	if file.Kind == "untracked" {
		args := append([]string{"diff", "--no-index"}, diffFlags...)
		res, err := r.read(ctx, append(args, "--", "/dev/null", file.Path)...)
		// With --no-index, exit code 1 only means that the files differ.
		var gitErr *Error
		if err != nil && !(errors.As(err, &gitErr) && gitErr.Code == 1) {
			return res, err
		}
		return res, nil
	}
	args := append([]string{"diff"}, diffFlags...)
	if staged {
		args = append(args, "--cached")
	}
	return r.read(ctx, append(append(args, "--"), file.paths()...)...)
}

func tagOf(res result) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(res.out))) }

func tagged(res result, known string) *Diff {
	tag := tagOf(res)
	if tag == known {
		return &Diff{Tag: tag, Unchanged: true, Lines: []DiffLine{}}
	}
	d := parseDiff(res)
	d.Tag = tag
	return d
}

func (f File) paths() []string {
	if f.Orig != "" {
		return []string{f.Orig, f.Path}
	}
	return []string{f.Path}
}

// ParsePatch reads the hunks of a patch that came from somewhere else, such as GitHub.
func ParsePatch(patch string) *Diff { return parseDiff(result{out: patch}) }

func parseDiff(res result) *Diff {
	d := &Diff{Lines: []DiffLine{}, Truncated: res.truncated}
	var oldNo, newNo int
	parents := 0 // 0 outside a hunk; 2 or more in a merge conflict's combined diff

	for raw := range strings.SplitSeq(strings.TrimSuffix(res.out, "\n"), "\n") {
		if len(d.Lines) >= maxDiffLines {
			d.Truncated = true
			break
		}
		// Every line inside a hunk has a prefix, so this can only be a header.
		if strings.HasPrefix(raw, "diff --") {
			parents = 0
			continue
		}
		if strings.HasPrefix(raw, "@@") {
			parents = len(raw) - len(strings.TrimLeft(raw, "@")) - 1
			oldNo, newNo = hunkStart(raw)
			d.Lines = append(d.Lines, DiffLine{Kind: LineHunk, Text: hunkLabel(raw)})
			continue
		}
		if parents == 0 {
			if strings.HasPrefix(raw, "Binary files ") {
				d.Binary = true
			} else if ids, ok := strings.CutPrefix(raw, "index "); ok && !strings.Contains(ids, ",") {
				ids, _, _ = strings.Cut(ids, " ")
				before, after, _ := strings.Cut(ids, "..")
				d.OldBlob, d.NewBlob = blobID(before), blobID(after)
			}
			continue
		}
		if strings.HasPrefix(raw, "\\") {
			d.Lines = append(d.Lines, DiffLine{Kind: LineNote, Text: "No newline at end of file"})
			continue
		}
		if raw == "" {
			raw = strings.Repeat(" ", parents) // some people have Git leave out the space
		}
		if len(raw) < parents {
			continue
		}
		line := DiffLine{Kind: LineContext, Text: cleanText(raw[parents:])}
		switch prefix := raw[:parents]; {
		case strings.Contains(prefix, "+"):
			line.Kind, line.New = LineAdd, newNo
			newNo++
			d.Added++
		case strings.Contains(prefix, "-"):
			line.Kind, line.Old = LineDelete, oldNo
			oldNo++
			d.Deleted++
		default:
			line.Old, line.New = oldNo, newNo
			oldNo++
			newNo++
		}
		if parents > 1 {
			line.Old = 0 // a combined diff has several old sides
		}
		d.Lines = append(d.Lines, line)
	}
	return d
}

func cleanText(s string) string {
	s = strings.TrimSuffix(s, "\r")
	if len(s) > maxLineBytes {
		cut := maxLineBytes
		for cut > 0 && !utf8.RuneStart(s[cut]) {
			cut--
		}
		s = s[:cut] + "…"
	}
	return strings.ToValidUTF8(s, "\uFFFD")
}

// hunkStart reads the first line numbers out of "@@ -12,7 +12,9 @@ func main".
func hunkStart(raw string) (oldNo, newNo int) {
	for _, f := range strings.Fields(raw)[1:] {
		if strings.HasPrefix(f, "@@") {
			break
		}
		n, _, _ := strings.Cut(f[1:], ",")
		v, _ := strconv.Atoi(n)
		if f[0] == '-' && oldNo == 0 {
			oldNo = v
		} else if f[0] == '+' {
			newNo = v
		}
	}
	return oldNo, newNo
}

func hunkLabel(raw string) string {
	rest := strings.TrimLeft(raw, "@")
	if _, label, ok := strings.Cut(rest, "@@"); ok {
		return cleanText(strings.TrimSpace(strings.TrimLeft(label, "@")))
	}
	return ""
}
