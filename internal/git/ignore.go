package git

import (
	"bytes"
	"context"
	"errors"
	"io/fs"
	"os"
	"path"
	"slices"
	"strings"
)

const ignoreFile = ".gitignore"

// Ignored is what Ignore did, for UndoIgnore.
type Ignored struct {
	Paths []string `json:"paths"` // taken out of what Git tracks
	Lines []string `json:"lines"` // added to .gitignore
}

// Ignore adds files to .gitignore, and stops tracking them if Git does so already. With
// "kind" it is everything with the same ending as each file, and with "folder" all that
// is in the same folder. The files themselves stay where they are.
func (r *Repo) Ignore(ctx context.Context, paths []string, what string) (*Ignored, error) {
	var want []string
	for _, p := range paths {
		dir, name := path.Split(p)
		if name == ignoreFile || strings.ContainsAny(p, "\r\n") {
			return nil, errors.New("That file can't be ignored.")
		}
		line := "/" + escapeIgnore(p)
		switch {
		case what == "kind" && path.Ext(name) != "" && path.Ext(name) != name:
			line = "*" + escapeIgnore(path.Ext(name))
		case what == "folder" && dir != "":
			line = "/" + escapeIgnore(dir)
		}
		if !slices.Contains(want, line) {
			want = append(want, line)
		}
	}
	if len(want) == 0 {
		return nil, errors.New("There is nothing to ignore.")
	}
	done := &Ignored{Paths: []string{}, Lines: []string{}}
	res, err := runWith(ctx, directGit(), r.Path, quickTimeout, "", append([]string{"ls-files", "-z", "--"}, paths...)...)
	if err != nil {
		return nil, err
	}
	for p := range strings.SplitSeq(res.out, "\x00") {
		if p != "" && !slices.Contains(done.Paths, p) {
			done.Paths = append(done.Paths, p)
		}
	}
	err = r.editIgnore(func(lines []string) []string {
		for _, line := range want {
			if !slices.Contains(lines, line) {
				done.Lines = append(done.Lines, line)
			}
		}
		return append(lines, done.Lines...)
	})
	if err == nil && len(done.Paths) > 0 {
		err = r.change(ctx, quickTimeout, nulList(done.Paths), "rm", "--cached", "-q", "-f", "--pathspec-from-file=-", "--pathspec-file-nul")
	}
	return done, err
}

// UndoIgnore takes the lines out again. Files Git tracked before are tracked again.
func (r *Repo) UndoIgnore(ctx context.Context, done Ignored) error {
	err := r.editIgnore(func(lines []string) []string {
		for _, line := range done.Lines {
			for i := len(lines) - 1; i >= 0; i-- {
				if lines[i] == line {
					lines = slices.Delete(lines, i, i+1)
					break
				}
			}
		}
		return lines
	})
	if err != nil || len(done.Paths) == 0 || !r.hasHead(ctx) {
		return err
	}
	return r.change(ctx, quickTimeout, nulList(done.Paths), "reset", "-q", "--pathspec-from-file=-", "--pathspec-file-nul")
}

// editIgnore changes the lines of .gitignore, and keeps the line endings it has.
func (r *Repo) editIgnore(edit func([]string) []string) error {
	r.write.Lock()
	defer r.write.Unlock()
	root, err := os.OpenRoot(r.Path)
	if err != nil {
		return err
	}
	defer root.Close()
	mode := fs.FileMode(0o644)
	if info, err := root.Lstat(ignoreFile); err == nil {
		if !info.Mode().IsRegular() {
			return errors.New(".gitignore isn't a normal file, so Slipstream left it alone.")
		}
		mode = info.Mode().Perm()
	}
	old, err := root.ReadFile(ignoreFile)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return err
	}
	if bytes.IndexByte(old, 0) >= 0 {
		return errors.New(".gitignore isn't saved as UTF-8 text, so Git can't read it. Save it again as UTF-8 first.")
	}
	end := "\n"
	if bytes.Contains(old, []byte("\r\n")) {
		end = "\r\n"
	}
	var lines []string
	if text := strings.TrimSuffix(string(old), end); text != "" {
		lines = strings.Split(text, end)
	}
	before := slices.Clone(lines)
	if lines = edit(lines); slices.Equal(before, lines) {
		return nil
	}
	if len(lines) == 0 {
		return root.Remove(ignoreFile)
	}
	return root.WriteFile(ignoreFile, []byte(strings.Join(lines, end)+end), mode)
}

// escapeIgnore makes a path match only itself.
func escapeIgnore(p string) string {
	p = strings.NewReplacer(`\`, `\\`, "*", `\*`, "?", `\?`, "[", `\[`).Replace(p)
	if trimmed := strings.TrimRight(p, " "); trimmed != p {
		p = trimmed + strings.Repeat(`\ `, len(p)-len(trimmed))
	}
	return p
}
