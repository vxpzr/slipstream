package git

import (
	"context"
	"net/url"
	"regexp"
	"strings"
)

// Slug names a repository on GitHub.
type Slug struct {
	Owner string `json:"owner"`
	Name  string `json:"name"`
}

// GitHub finds the repository's page on GitHub, or nil if it has none. In a fork,
// "upstream" is where pull requests are usually opened, so it wins over "origin".
func (r *Repo) GitHub(ctx context.Context) (*Slug, error) {
	res, err := r.read(ctx, "remote", "-v")
	if err != nil {
		return nil, err
	}
	var best *Slug
	rank := 0
	for line := range strings.SplitSeq(res.out, "\n") {
		name, rest, _ := strings.Cut(strings.TrimSpace(line), "\t")
		address, isFetch := strings.CutSuffix(rest, " (fetch)")
		if !isFetch {
			continue
		}
		slug := parseGitHub(address)
		score := map[string]int{"upstream": 3, "origin": 2}[name]
		if slug != nil && max(score, 1) > rank {
			best, rank = slug, max(score, 1)
		}
	}
	return best, nil
}

var (
	scpAddress = regexp.MustCompile(`^(?:[^@/]+@)?([^:/]+):([^/].*)$`)
	slugPart   = regexp.MustCompile(`^[A-Za-z0-9._-]+$`)
)

func parseGitHub(address string) *Slug {
	var host, path string
	if m := scpAddress.FindStringSubmatch(address); m != nil && !strings.Contains(address, "://") {
		host, path = m[1], m[2]
	} else if u, err := url.Parse(address); err == nil {
		host, path = u.Hostname(), strings.TrimPrefix(u.Path, "/")
	}
	switch strings.ToLower(host) {
	case "github.com", "www.github.com", "ssh.github.com":
	default:
		return nil
	}
	parts := strings.Split(strings.TrimSuffix(strings.TrimSuffix(path, "/"), ".git"), "/")
	if len(parts) != 2 || !slugPart.MatchString(parts[0]) || !slugPart.MatchString(parts[1]) || strings.Trim(parts[1], ".") == "" {
		return nil
	}
	return &Slug{Owner: parts[0], Name: parts[1]}
}
