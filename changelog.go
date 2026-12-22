package main

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

//go:embed CHANGELOG.md
var changelog string

// Changes is what one version of Slipstream brought.
type Changes struct {
	Version string        `json:"version"`
	Date    string        `json:"date"` // such as 2026-12-22, or empty before it is released
	Groups  []ChangeGroup `json:"groups"`
}

// ChangeGroup is what was added, changed or fixed.
type ChangeGroup struct {
	Name  string   `json:"name"`
	Notes []string `json:"notes"`
}

// Changes lists what each version brought, newest first, up to the one that is running.
func (s *AboutService) Changes() []Changes {
	out := []Changes{}
	for _, c := range readChangelog(changelog) {
		if !newerThan(c.Version, appVersion()) {
			out = append(out, c)
		}
	}
	return out
}

// Coming is what the versions after this one bring, when an update has been found.
func (s *UpdateService) Coming(ctx context.Context) ([]Changes, error) {
	version := s.State().Version
	if !newerThan(version, appVersion()) {
		return []Changes{}, nil
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	response, err := fetch(ctx, fmt.Sprintf(updateNotes, version))
	if err != nil {
		return nil, err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("GitHub answered %s", response.Status)
	}
	text, err := io.ReadAll(io.LimitReader(response.Body, 1<<20))
	if err != nil {
		return nil, err
	}
	var out []Changes
	for _, c := range readChangelog(string(text)) {
		if newerThan(c.Version, appVersion()) && !newerThan(c.Version, version) {
			out = append(out, c)
		}
	}
	if len(out) == 0 {
		return nil, errors.New("the changelog says nothing about " + version)
	}
	return out, nil
}

func readChangelog(text string) (out []Changes) {
	for line := range strings.Lines(text) {
		line = strings.TrimSpace(line)
		if heading, ok := strings.CutPrefix(line, "## "); ok {
			version, rest, _ := strings.Cut(heading, " ")
			date, _ := strings.CutPrefix(rest, "- ")
			if _, err := time.Parse(time.DateOnly, date); err != nil {
				date = ""
			}
			out = append(out, Changes{Version: version, Date: date, Groups: []ChangeGroup{}})
			continue
		}
		if len(out) == 0 {
			continue
		}
		groups := &out[len(out)-1].Groups
		if name, ok := strings.CutPrefix(line, "### "); ok {
			*groups = append(*groups, ChangeGroup{Name: name, Notes: []string{}})
		} else if note, ok := strings.CutPrefix(line, "- "); ok && len(*groups) > 0 {
			last := &(*groups)[len(*groups)-1]
			last.Notes = append(last.Notes, note)
		}
	}
	return out
}
