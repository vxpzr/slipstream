package main

import (
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/vxpzr/slipstream/internal/git"
)

func TestFind(t *testing.T) {
	t.Setenv("SLIPSTREAM_CONFIG_DIR", t.TempDir())
	root := t.TempDir()
	first := NewRepoService("", func() bool { return true })
	for _, name := range []string{"app", "other"} {
		dir := filepath.Join(root, name)
		for _, args := range [][]string{{"init", "-q", dir}, {"-C", dir, "remote", "add", "origin", "https://github.com/them/" + name}} {
			if out, err := exec.Command("git", args...).CombinedOutput(); err != nil {
				t.Fatalf("%v: %s", err, out)
			}
		}
		if _, err := first.OpenRepo(t.Context(), dir); err != nil {
			t.Fatal(err)
		}
	}

	// After a restart nothing is open yet, only remembered.
	repos := NewRepoService("", func() bool { return true })
	before := repos.Recents()
	s := &PullService{repos: repos}
	got := s.Find(t.Context(), git.Slug{Owner: "Them", Name: "App"})
	if filepath.Base(got) != "app" {
		t.Fatalf("got %q", got)
	}
	if _, err := repos.repo(got); err != nil {
		t.Error("found, but not ready to use:", err)
	}
	if after := repos.Recents(); len(after) != 2 || after[0] != before[0] {
		t.Errorf("looking changed the order: %v", after)
	}
	if got := s.Find(t.Context(), git.Slug{Owner: "them", Name: "missing"}); got != "" {
		t.Errorf("found %q", got)
	}
}
