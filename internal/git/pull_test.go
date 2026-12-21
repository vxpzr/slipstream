package git

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// onGitHub makes a clone whose GitHub addresses lead to folders on this computer.
func onGitHub(t *testing.T) (r *Repo, base, fork string) {
	t.Helper()
	r = newRepo(t)
	write(t, r, "a.txt", "1\n")
	commit(t, r, "First", "a.txt")
	dir := t.TempDir()
	for _, owner := range []string{"them", "sam"} {
		gitIn(t, dir, "clone", "-q", "--bare", r.Path, filepath.Join(dir, owner, "app.git"))
	}
	for _, address := range []string{"https://github.com/", "git@github.com:"} {
		gitIn(t, r.Path, "config", "--add", "url."+filepath.ToSlash(dir)+"/.insteadOf", address)
	}
	gitIn(t, r.Path, "config", "protocol.file.allow", "always")
	gitIn(t, r.Path, "remote", "add", "origin", "https://github.com/them/app.git")
	return r, filepath.Join(dir, "them", "app.git"), filepath.Join(dir, "sam", "app.git")
}

// push adds a commit to a branch in a bare repository.
func push(t *testing.T, bare, branch, file string) {
	t.Helper()
	work := t.TempDir()
	gitIn(t, work, "clone", "-q", bare, "w")
	work = filepath.Join(work, "w")
	configure(t, work)
	if _, err := run(ctx, work, quickTimeout, "", "switch", "-q", branch); err != nil {
		gitIn(t, work, "switch", "-q", "-c", branch)
	}
	must(t, os.WriteFile(filepath.Join(work, file), []byte("x\n"), 0o644))
	gitIn(t, work, "add", file)
	gitIn(t, work, "commit", "-q", "-m", "Add "+file)
	gitIn(t, work, "push", "-q", "origin", "HEAD:refs/heads/"+branch)
}

func has(r *Repo, file string) bool {
	_, err := os.Stat(filepath.Join(r.Path, file))
	return err == nil
}

func init() {
	slugOf = func(address string) *Slug {
		parts := strings.Split(strings.TrimSuffix(filepath.ToSlash(address), ".git"), "/")
		if n := len(parts); n > 2 && strings.HasPrefix(filepath.ToSlash(address), filepath.ToSlash(os.TempDir())) {
			return &Slug{Owner: parts[n-2], Name: parts[n-1]}
		}
		return parseGitHub(address)
	}
}

var them, sam = Slug{"them", "app"}, Slug{"sam", "app"}

func TestCheckoutFromTheSameRepository(t *testing.T) {
	r, base, _ := onGitHub(t)
	push(t, base, "fix", "one.txt")
	name, err := r.CheckoutPull(ctx, them, 1, &Slug{"Them", "app"}, "fix")
	must(t, err)
	if s := status(t, r); name != "fix" || s.Branch != "fix" || s.Upstream != "origin/fix" || !has(r, "one.txt") {
		t.Fatalf("%q %+v", name, s)
	}
	// Coming back later picks up new commits, but never disturbs the user's own.
	push(t, base, "fix", "two.txt")
	gitIn(t, r.Path, "switch", "-q", "main")
	_, err = r.CheckoutPull(ctx, them, 1, &them, "fix")
	must(t, err)
	if !has(r, "two.txt") {
		t.Fatal("not brought up to date")
	}
	write(t, r, "mine.txt", "x")
	mine := commit(t, r, "Mine", "mine.txt")
	push(t, base, "fix", "three.txt")
	_, err = r.CheckoutPull(ctx, them, 1, &them, "fix")
	must(t, err)
	if s := status(t, r); s.Head != mine || s.Ahead != 1 || s.Behind != 1 {
		t.Fatalf("%+v", s)
	}
}

func TestCheckoutFromAFork(t *testing.T) {
	r, _, fork := onGitHub(t)
	push(t, fork, "main", "fork.txt") // the same name as the user's own branch
	push(t, fork, "other", "other.txt")
	name, err := r.CheckoutPull(ctx, them, 2, &sam, "main")
	must(t, err)
	if s := status(t, r); name != "sam-main" || s.Upstream != "sam/main" || !has(r, "fork.txt") {
		t.Fatalf("%q %+v", name, s)
	}
	name, err = r.CheckoutPull(ctx, them, 3, &sam, "other") // now the remote already exists
	must(t, err)
	if s := status(t, r); name != "other" || s.Upstream != "sam/other" {
		t.Fatalf("%q %+v", name, s)
	}
	if s, _ := r.GitHub(ctx); s == nil || !s.Same(them) {
		t.Fatalf("pull requests moved to %v", s)
	}
}

func TestCheckoutAfterTheForkIsDeleted(t *testing.T) {
	r, base, _ := onGitHub(t)
	push(t, base, "gone", "gone.txt")
	gitIn(t, base, "update-ref", "refs/pull/7/head", "refs/heads/gone")
	for range 2 {
		name, err := r.CheckoutPull(ctx, them, 7, nil, "gone")
		must(t, err)
		if name != "pr-7" || !has(r, "gone.txt") {
			t.Fatal(name)
		}
	}
}

func TestCheckoutRefusals(t *testing.T) {
	r, _, _ := onGitHub(t)
	for name, err := range map[string]error{
		"option as branch": second(r.CheckoutPull(ctx, them, 1, &them, "--upload-pack=x")),
		"bad ref":          second(r.CheckoutPull(ctx, them, 1, &them, "a..b:c")),
		"option as owner":  second(r.CheckoutPull(ctx, them, 1, &Slug{"--x", "app"}, "fix")),
		"missing branch":   second(r.CheckoutPull(ctx, them, 1, &them, "nope")),
		"missing fork":     second(r.CheckoutPull(ctx, them, 1, &Slug{"nobody", "app"}, "fix")),
		"other repository": second(r.CheckoutPull(ctx, Slug{"x", "y"}, 1, &them, "fix")),
	} {
		if err == nil {
			t.Errorf("%s was accepted", name)
		}
	}
	if res, _ := r.read(ctx, "remote"); strings.TrimSpace(res.out) != "origin" {
		t.Errorf("left remotes behind: %s", res.out)
	}
	if s := status(t, r); s.Branch != "main" {
		t.Errorf("moved to %s", s.Branch)
	}
}

func second(_ string, err error) error { return err }

func TestPullSource(t *testing.T) {
	r, _, _ := onGitHub(t)
	must(t, r.Fetch(ctx))
	write(t, r, ".github/pull_request_template.md", "## What\r\n")
	must(t, r.CreateBranch(ctx, "new"))
	commit(t, r, "Add template", ".github/pull_request_template.md")
	s, err := r.PullSource(ctx, them)
	must(t, err)
	if s.Branch != "new" || s.HeadBranch != "new" || s.Head != them || s.Remote != "origin" || s.Template != "## What\n" || strings.Join(s.Bases, " ") != "main" {
		t.Fatalf("%+v", s)
	}
	c, err := r.CommitsSince(ctx, "origin", "main")
	if err != nil || len(c) != 1 || c[0].Subject != "Add template" {
		t.Fatalf("%v %v", c, err)
	}
	// From a fork: published to origin, aimed at upstream.
	gitIn(t, r.Path, "remote", "rename", "origin", "upstream")
	gitIn(t, r.Path, "remote", "add", "origin", "https://github.com/sam/app.git")
	if s, err = r.PullSource(ctx, them); err != nil || s.Head != sam || s.Remote != "upstream" {
		t.Fatalf("%+v %v", s, err)
	}
}
