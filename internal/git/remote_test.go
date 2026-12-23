package git

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseGitHub(t *testing.T) {
	for address, want := range map[string]string{
		"https://github.com/cli/cli.git":       "cli/cli",
		"https://github.com/cli/cli":           "cli/cli",
		"https://user@github.com/a/b.c/":       "a/b.c",
		"git@github.com:cli/cli.git":           "cli/cli",
		"ssh://git@github.com/cli/cli.git":     "cli/cli",
		"ssh://git@ssh.github.com:443/a/b.git": "a/b",
		"https://gitlab.com/cli/cli.git":       "",
		"https://github.com.evil.example/a/b":  "",
		"https://github.com/a/..":              "",
		"https://github.com/a/b/c":             "",
		`C:\Users\me\code`:                     "",
		"../origin.git":                        "",
	} {
		got := ""
		if s := parseGitHub(address); s != nil {
			got = s.Owner + "/" + s.Name
		}
		if got != want {
			t.Errorf("%s: got %q, want %q", address, got, want)
		}
	}
}

func TestGitHubPrefersUpstream(t *testing.T) {
	r := newRepo(t)
	if s, err := r.GitHub(ctx); s != nil || err != nil {
		t.Fatalf("%v %v", s, err)
	}
	gitIn(t, r.Path, "remote", "add", "backup", "https://gitlab.com/x/y")
	gitIn(t, r.Path, "remote", "add", "origin", "git@github.com:me/fork.git")
	if s, _ := r.GitHub(ctx); s == nil || s.Owner != "me" {
		t.Fatalf("%v", s)
	}
	gitIn(t, r.Path, "remote", "add", "upstream", "https://github.com/them/project")
	if s, _ := r.GitHub(ctx); s == nil || s.Owner != "them" {
		t.Fatalf("%v", s)
	}
}

// What is built can read its own folder, and a clean test may send it somewhere.
func TestFreshCopyHasNoPassword(t *testing.T) {
	r := newRepo(t)
	write(t, r, "a.txt", "a")
	hash := commit(t, r, "One", "a.txt")
	gitIn(t, r.Path, "update-ref", "refs/remotes/origin/main", hash)
	gitIn(t, r.Path, "remote", "add", "origin", "https://github.com/o/r")
	for address, want := range map[string]string{
		"https://bob:pa55word@github.com/o/r.git": "https://github.com/o/r.git",
		"https://pa55word@github.com/o/r":         "https://github.com/o/r",
		"git@github.com:o/r.git":                  "git@github.com:o/r.git",
		"ssh://git@github.com/o/r":                "ssh://git@github.com/o/r",
		"ssh://git:pa55word@github.com/o/r":       "ssh://git@github.com/o/r",
	} {
		gitIn(t, r.Path, "remote", "set-url", "origin", address)
		dir := t.TempDir()
		must(t, r.FreshCopy(ctx, hash, Slug{Owner: "o", Name: "r"}, dir))
		got, err := run(ctx, dir, quickTimeout, "", "config", "remote.origin.url")
		must(t, err)
		if strings.TrimSpace(got.out) != want {
			t.Errorf("%s became %s", address, got.out)
		}
		must(t, filepath.WalkDir(dir, func(path string, d os.DirEntry, err error) error {
			if err != nil || d.IsDir() {
				return err
			}
			data, err := os.ReadFile(path)
			if strings.Contains(string(data), "pa55word") {
				t.Errorf("%s has the password", path)
			}
			return err
		}))
	}
}
