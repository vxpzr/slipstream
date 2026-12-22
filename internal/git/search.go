package git

import (
	"cmp"
	"context"
	"errors"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
)

const maxHits = 200

// Hit is a commit that matched a search. Why is id, message, author, file or code.
type Hit struct {
	Commit
	Why string `json:"why"`
}

type Found struct {
	Hits    []Hit `json:"hits"`
	Partial bool  `json:"partial"` // there are more
}

var hashStart = regexp.MustCompile(`^[0-9a-fA-F]{4,64}$`)

// Search finds commits on any branch, newest first. It looks at messages, authors, file
// names and IDs or, with code, for commits that added or removed the text itself.
func (r *Repo) Search(ctx context.Context, text string, code bool) (*Found, error) {
	found := &Found{Hits: []Hit{}}
	if !code {
		text = strings.TrimSpace(text)
	}
	if strings.TrimSpace(text) == "" || !r.hasHead(ctx) {
		return found, nil
	}
	if strings.ContainsAny(text, "\x00\r\n") {
		return nil, errors.New("Search for one line at a time.")
	}
	type way struct {
		why, path string
		args      []string
	}
	ways := []way{{why: "code", args: []string{"-S" + text}}}
	if !code {
		words := []string{"--all-match"}
		for word := range strings.FieldsSeq(text) {
			words = append(words, "--grep="+word)
		}
		ways = []way{{why: "message", args: words}, {why: "author", args: []string{"--author=" + text}}, {why: "file", path: pathPattern(text)}}
	}
	lists, errs := make([][]Commit, len(ways)), make([]error, len(ways))
	var wait sync.WaitGroup
	for i, w := range ways {
		wait.Go(func() {
			args := append([]string{"log", "-z", "--no-show-signature", "--format=" + logFormat, "--regexp-ignore-case", "--fixed-strings",
				"--max-count=" + strconv.Itoa(maxHits+1), "HEAD", "--branches", "--remotes", "--tags"}, w.args...)
			args = append(args, "--")
			find := ctx
			if w.path != "" {
				args = append(args, w.path)
				find = withEnv(ctx, "GIT_LITERAL_PATHSPECS=0")
			}
			res, err := runWith(find, directGit(), r.Path, slowTimeout, "", args...)
			lists[i], errs[i] = parseLog(res.out), err
		})
	}
	wait.Wait()
	if err := errors.Join(errs...); err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, err
	}

	seen := map[string]bool{}
	add := func(c Commit, why string) {
		if !seen[c.Hash] {
			seen[c.Hash] = true
			found.Hits = append(found.Hits, Hit{c, why})
		}
	}
	for i, list := range lists {
		if len(list) > maxHits {
			list, found.Partial = list[:maxHits], true
		}
		for _, c := range list {
			add(c, ways[i].why)
		}
	}
	slices.SortStableFunc(found.Hits, func(a, b Hit) int { return cmp.Compare(b.Time, a.Time) })
	if !code && hashStart.MatchString(text) {
		if res, err := r.read(ctx, "rev-parse", "--verify", "--quiet", strings.ToLower(text)+"^{commit}"); err == nil {
			if c, err := r.CommitInfo(ctx, strings.TrimSpace(res.out)); err == nil && !seen[c.Hash] {
				found.Hits = slices.Insert(found.Hits, 0, Hit{*c, "id"})
			}
		}
	}
	return found, nil
}

// pathPattern matches any path with the text somewhere in it.
func pathPattern(text string) string {
	text = strings.ReplaceAll(text, `\`, "/")
	return ":(top,icase)*" + strings.NewReplacer("*", `\*`, "?", `\?`, "[", `\[`).Replace(text) + "*"
}

// FoundIn names the first file of a commit that a search matched, or nothing.
func (r *Repo) FoundIn(ctx context.Context, hash, text string, code bool) (string, error) {
	if !code {
		files, err := r.CommitFiles(ctx, hash)
		if err != nil {
			return "", err
		}
		want := strings.ToLower(strings.ReplaceAll(strings.TrimSpace(text), `\`, "/"))
		for _, f := range files {
			if strings.Contains(strings.ToLower(f.Path), want) || strings.Contains(strings.ToLower(f.Orig), want) {
				return f.Path, nil
			}
		}
		return "", nil
	}
	if err := checkHash(hash); err != nil {
		return "", err
	}
	res, err := r.read(ctx, "show", "--format=", "--no-show-signature", "--first-parent", "-m", "-M", "--name-only", "-z", "--regexp-ignore-case", "-S"+text, hash, "--")
	if err != nil {
		return "", err
	}
	first, _, _ := strings.Cut(strings.TrimLeft(res.out, "\x00\n"), "\x00")
	return first, nil
}
