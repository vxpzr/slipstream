package git

import (
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"slices"
	"strings"
)

// CheckoutPull switches to a pull request's branch, bringing it up to date, and
// returns the local branch's name. The owner and branch come from whoever opened
// the pull request, so they are checked before Git sees them. head is nil when
// the repository the branch came from has been deleted.
func (r *Repo) CheckoutPull(ctx context.Context, base Slug, number int, head *Slug, branch string) (string, error) {
	remotes, err := r.githubRemotes(ctx)
	if err != nil {
		return "", err
	}
	find := func(s Slug) *githubRemote {
		for i := range remotes {
			if remotes[i].slug.Same(s) {
				return &remotes[i]
			}
		}
		return nil
	}
	home := find(base)
	if home == nil || number < 1 {
		return "", errors.New("This repository has no remote for that pull request.")
	}

	if head == nil {
		// GitHub keeps the commits, but there is no branch left to follow.
		local, ref := fmt.Sprintf("pr-%d", number), fmt.Sprintf("refs/slipstream/pull/%d", number)
		if err := r.change(ctx, slowTimeout, "", "fetch", "--no-tags", home.name, fmt.Sprintf("+refs/pull/%d/head:%s", number, ref)); err != nil {
			return "", err
		}
		if r.exists(ctx, "refs/heads/"+local) {
			return local, r.switchAndForward(ctx, local, ref)
		}
		return local, r.change(ctx, slowTimeout, "", "switch", "--no-track", "-c", local, ref)
	}

	if err := r.checkRefName(ctx, branch); err != nil {
		return "", err
	}
	from := find(*head)
	if from == nil {
		if from, err = r.addFork(ctx, home, *head, branch); err != nil {
			return "", err
		}
	} else if err := r.follow(ctx, from.name, branch); err != nil {
		return "", err
	}
	tracking := "refs/remotes/" + from.name + "/" + branch
	if !r.exists(ctx, tracking) {
		return "", errors.New("The branch could not be found on GitHub.")
	}

	// The same name may already be taken, for example by a fork's own "main".
	for _, local := range []string{branch, head.Owner + "-" + branch} {
		if !r.exists(ctx, "refs/heads/"+local) {
			return local, r.change(ctx, slowTimeout, "", "switch", "-c", local, "--track", tracking)
		}
		res, err := r.read(ctx, "for-each-ref", "--format=%(upstream)", "refs/heads/"+local)
		if err != nil {
			return "", err
		}
		if strings.TrimSpace(res.out) == tracking {
			return local, r.switchAndForward(ctx, local, tracking)
		}
	}
	return "", fmt.Errorf("You already have other branches named %s and %s-%s.", branch, head.Owner, branch)
}

// addFork adds someone's fork as a remote that follows only the branch in question.
func (r *Repo) addFork(ctx context.Context, home *githubRemote, fork Slug, branch string) (*githubRemote, error) {
	if !slugPart.MatchString(fork.Owner) || !slugPart.MatchString(fork.Name) || strings.HasPrefix(fork.Owner, "-") {
		return nil, errors.New("That fork's name is not valid.")
	}
	// Connect the same way as the main repository, so the same sign-in works.
	address := "https://github.com/" + fork.Owner + "/" + fork.Name + ".git"
	if !strings.HasPrefix(home.address, "http") {
		address = "git@github.com:" + fork.Owner + "/" + fork.Name + ".git"
	}
	if err := r.change(ctx, quickTimeout, "", "remote", "add", "--no-tags", "-t", branch, fork.Owner, address); err != nil {
		return nil, err
	}
	if err := r.change(ctx, slowTimeout, "", "fetch", fork.Owner); err != nil {
		_ = r.change(ctx, quickTimeout, "", "remote", "remove", fork.Owner)
		return nil, err
	}
	return &githubRemote{fork.Owner, address, fork}, nil
}

// follow fetches one branch, first making sure the remote is set up to track it.
func (r *Repo) follow(ctx context.Context, remote, branch string) error {
	res, err := r.read(ctx, "config", "--get-all", "remote."+remote+".fetch")
	if err != nil {
		return err
	}
	one := "+refs/heads/" + branch + ":refs/remotes/" + remote + "/" + branch
	specs := strings.Fields(res.out)
	if !slices.Contains(specs, one) && !slices.Contains(specs, "+refs/heads/*:refs/remotes/"+remote+"/*") {
		if err := r.change(ctx, quickTimeout, "", "remote", "set-branches", "--add", remote, branch); err != nil {
			return err
		}
	}
	return r.change(ctx, slowTimeout, "", "fetch", remote, one)
}

