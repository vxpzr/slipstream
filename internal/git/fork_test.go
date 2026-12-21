package git

import (
	"strings"
	"testing"
)

func TestUseFork(t *testing.T) {
	r, base, fork := onGitHub(t)
	must(t, r.Fetch(ctx))
	gitIn(t, r.Path, "branch", "-q", "--set-upstream-to=origin/main")
	gitIn(t, r.Path, "config", "remote.origin.pushurl", "https://github.com/them/app.git")
	if from, err := r.ForkFrom(ctx); err != nil || *from != them {
		t.Fatalf("%v %v", from, err)
	}

	// A fork that isn't there leaves everything as it was.
	if r.UseFork(ctx, Slug{"nobody", "app"}) == nil {
		t.Fatal("used a missing fork")
	}
	if names, _ := r.remoteNames(ctx); strings.Join(names, " ") != "origin" {
		t.Fatalf("left %v", names)
	}
	if from, err := r.ForkFrom(ctx); err != nil || *from != them {
		t.Fatalf("%v %v", from, err)
	}

	must(t, r.UseFork(ctx, sam))
	if slug, err := r.GitHub(ctx); err != nil || *slug != them {
		t.Errorf("pull requests should still go to the original: %v %v", slug, err)
	}
	write(t, r, "mine", "1\n")
	commit(t, r, "mine", "mine")
	must(t, r.Push(ctx))
	log := func(dir string) string {
		res, err := run(ctx, dir, quickTimeout, "", "log", "--format=%s", "main")
		must(t, err)
		return res.out
	}
	if !strings.HasPrefix(log(fork), "mine") || strings.Contains(log(base), "mine") {
		t.Errorf("pushed to the wrong place: fork %q, original %q", log(fork), log(base))
	}
	if _, err := r.ForkFrom(ctx); err == nil {
		t.Error("offered to fork again")
	}

	// New work in the original can be merged, even though there is a local main.
	push(t, base, "main", "theirs.txt")
	must(t, r.Fetch(ctx))
	list, err := r.Branches(ctx)
	must(t, err)
	found := false
	for _, b := range list {
		found = found || (b.Name == "upstream/main" && b.Remote && b.Taken)
	}
	if !found {
		t.Fatalf("%+v", list)
	}
	o, err := r.Merge(ctx, "upstream/main", true)
	outcome(t, "done", o, err)
	if !has(r, "theirs.txt") {
		t.Error("the original's file did not arrive")
	}
}

func TestLinkUpstream(t *testing.T) {
	r, _, _ := onGitHub(t)
	gitIn(t, r.Path, "remote", "set-url", "origin", "git@github.com:sam/app.git")
	must(t, r.LinkUpstream(ctx, them))
	res, err := r.read(ctx, "config", "--get", "remote.upstream.url")
	if err != nil || strings.TrimSpace(res.out) != "git@github.com:them/app.git" {
		t.Errorf("%q %v", res.out, err)
	}
}

func TestGitHubSlug(t *testing.T) {
	for in, want := range map[string]*Slug{
		"them/app": &them, "https://github.com/them/app.git": &them, "git@github.com:them/app": &them,
		"https://gitlab.com/them/app": nil, "words": nil,
	} {
		if got := GitHubSlug(in); (got == nil) != (want == nil) || (got != nil && *got != *want) {
			t.Errorf("%q: %v", in, got)
		}
	}
	if _, err := (Slug{"-x", "app"}).AddressLike(""); err == nil {
		t.Error("accepted a bad owner")
	}
}
