package git

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
)

// Stash is a set of changes put aside.
type Stash struct {
	Hash    string `json:"hash"`
	Message string `json:"message"` // empty when the user did not write one
	Branch  string `json:"branch"`
	Time    int64  `json:"time"`
	Label   string `json:"label"` // Git's own text for it, needed to put a deleted one back
	// Untracked is the commit that holds its new files, if it has any.
	Untracked string `json:"untracked"`
}

func (r *Repo) Stashes(ctx context.Context) ([]Stash, error) {
	list := []Stash{}
	if _, err := r.read(ctx, "rev-parse", "--verify", "--quiet", "refs/stash"); err != nil {
		return list, nil
	}
	res, err := r.read(ctx, "stash", "list", "-z", "--no-show-signature", "--format=%H%x1f%P%x1f%ct%x1f%gs")
	if err != nil {
		return nil, err
	}
	for rec := range strings.SplitSeq(res.out, "\x00") {
		f := strings.SplitN(rec, "\x1f", 4)
		if len(f) != 4 {
			continue
		}
		s := Stash{Hash: strings.TrimSpace(f[0]), Label: f[3]}
		s.Time, _ = strconv.ParseInt(f[2], 10, 64)
		if parents := strings.Fields(f[1]); len(parents) == 3 {
			s.Untracked = parents[2]
		}
		// "On main: message", or "WIP on main: 1a2b3c4 Last commit" without one.
		where, message, _ := strings.Cut(f[3], ": ")
		if branch, ok := strings.CutPrefix(where, "On "); ok {
			s.Branch, s.Message = branch, message
		} else if branch, ok := strings.CutPrefix(where, "WIP on "); ok {
			s.Branch = branch
		} else {
			s.Message = f[3]
		}
		list = append(list, s)
	}
	return list, nil
}

func (r *Repo) StashFiles(ctx context.Context, s Stash) ([]File, error) {
	files, err := r.CommitFiles(ctx, s.Hash)
	if err != nil || s.Untracked == "" {
		return files, err
	}
	extra, err := r.CommitFiles(ctx, s.Untracked)
	for _, f := range extra {
		files = append(files, File{Path: f.Path, Kind: "untracked"})
	}
	return files, err
}

func (r *Repo) StashDiff(ctx context.Context, s Stash, file File) (*Diff, error) {
	if file.Kind == "untracked" {
		return r.CommitDiff(ctx, s.Untracked, file)
	}
	return r.CommitDiff(ctx, s.Hash, file)
}

// StashSave puts all changes aside, new files included.
func (r *Repo) StashSave(ctx context.Context, message string) error {
	s, err := r.Status(ctx)
	if err != nil {
		return err
	}
	switch {
	case len(s.Conflicted) > 0:
		return errors.New("Resolve the conflicts before stashing.")
	case len(s.Staged)+len(s.Unstaged) == 0:
		return errors.New("There are no changes to stash.")
	case s.Head == "":
		return errors.New("Make a first commit before stashing.")
	}
	args := []string{"stash", "push", "--include-untracked"}
	if message = strings.TrimSpace(message); message != "" {
		args = append(args, "--message="+message)
	}
	return r.change(ctx, slowTimeout, "", args...)
}

// stashRef finds a stash's current place in the list, which shifts as others come and go.
func (r *Repo) stashRef(ctx context.Context, hash string) (string, error) {
	list, err := r.Stashes(ctx)
	if err != nil {
		return "", err
	}
	for i, s := range list {
		if s.Hash == hash {
			return fmt.Sprintf("stash@{%d}", i), nil
		}
	}
	return "", errors.New("That stash is no longer there.")
}

// StashRestore brings changes back and removes them from the list, unless they conflict.
func (r *Repo) StashRestore(ctx context.Context, hash string) error {
	r.write.Lock()
	defer r.write.Unlock()
	ref, err := r.stashRef(ctx, hash)
	if err != nil {
		return err
	}
	// --index also brings back which changes were staged, when that is still possible.
	_, err = run(ctx, r.Path, slowTimeout, "", "stash", "pop", "--index", ref)
	if err != nil && strings.Contains(err.Error(), "without --index") {
		_, err = run(ctx, r.Path, slowTimeout, "", "stash", "pop", ref)
	}
	if err == nil {
		return nil
	}
	if s, statusErr := r.Status(ctx); statusErr == nil && len(s.Conflicted) > 0 {
		return errors.New("The changes are back, but some conflict with your files. The stash is kept until you delete it.")
	}
	return err
}

func (r *Repo) StashDrop(ctx context.Context, hash string) error {
	r.write.Lock()
	defer r.write.Unlock()
	ref, err := r.stashRef(ctx, hash)
	if err != nil {
		return err
	}
	_, err = run(ctx, r.Path, quickTimeout, "", "stash", "drop", "-q", ref)
	return err
}

// StashKeep puts a deleted stash back in the list.
func (r *Repo) StashKeep(ctx context.Context, s Stash) error {
	if err := checkHash(s.Hash); err != nil {
		return err
	}
	return r.change(ctx, quickTimeout, "", "stash", "store", "--message="+s.Label, s.Hash)
}
