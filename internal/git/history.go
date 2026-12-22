package git

import (
	"context"
	"fmt"
	"regexp"
	"strconv"
	"strings"
)

type Commit struct {
	Hash    string   `json:"hash"`
	Parents []string `json:"parents"`
	Author  string   `json:"author"`
	Time    int64    `json:"time"` // Unix seconds
	Refs    []string `json:"refs"`
	Subject string   `json:"subject"`
	Body    string   `json:"body"`
}

const logFormat = "%H%x1f%P%x1f%an%x1f%at%x1f%D%x1f%s%x1f%b"

var hashPattern = regexp.MustCompile(`^[0-9a-f]{40,64}$`)

func checkHash(hash string) error {
	if !hashPattern.MatchString(hash) {
		return fmt.Errorf("%q is not a commit", hash)
	}
	return nil
}

// Log lists the current branch's commits, or every branch's, newest first.
func (r *Repo) Log(ctx context.Context, all bool, skip, limit int) ([]Commit, error) {
	what := []string{}
	if r.operation() == bisecting {
		// HEAD is somewhere in the past then, which would hide what came after it.
		what = append(what, r.bisectStart(ctx))
	} else if r.hasHead(ctx) {
		what = append(what, "HEAD")
	}
	if all {
		// By time alone, a commit could come before one that was built on it in the same
		// second. That matters more here, where branches start in the middle of others.
		what = append(what, "--branches", "--remotes", "--date-order")
	}
	if len(what) == 0 {
		return []Commit{}, nil
	}
	return r.log(ctx, skip, limit, what...)
}

func (r *Repo) log(ctx context.Context, skip, limit int, what ...string) ([]Commit, error) {
	args := []string{"log", "-z", "--no-show-signature", "--format=" + logFormat,
		"--skip=" + strconv.Itoa(max(skip, 0)), "--max-count=" + strconv.Itoa(max(limit, 1))}
	res, err := r.read(ctx, append(append(args, what...), "--")...)
	if err != nil {
		return nil, err
	}
	return parseLog(res.out), nil
}

func parseLog(out string) []Commit {
	commits := []Commit{}
	for rec := range strings.SplitSeq(out, "\x00") {
		f := strings.SplitN(rec, "\x1f", 7)
		if len(f) != 7 {
			continue
		}
		t, _ := strconv.ParseInt(f[3], 10, 64)
		c := Commit{Hash: strings.TrimSpace(f[0]), Parents: strings.Fields(f[1]), Author: f[2],
			Time: t, Refs: []string{}, Subject: f[5], Body: strings.TrimSpace(f[6])}
		for ref := range strings.SplitSeq(f[4], ", ") {
			if ref != "" && !strings.HasPrefix(ref, "refs/bisect/") {
				c.Refs = append(c.Refs, ref)
			}
		}
		commits = append(commits, c)
	}
	return commits
}

// CommitFiles lists what a commit changed. Merges are compared with their first parent.
func (r *Repo) CommitFiles(ctx context.Context, hash string) ([]File, error) {
	if err := checkHash(hash); err != nil {
		return nil, err
	}
	res, err := r.read(ctx, "show", "--format=", "--no-show-signature", "--first-parent", "-m", "-M", "--name-status", "-z", hash, "--")
	if err != nil {
		return nil, err
	}
	files := []File{}
	f := strings.Split(res.out, "\x00")
	for i := 0; i+1 < len(f); i += 2 {
		code := strings.TrimSpace(f[i])
		if code == "" {
			break
		}
		file := File{Path: f[i+1], Kind: kindOf(code[0])}
		if (code[0] == 'R' || code[0] == 'C') && i+2 < len(f) {
			file.Orig, file.Path = f[i+1], f[i+2]
			i++
		}
		files = append(files, file)
	}
	return files, nil
}

func (r *Repo) CommitDiff(ctx context.Context, hash string, file File) (*Diff, error) {
	if err := checkHash(hash); err != nil {
		return nil, err
	}
	args := append([]string{"show", "--format=", "--no-show-signature", "--first-parent", "-m"}, diffFlags...)
	res, err := r.read(ctx, append(append(args, hash, "--"), file.paths()...)...)
	if err != nil {
		return nil, err
	}
	return parseDiff(res), nil
}

// Unpushed lists the current branch's commits that its upstream doesn't have, newest first.
func (r *Repo) Unpushed(ctx context.Context, limit int) ([]Commit, error) {
	return r.log(ctx, 0, limit, "@{upstream}..HEAD")
}
