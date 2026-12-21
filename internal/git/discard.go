package git

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Everything discarded is first copied into the repository's .git folder, so it
// can be put back exactly, even after a restart.
const (
	keepDiscarded = 30 * 24 * time.Hour
	discardID     = "20060102-150405.000000000"
	manifestName  = "files.json"
)

var discardPattern = regexp.MustCompile(`^\d{8}-\d{6}\.\d{9}$`)

// keptFile is a file as it was before a discard.
type keptFile struct {
	Path  string      `json:"path"`
	Kind  string      `json:"kind"` // file, link, or none when there was no file
	Mode  fs.FileMode `json:"mode"`
	Link  string      `json:"link"`
	After string      `json:"after"` // what the discard left behind, as described by look
}

func local(p string) string         { return filepath.FromSlash(p) }
func (r *Repo) abs(p string) string { return filepath.Join(r.Path, local(p)) }
func (r *Repo) discardedDir(parts ...string) string {
	return filepath.Join(append([]string{r.gitDir, "slipstream", "discarded"}, parts...)...)
}

// Discard throws away the unstaged changes to files and deletes untracked ones.
// It returns what UndoDiscard needs to put them back.
func (r *Repo) Discard(ctx context.Context, files []File) (string, error) {
	s, err := r.Status(ctx)
	if err != nil {
		return "", err
	}
	now := map[string]File{}
	for _, f := range s.Unstaged {
		now[f.Path] = f
	}
	var paths, tracked, untracked []string
	for _, f := range files {
		// Go by what the file is now, not what it was when the user last looked.
		is, ok := now[f.Path]
		if !ok || is.Kind != f.Kind {
			return "", fmt.Errorf("%s has changed since. Look again before discarding it.", f.Path)
		}
		if info, err := os.Lstat(r.abs(f.Path)); is.Orig != "" || strings.HasSuffix(f.Path, "/") || err == nil && info.IsDir() {
			return "", fmt.Errorf("%s can't be discarded here.", f.Path)
		}
		paths = append(paths, f.Path)
		if is.Kind == "untracked" {
			untracked = append(untracked, f.Path)
		} else {
			tracked = append(tracked, f.Path)
		}
	}
	if len(paths) == 0 {
		return "", errors.New("There is nothing to discard.")
	}
	return r.discarding(paths, func(root *os.Root) error {
		if len(tracked) > 0 {
			if _, err := run(ctx, r.Path, slowTimeout, nulList(tracked), "restore", "--worktree", "--pathspec-from-file=-", "--pathspec-file-nul"); err != nil {
				return err
			}
		}
		for _, p := range untracked {
			if err := root.Remove(local(p)); err != nil {
				return err
			}
			// Git does not track empty folders, so do not leave any behind.
			for dir := path.Dir(p); dir != "."; dir = path.Dir(dir) {
				if root.Remove(local(dir)) != nil {
					break // not empty
				}
			}
		}
		return nil
	})
}

// discarding copies files away, then runs fn, which changes them. If fn fails,
// the files are put back at once.
func (r *Repo) discarding(paths []string, fn func(*os.Root) error) (id string, err error) {
	r.write.Lock()
	defer r.write.Unlock()
	root, err := os.OpenRoot(r.Path)
	if err != nil {
		return "", err
	}
	defer root.Close()
	r.forgetOldDiscards()

	id = time.Now().UTC().Format(discardID)
	dir := r.discardedDir(id)
	if err := os.MkdirAll(r.discardedDir(), 0o700); err != nil {
		return "", err
	}
	if err := os.Mkdir(dir, 0o700); err != nil {
		return "", err
	}
	kept := make([]keptFile, len(paths))
	save := func() error {
		data, err := json.Marshal(kept)
		if err != nil {
			return err
		}
		return os.WriteFile(filepath.Join(dir, manifestName), data, 0o600)
	}
	for i, p := range paths {
		if kept[i], err = keep(root, p, filepath.Join(dir, strconv.Itoa(i))); err != nil {
			os.RemoveAll(dir)
			return "", fmt.Errorf("%s could not be backed up, so nothing was discarded: %w", p, err)
		}
	}
	if err := save(); err != nil {
		os.RemoveAll(dir)
		return "", err
	}
	if err := fn(root); err != nil {
		if back := putBack(root, dir, kept); back != nil {
			return "", fmt.Errorf("%w\nSome files could not be put back. Copies are in %s", err, dir)
		}
		os.RemoveAll(dir)
		return "", err
	}
	for i := range kept {
		kept[i].After = look(root, kept[i].Path)
	}
	return id, save()
}

