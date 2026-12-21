package git

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSwitchRefusesToOverwriteLocalChanges(t *testing.T) {
	r := newRepo(t)
	write(t, r, "f", "main\n")
	commit(t, r, "main", "f")
	must(t, r.CreateBranch(ctx, "side"))
	write(t, r, "f", "side\n")
	commit(t, r, "side", "f")
	write(t, r, "f", "unsaved work\n")
	if r.SwitchBranch(ctx, "main", false) == nil {
		t.Fatal("switched over local changes")
	}
	data, err := os.ReadFile(filepath.Join(r.Path, "f"))
	must(t, err)
	if s := status(t, r); s.Branch != "side" || string(data) != "unsaved work\n" {
		t.Fatalf("local work was touched: %q %+v", data, s)
	}
}
