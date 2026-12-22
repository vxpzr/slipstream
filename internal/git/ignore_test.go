package git

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func TestIgnore(t *testing.T) {
	r := newRepo(t)
	write := func(name, text string) {
		t.Helper()
		file := filepath.Join(r.Path, filepath.FromSlash(name))
		must(t, os.MkdirAll(filepath.Dir(file), 0o755))
		must(t, os.WriteFile(file, []byte(text), 0o644))
	}
	have := func() string {
		data, _ := os.ReadFile(filepath.Join(r.Path, ".gitignore"))
		return string(data)
	}
	see := func() string {
		s, err := r.Status(t.Context())
		must(t, err)
		var out []string
		for _, f := range s.Staged {
			out = append(out, "+"+f.Path+" "+f.Kind)
		}
		for _, f := range s.Unstaged {
			if f.Path != ".gitignore" {
				out = append(out, f.Path)
			}
		}
		slices.Sort(out)
		return strings.Join(out, ", ")
	}
	ignore := func(what string, paths ...string) *Ignored {
		t.Helper()
		done, err := r.Ignore(t.Context(), paths, what)
		must(t, err)
		return done
	}

	write("kept.txt", "1")
	must(t, r.Stage(t.Context(), []string{"kept.txt"}))
	_, err := r.Commit(t.Context(), "one", "")
	must(t, err)

	// A new file that is staged, and one with a name full of signs.
	write(".env", "A=1")
	write("odd [1]!.txt", "x")
	write("odd 1!.txt", "x")
	must(t, r.Stage(t.Context(), []string{".env"}))
	first := ignore("", ".env", "odd [1]!.txt")
	if have() != "/.env\n/odd \\[1]!.txt\n" || see() != "odd 1!.txt" {
		t.Errorf("%q, %s", have(), see())
	}
	if again := ignore("", ".env"); len(again.Lines) != 0 {
		t.Error("added twice", have())
	}
	must(t, r.UndoIgnore(t.Context(), *first))
	if have() != "" || see() != ".env, odd 1!.txt, odd [1]!.txt" {
		t.Errorf("undone: %q, %s", have(), see())
	}

	// The endings of the lines stay, even without one at the very end.
	write(".gitignore", "a\r\n\r\nb")
	write("logs/x/1.log", "x")
	write("logs/2.log", "x")
	write("3.log", "x")
	folder := ignore("folder", "logs/x/1.log", "logs/2.log")
	if have() != "a\r\n\r\nb\r\n/logs/x/\r\n/logs/\r\n" || strings.Contains(see(), "logs/") {
		t.Errorf("%q, %s", have(), see())
	}
	must(t, r.UndoIgnore(t.Context(), *folder))
	ignore("kind", "3.log")
	if have() != "a\r\n\r\nb\r\n*.log\r\n" || strings.Contains(see(), "log") {
		t.Errorf("%q, %s", have(), see())
	}

	// One that is in the history already.
	tracked := ignore("", "kept.txt")
	if !strings.Contains(see(), "+kept.txt deleted") {
		t.Error(see())
	}
	if _, err := os.Stat(filepath.Join(r.Path, "kept.txt")); err != nil {
		t.Error("deleted the file itself")
	}
	must(t, r.UndoIgnore(t.Context(), *tracked))
	if strings.Contains(see(), "kept.txt") {
		t.Error("not tracked again:", see())
	}

	write(".gitignore", "a\x00\n\x00")
	if _, err := r.Ignore(t.Context(), []string{".env"}, ""); err == nil {
		t.Error("changed a file that isn't text")
	}
	if _, err := r.Ignore(t.Context(), []string{".gitignore"}, ""); err == nil {
		t.Error("ignored .gitignore")
	}
}