func keep(root *os.Root, p, to string) (keptFile, error) {
	k := keptFile{Path: p, Kind: "none"}
	info, err := root.Lstat(local(p))
	if errors.Is(err, fs.ErrNotExist) {
		return k, nil
	}
	if err != nil {
		return k, err
	}
	k.Mode = info.Mode().Perm()
	switch {
	case info.Mode()&fs.ModeSymlink != 0:
		k.Kind = "link"
		k.Link, err = root.Readlink(local(p))
		return k, err
	case !info.Mode().IsRegular():
		return k, errors.New("it is not a normal file")
	}
	k.Kind = "file"
	from, err := root.Open(local(p))
	if err != nil {
		return k, err
	}
	defer from.Close()
	out, err := os.OpenFile(to, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return k, err
	}
	_, err = io.Copy(out, from)
	return k, errors.Join(err, out.Close())
}

func putBack(root *os.Root, dir string, kept []keptFile) error {
	var errs []error
	for i, k := range kept {
		errs = append(errs, putBackOne(root, filepath.Join(dir, strconv.Itoa(i)), k))
	}
	return errors.Join(errs...)
}

func putBackOne(root *os.Root, from string, k keptFile) error {
	name := local(k.Path)
	if k.Kind != "file" {
		if err := root.Remove(name); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
		if k.Kind == "none" {
			return nil
		}
	}
	if err := root.MkdirAll(filepath.Dir(name), 0o755); err != nil {
		return err
	}
	if k.Kind == "link" {
		return root.Symlink(k.Link, name)
	}
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer in.Close()
	if info, err := root.Lstat(name); err == nil && !info.Mode().IsRegular() {
		if err := root.Remove(name); err != nil {
			return err
		}
	}
	out, err := root.OpenFile(name, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, k.Mode)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	return errors.Join(err, out.Close(), root.Chmod(name, k.Mode))
}

// look describes what is at a path, so that a later change to it can be noticed.
func look(root *os.Root, p string) string {
	info, err := root.Lstat(local(p))
	if errors.Is(err, fs.ErrNotExist) {
		return "none"
	}
	if err != nil {
		return "unknown"
	}
	if info.Mode()&fs.ModeSymlink != 0 {
		link, _ := root.Readlink(local(p))
		return "link " + link
	}
	if !info.Mode().IsRegular() {
		return "other"
	}
	f, err := root.Open(local(p))
	if err != nil {
		return "unknown"
	}
	defer f.Close()
	sum := sha256.New()
	if _, err := io.Copy(sum, f); err != nil {
		return "unknown"
	}
	return fmt.Sprintf("file %x", sum.Sum(nil))
}

// UndoDiscard puts discarded files back as they were and returns how many. An empty
// id means the latest discard. Files that have changed since are never overwritten.
func (r *Repo) UndoDiscard(id string) (int, error) {
	r.write.Lock()
	defer r.write.Unlock()
	if id == "" {
		if all := r.discards(); len(all) > 0 {
			id = all[len(all)-1]
		}
	}
	if !discardPattern.MatchString(id) {
		return 0, errors.New("There are no discarded changes to bring back.")
	}
	dir := r.discardedDir(id)
	data, err := os.ReadFile(filepath.Join(dir, manifestName))
	if err != nil {
		return 0, errors.New("Those changes have already been brought back.")
	}
	var kept []keptFile
	if err := json.Unmarshal(data, &kept); err != nil {
		return 0, err
	}
	root, err := os.OpenRoot(r.Path)
	if err != nil {
		return 0, err
	}
	defer root.Close()
	for _, k := range kept {
		if look(root, k.Path) != k.After {
			return 0, fmt.Errorf("%s has changed since, so nothing was brought back. The discarded copies are in %s", k.Path, dir)
		}
	}
	if err := putBack(root, dir, kept); err != nil {
		return 0, fmt.Errorf("Not everything could be brought back. Copies are in %s\n%w", dir, err)
	}
	return len(kept), os.RemoveAll(dir)
}

// discards lists what can be brought back, oldest first.
func (r *Repo) discards() []string {
	entries, _ := os.ReadDir(r.discardedDir())
	ids := []string{}
	for _, e := range entries {
		if e.IsDir() && discardPattern.MatchString(e.Name()) {
			ids = append(ids, e.Name())
		}
	}
	slices.Sort(ids)
	return ids
}

func (r *Repo) forgetOldDiscards() {
	for _, id := range r.discards() {
		if t, err := time.Parse(discardID, id); err == nil && time.Since(t) > keepDiscarded {
			os.RemoveAll(r.discardedDir(id))
		}
	}
}
