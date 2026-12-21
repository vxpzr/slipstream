package git

import "testing"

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
