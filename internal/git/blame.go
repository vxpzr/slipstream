package git

import (
	"context"
	"errors"
	"strconv"
	"strings"
)

// BlameCommit is a commit that some line of a file comes from.
type BlameCommit struct {
	Hash    string `json:"hash"` // empty for lines that are not committed yet
	Author  string `json:"author"`
	Time    int64  `json:"time"`
	Subject string `json:"subject"`
	// Where the file was just before this commit. Empty if the commit created it.
	Before     string `json:"before"`
	BeforePath string `json:"beforePath"`
}

type Blame struct {
	Commits   []BlameCommit `json:"commits"`
	Lines     []string      `json:"lines"`
	From      []int         `json:"from"` // for each line, its place in Commits
	Truncated bool          `json:"truncated"`
	Binary    bool          `json:"binary"`
}

// Blame says which commit each line of a file comes from. With no commit it looks at
// the file as it is on disk, including changes that are not committed.
func (r *Repo) Blame(ctx context.Context, hash, path string) (*Blame, error) {
	args := []string{"blame", "--porcelain"}
	if hash != "" {
		if err := checkHash(hash); err != nil {
			return nil, err
		}
		args = append(args, hash)
	}
	res, err := r.read(ctx, append(args, "--", path)...)
	if err != nil {
		if strings.Contains(err.Error(), "no such path") {
			return nil, errors.New("This file has no history yet.")
		}
		return nil, err
	}
	return parseBlame(res), nil
}

func parseBlame(res result) *Blame {
	b := &Blame{Commits: []BlameCommit{}, Lines: []string{}, From: []int{}, Truncated: res.truncated}
	if strings.Contains(res.out, "\x00") {
		b.Binary = true
		return b
	}
	known := map[string]int{}
	at := -1
	for raw := range strings.SplitSeq(res.out, "\n") {
		if at < 0 { // the line that starts each entry
			hash, _, ok := strings.Cut(raw, " ")
			if !ok {
				break
			}
			i, seen := known[hash]
			if !seen {
				i = len(b.Commits)
				known[hash] = i
				c := BlameCommit{Hash: hash}
				if strings.Trim(hash, "0") == "" {
					c.Hash = ""
				}
				b.Commits = append(b.Commits, c)
			}
			at = i
			continue
		}
		if text, ok := strings.CutPrefix(raw, "\t"); ok {
			if len(b.Lines) >= maxDiffLines {
				b.Truncated = true
				break
			}
			b.Lines = append(b.Lines, cleanText(text))
			b.From = append(b.From, at)
			at = -1
			continue
		}
		c := &b.Commits[at]
		switch key, value, _ := strings.Cut(raw, " "); key {
		case "author":
			c.Author = value
		case "author-time":
			c.Time, _ = strconv.ParseInt(value, 10, 64)
		case "summary":
			c.Subject = value
		case "previous":
			c.Before, c.BeforePath, _ = strings.Cut(value, " ")
			if plain, err := strconv.Unquote(c.BeforePath); err == nil {
				c.BeforePath = plain
			}
		}
	}
	return b
}
