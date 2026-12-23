package app

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestNextTag(t *testing.T) {
	for _, c := range [][3]string{
		{"", "", "v0.1.0"}, {"", "# Log\n## [1.2.0] - 2026-01-01\n", "v1.2.0"}, {"v1.2.9", "", "v1.2.10"}, {"1.2.9", "## 1.3.0\n", "1.3.0"},
		{"v1.2.0", "## [Unreleased]\n## 1.2.0\n", "v1.2.1"}, {"v2.0.0", "## v1.9.0\n", "v2.0.1"}, {"nightly", "", ""},
	} {
		if got := nextTag(c[0], c[1]); got != c[2] {
			t.Errorf("after %q: %q, not %q", c[0], got, c[2])
		}
	}
}

func TestChangelogPart(t *testing.T) {
	const log = "# Log\r\n\r\n## [Unreleased]\r\n- Soon\r\n\r\n## v1.1.0 - today\r\n\r\n### Added\r\n- A\r\n\r\n## 1.0.0\r\n\r\n## Thanks\r\n- You\r\n"
	for tag, want := range map[string]string{"v1.1.0": "### Added\n- A\n", "1.1.0": "### Added\n- A\n", "v1.0.0": "- Soon\n", "v9": "- Soon\n"} {
		if got := changelogPart(log, tag); got != want {
			t.Errorf("%s: %q", tag, got)
		}
	}
	if got := changelogPart("# Log\n", "v1"); got != "" {
		t.Error(got)
	}
	if changelogPart(changelog, appVersion()) == "" {
		t.Error("Slipstream's own changelog can't be read")
	}
}

func TestReleaseStart(t *testing.T) {
	r := newAgentRig(t)
	s := &ReleaseService{repos: r.s.repos}
	path := s.repos.Recents()[0].Path
	if _, err := s.Start(t.Context(), path, ""); err == nil || !strings.Contains(err.Error(), "Push main first") {
		t.Error(err)
	}
	far := filepath.Join(t.TempDir(), "far.git")
	r.git("init", "-q", "--bare", far)
	r.git("remote", "add", "origin", far)
	r.git("tag", "v1.0.0")
	r.write("a.txt", "two\n")
	r.git("commit", "-qam", "Second")
	r.git("push", "-qu", "origin", "main")
	pushed := r.git("rev-parse", "HEAD")
	r.write("a.txt", "three\n")
	r.git("commit", "-qam", "Only here")
	got, err := s.Start(t.Context(), path, "v1.0.0")
	if err != nil || got.Tag != "v1.0.1" || got.Notes != "- Second\n" || got.Source.Commit != pushed || got.Source.Subject != "Second" || got.Source.Branch != "main" {
		t.Fatalf("%+v %+v %v", got, got.Source, err)
	}
	os.WriteFile(filepath.Join(r.dir, "CHANGELOG.md"), []byte("## 1.1.0\n- Better\n"), 0o644)
	r.git("add", ".")
	r.git("commit", "-qm", "Log")
	r.git("push", "-q")
	if got, err = s.Start(t.Context(), path, "v1.0.0"); err != nil || got.Tag != "v1.1.0" || got.Notes != "- Better\n" {
		t.Errorf("%+v %v", got, err)
	}
	if notes, err := s.Notes(t.Context(), path, "v3", "gone"); err != nil || notes != "- Log\n- Only here\n- Second\n- First\n" {
		t.Errorf("%q %v", notes, err)
	}
}