// switchAndForward leaves the branch as it is if the user has commits of their own on it.
func (r *Repo) switchAndForward(ctx context.Context, local, to string) error {
	if err := r.change(ctx, slowTimeout, "", "switch", "--no-guess", local); err != nil {
		return err
	}
	if _, err := r.read(ctx, "merge-base", "--is-ancestor", "HEAD", to); err != nil {
		return nil
	}
	return r.change(ctx, slowTimeout, "", "merge", "--ff-only", to)
}

func (r *Repo) exists(ctx context.Context, ref string) bool {
	_, err := r.read(ctx, "show-ref", "--verify", "--quiet", ref)
	return err == nil
}

func (r *Repo) checkRefName(ctx context.Context, branch string) error {
	if err := checkBranchName(branch); err != nil {
		return err
	}
	if _, err := r.read(ctx, "check-ref-format", "refs/heads/"+branch); err != nil {
		return fmt.Errorf("%q is not a valid branch name", branch)
	}
	return nil
}

// PullSource describes the current branch as the start of a pull request.
type PullSource struct {
	Branch     string   `json:"branch"`
	Head       Slug     `json:"head"`       // the repository the branch is, or will be, pushed to
	HeadBranch string   `json:"headBranch"` // its name there
	Remote     string   `json:"remote"`     // the remote that the pull request goes to
	Bases      []string `json:"bases"`      // branches there, newest first
	Template   string   `json:"template"`
}

func (r *Repo) PullSource(ctx context.Context, base Slug) (*PullSource, error) {
	s, err := r.Status(ctx)
	if err != nil {
		return nil, err
	}
	if s.Branch == "" || s.Head == "" {
		return nil, errors.New("Switch to a branch with commits first.")
	}
	remotes, err := r.githubRemotes(ctx)
	if err != nil {
		return nil, err
	}
	pushTo, headBranch := "", s.Branch
	for _, m := range remotes {
		if name, ok := strings.CutPrefix(s.Upstream, m.name+"/"); ok {
			pushTo, headBranch = m.name, name
		}
	}
	if s.Upstream == "" {
		if pushTo, err = r.publishRemote(ctx); err != nil {
			return nil, err
		}
	}
	out := &PullSource{Branch: s.Branch, HeadBranch: headBranch, Bases: []string{}, Template: r.pullTemplate()}
	for _, m := range remotes {
		if m.slug.Same(base) && out.Remote == "" {
			out.Remote = m.name
		}
		if m.name == pushTo {
			out.Head = m.slug
		}
	}
	if out.Remote == "" || out.Head.Owner == "" {
		return nil, errors.New("This branch isn't pushed to GitHub, so it can't become a pull request.")
	}
	res, err := r.read(ctx, "for-each-ref", "--sort=-committerdate", "--format=%(refname:lstrip=3)", "refs/remotes/"+out.Remote)
	if err != nil {
		return nil, err
	}
	for _, name := range strings.Fields(res.out) {
		if name != "HEAD" {
			out.Bases = append(out.Bases, name)
		}
	}
	return out, nil
}

// CommitsSince lists commits on the current branch that a remote's branch lacks.
func (r *Repo) CommitsSince(ctx context.Context, remote, base string) ([]Commit, error) {
	ref := "refs/remotes/" + remote + "/" + base
	if !r.exists(ctx, ref) {
		return nil, fmt.Errorf("%s has not been fetched yet. Fetch, then try again.", base)
	}
	return r.log(ctx, 0, 250, ref+"..HEAD")
}

// pullTemplate reads the project's starting text for descriptions, if it has one.
func (r *Repo) pullTemplate() string {
	// A Root refuses links that lead outside the repository, which could otherwise
	// put a private file into a public description.
	root, err := os.OpenRoot(r.Path)
	if err != nil {
		return ""
	}
	defer root.Close()
	for _, dir := range []string{".github/", "", "docs/"} {
		for _, name := range []string{"pull_request_template.md", "PULL_REQUEST_TEMPLATE.md"} {
			f, err := root.Open(dir + name)
			if err != nil {
				continue
			}
			text, err := io.ReadAll(io.LimitReader(f, 64<<10))
			f.Close()
			if err == nil {
				return strings.ReplaceAll(string(text), "\r\n", "\n")
			}
		}
	}
	return ""
}
