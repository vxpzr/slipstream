package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
)

// People are shown this after every update, so a version without any must not go out.
func TestChangelog(t *testing.T) {
	list := (&AboutService{}).Changes()
	if len(list) == 0 || list[0].Version != appVersion() || len(list[0].Groups) == 0 {
		t.Fatalf("CHANGELOG.md says nothing about %s", appVersion())
	}
	lines := strings.Count(strings.ReplaceAll(changelog, "\r", ""), "\n- ")
	for _, c := range readChangelog(changelog) {
		if _, ok := versionParts(c.Version); !ok {
			t.Errorf("%q is not a version", c.Version)
		}
		if c.Date == "" && !newerThan(c.Version, appVersion()) {
			t.Errorf("%s has no date", c.Version)
		}
		for _, g := range c.Groups {
			if !slices.Contains([]string{"Added", "Changed", "Fixed", "Removed"}, g.Name) {
				t.Errorf("%s has a group called %q", c.Version, g.Name)
			}
			for _, n := range g.Notes {
				lines--
				if len(n) > 130 {
					t.Errorf("too long to read at a glance: %s", n)
				}
			}
		}
	}
	if lines != 0 {
		t.Errorf("%d notes went missing", lines)
	}
}

func TestComing(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v99.2.0" {
			http.NotFound(w, r)
			return
		}
		fmt.Fprint(w, "# Changelog\r\n\r\n## 99.3.0\r\n### Added\r\n- Later\r\n## 99.2.0 - 2030-01-02\r\n### Fixed\r\n- This\r\n## 99.1.0\r\n### Added\r\n- That\r\n## 0.0.1\r\n### Added\r\n- Old\r\n")
	}))
	defer srv.Close()
	before := updateNotes
	updateNotes = srv.URL + "/v%s"
	defer func() { updateNotes = before }()

	s := &UpdateService{state: UpdateState{Step: "ready", Version: "99.2.0"}}
	got, err := s.Coming(t.Context())
	if err != nil || fmt.Sprint(got) != "[{99.2.0 2030-01-02 [{Fixed [This]}]} {99.1.0  [{Added [That]}]}]" {
		t.Errorf("%v %v", got, err)
	}
	s.state.Version = "99.9.9"
	if _, err := s.Coming(t.Context()); err == nil {
		t.Error("made something up for a version without a changelog")
	}
	s.state.Version = ""
	if got, err := s.Coming(t.Context()); err != nil || len(got) != 0 {
		t.Errorf("%v %v", got, err)
	}
}
