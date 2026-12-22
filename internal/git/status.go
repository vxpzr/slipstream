package git

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
)

// File is one changed file. Kind is added, modified, deleted, renamed, copied,
// typechange, untracked or conflicted.
type File struct {
	Path string `json:"path"`
	Orig string `json:"orig"`
	Kind string `json:"kind"`
}

type Status struct {
	Branch     string  `json:"branch"` // empty when HEAD is detached
	Head       string  `json:"head"`   // empty before the first commit
	Upstream   string  `json:"upstream"`
	Ahead      int     `json:"ahead"`
	Behind     int     `json:"behind"`
	Stashes    int     `json:"stashes"` // older versions of Git leave this at 0
	HasRemote  bool    `json:"hasRemote"`
	Operation  string  `json:"operation"` // merge, rebase, cherry-pick, revert or bisect in progress
	Merging    string  `json:"merging"`   // the other branch, during a merge
	Rebasing   string  `json:"rebasing"`  // the branch being moved, during a rebase
	Step       int     `json:"step"`      // which of its commits this is
	Steps      int     `json:"steps"`
	Staged     []File  `json:"staged"`
	Unstaged   []File  `json:"unstaged"`
	Conflicted []File  `json:"conflicted"`
	Bisect     *Bisect `json:"bisect"` // only during one
}

func (r *Repo) Status(ctx context.Context) (*Status, error) {
	var remotes result
	var remotesErr error
	var wg sync.WaitGroup
	wg.Go(func() { remotes, remotesErr = r.read(ctx, "remote") })
	res, err := r.read(ctx, "status", "--porcelain=v2", "--branch", "--show-stash", "-z", "--untracked-files=all")
	wg.Wait()
	if err != nil {
		return nil, err
	}
	s := parseStatus(res.out)
	if remotesErr != nil {
		return nil, remotesErr
	}
	s.HasRemote = strings.TrimSpace(remotes.out) != ""
	r.describe(s)
	r.addBisect(ctx, s)
	return s, nil
}

// Operation is what Git is in the middle of: merge, rebase, cherry-pick, revert, bisect or nothing.
func (r *Repo) Operation() string { return r.operation() }

func (r *Repo) operation() string {
	for _, op := range []struct{ file, name string }{
		{"rebase-merge", "rebase"}, {"rebase-apply", "rebase"},
		{"MERGE_HEAD", "merge"}, {"CHERRY_PICK_HEAD", "cherry-pick"}, {"REVERT_HEAD", "revert"},
		{"BISECT_LOG", bisecting},
	} {
		if _, err := os.Stat(filepath.Join(r.gitDir, op.file)); err == nil {
			return op.name
		}
	}
	return ""
}

func parseStatus(out string) *Status {
	s := &Status{Staged: []File{}, Unstaged: []File{}, Conflicted: []File{}}
	records := strings.Split(out, "\x00")
	for i := 0; i < len(records); i++ {
		rec := records[i]
		if len(rec) < 2 {
			continue
		}
		switch rec[0] {
		case '#':
			parseBranchHeader(s, rec)
		case '?':
			s.Unstaged = append(s.Unstaged, File{Path: rec[2:], Kind: "untracked"})
		case 'u':
			if f := strings.SplitN(rec, " ", 11); len(f) == 11 {
				s.Conflicted = append(s.Conflicted, File{Path: f[10], Kind: "conflicted"})
			}
		case '1':
			if f := strings.SplitN(rec, " ", 9); len(f) == 9 {
				s.add(f[1], f[8], "")
			}
		case '2':
			// The original path is its own record, right after this one.
			if f := strings.SplitN(rec, " ", 10); len(f) == 10 && i+1 < len(records) {
				i++
				s.add(f[1], f[9], records[i])
			}
		}
	}
	return s
}

func (s *Status) add(xy, path, orig string) {
	file := func(code byte) File {
		f := File{Path: path, Kind: kindOf(code)}
		if code == 'R' || code == 'C' {
			f.Orig = orig
		}
		return f
	}
	if len(xy) != 2 {
		return
	}
	if xy[0] != '.' {
		s.Staged = append(s.Staged, file(xy[0]))
	}
	if xy[1] != '.' {
		s.Unstaged = append(s.Unstaged, file(xy[1]))
	}
}

func parseBranchHeader(s *Status, rec string) {
	f := strings.Fields(rec)
	if len(f) < 3 {
		return
	}
	switch f[1] {
	case "branch.oid":
		if f[2] != "(initial)" {
			s.Head = f[2]
		}
	case "branch.head":
		if f[2] != "(detached)" {
			s.Branch = f[2]
		}
	case "branch.upstream":
		s.Upstream = f[2]
	case "stash":
		s.Stashes, _ = strconv.Atoi(f[2])
	case "branch.ab":
		if len(f) == 4 {
			s.Ahead, _ = strconv.Atoi(strings.TrimPrefix(f[2], "+"))
			s.Behind, _ = strconv.Atoi(strings.TrimPrefix(f[3], "-"))
		}
	}
}

func kindOf(code byte) string {
	switch code {
	case 'A':
		return "added"
	case 'D':
		return "deleted"
	case 'R':
		return "renamed"
	case 'C':
		return "copied"
	case 'T':
		return "typechange"
	default:
		return "modified"
	}
}
