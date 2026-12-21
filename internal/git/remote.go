package git

import (
	"context"
	"net/url"
	"regexp"
	"slices"
	"strings"
)

// Slug names a repository on GitHub.
type Slug struct {
	Owner string `json:"owner"`
	Name  string `json:"name"`
}

// slugOf is replaced in tests, where folders stand in for GitHub.
var slugOf = parseGitHub

type githubRemote struct {
	name, address string
	slug          Slug
}

// githubRemotes lists the remotes on GitHub, most likely home of pull requests first.
// In a fork that is "upstream", so it comes before "origin".
func (r *Repo) githubRemotes(ctx context.Context) ([]githubRemote, error) {
	res, err := r.read(ctx, "remote", "-v")
	if err != nil {
		return nil, err
	}
	var out []githubRemote
	for line := range strings.SplitSeq(res.out, "\n") {
		name, rest, _ := strings.Cut(strings.TrimSpace(line), "\t")
		// Partial clones add a note after "(fetch)".
		address, _, isFetch := strings.Cut(rest, " (fetch)")
		if slug := slugOf(address); isFetch && slug != nil {
			out = append(out, githubRemote{name, address, *slug})
		}
	}
	rank := map[string]int{"upstream": -2, "origin": -1}
	slices.SortStableFunc(out, func(a, b githubRemote) int { return rank[a.name] - rank[b.name] })
	return out, nil
}

// GitHub finds the repository's page on GitHub, or nil if it has none.
func (r *Repo) GitHub(ctx context.Context) (*Slug, error) {
	remotes, err := r.githubRemotes(ctx)
	if err != nil || len(remotes) == 0 {
		return nil, err
	}
	return &remotes[0].slug, nil
}

// Same reports whether both name one repository. GitHub ignores case.
func (s Slug) Same(other Slug) bool {
	return strings.EqualFold(s.Owner, other.Owner) && strings.EqualFold(s.Name, other.Name)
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
