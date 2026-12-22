package git

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSearch(t *testing.T) {
	r := newRepo(t)
	write(t, r, "src/cart.go", "func total() int { return 1 }\n")
	first := commit(t, r, "Add the cart", "src/cart.go")
	must(t, r.CreateBranch(ctx, "side"))
	write(t, r, "odd[1].txt", "x\n")
	write(t, r, "tea.txt", "Café 100% open\n")
	side := commit(t, r, "Open the tea shop", "tea.txt", "odd[1].txt")
	must(t, r.SwitchBranch(ctx, "main", false))
	write(t, r, "src/cart.go", "func sum() int { return 1 }\n")
	last := commit(t, r, "Rename a thing", "src/cart.go")

	for _, c := range []struct {
		text string
		code bool
		want string
	}{
		{"cart the", false, "message " + first}, // words in any order
		{"CART.go", false, "file " + last + " file " + first},
		{`src\cart`, false, "file " + last + " file " + first},
		{"tea", false, "message " + side}, // on another branch
		{"odd[1]", false, "file " + side},
		{"nobody", false, ""},
		{first[:8], false, "id " + first},
		{"total(", true, "code " + last + " code " + first},
		{"TOTAL(", true, "code " + last + " code " + first},
		{"100% open", true, "code " + side},
		{"*", false, ""},
		{"  ", true, ""},
		{"--all", false, ""},
	} {
		found, err := r.Search(ctx, c.text, c.code)
		must(t, err)
		var got []string
		for _, h := range found.Hits {
			got = append(got, h.Why, h.Hash)
		}
		// Commits made in the same second can come in either order.
		for _, part := range strings.Fields(c.want) {
			if !strings.Contains(strings.Join(got, " "), part) {
				t.Errorf("%q: got %v, wanted %s", c.text, got, c.want)
			}
		}
		if len(got) != len(strings.Fields(c.want)) {
			t.Errorf("%q: got %v, wanted %s", c.text, got, c.want)
		}
	}
	found, err := r.Search(ctx, "Test", false)
	must(t, err)
	if len(found.Hits) != 3 || found.Hits[0].Why != "author" {
		t.Errorf("by author: %+v", found.Hits)
	}
	if _, err := r.Search(ctx, "a\nb", true); err == nil {
		t.Error("two lines were allowed")
	}
	for text, code := range map[string]bool{"sum()": true, "CART": false} {
		if path, err := r.FoundIn(ctx, last, text, code); err != nil || path != "src/cart.go" {
			t.Errorf("%s was found in %q %v", text, path, err)
		}
	}
}

func TestPicture(t *testing.T) {
	r := newRepo(t)
	read := func(path, blob, want string) {
		t.Helper()
		p, err := r.Picture(ctx, path, blob)
		if err != nil || string(p.Data) != want || p.Type != "image/png" || p.Size != len(want) {
			t.Errorf("got %+v %v, wanted %q", p, err, want)
		}
	}
	old, now := "\x89PNG\x00\xff\r\nold", "\x89PNG\x00\xfe\nnew"
	write(t, r, "a.png", old)
	file := File{Path: "a.png", Kind: "untracked"}
	d, err := r.Diff(ctx, file, false, "")
	must(t, err)
	if !d.Binary || d.OldBlob != "" || d.NewBlob == "" {
		t.Fatalf("%+v", d)
	}
	read("a.png", d.NewBlob, old)
	hash := commit(t, r, "Add", "a.png")
	write(t, r, "a.png", now)
	file.Kind = "modified"
	d, err = r.Diff(ctx, file, false, "")
	must(t, err)
	read("a.png", d.OldBlob, old)
	read("a.png", d.NewBlob, now)
	d, err = r.CommitDiff(ctx, hash, File{Path: "a.png", Kind: "added"})
	must(t, err)
	read("a.png", d.NewBlob, old)
	for _, c := range [][2]string{{"a.txt", d.NewBlob}, {"../a.png", strings.Repeat("1", 40)}, {"a.png", "HEAD"}} {
		if _, err := r.Picture(ctx, c[0], c[1]); err == nil {
			t.Errorf("%v was read", c)
		}
	}
}

// Git LFS keeps only a note in the repository.
func TestPictureInLFS(t *testing.T) {
	r := newRepo(t)
	if _, err := run(ctx, r.Path, quickTimeout, "", "lfs", "version"); err != nil {
		t.Skip("no Git LFS here")
	}
	gitIn(t, r.Path, "lfs", "install", "--local", "--force")
	write(t, r, ".gitattributes", "*.png filter=lfs diff=lfs merge=lfs -text\n")
	write(t, r, "a.png", "\x89PNG\x00old")
	hash := commit(t, r, "Add", "a.png", ".gitattributes")
	d, err := r.CommitDiff(ctx, hash, File{Path: "a.png", Kind: "added"})
	must(t, err)
	p, err := r.Picture(ctx, "a.png", d.NewBlob)
	must(t, err)
	if string(p.Data) != "\x89PNG\x00old" {
		t.Errorf("%q", p.Data)
	}
}

func TestInit(t *testing.T) {
	root := t.TempDir()
	t.Setenv("GIT_CONFIG_GLOBAL", filepath.Join(root, "config"))
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("EMAIL", "made@up.local") // Git would use this, as it uses a Mac's own name
	dir := filepath.Join(root, "shop")
	// Without a name to commit under, the files are left ready.
	must(t, Init(ctx, dir, true, "Go"))
	r, err := Open(ctx, dir)
	must(t, err)
	if s := status(t, r); s.Branch != "main" || s.Head != "" || len(s.Staged) != 2 {
		t.Errorf("%+v", s)
	}
	if _, err := r.Commit(ctx, "Mine", ""); err == nil || !strings.Contains(err.Error(), "Please tell me who you are") {
		t.Errorf("committed as someone made up: %v", err)
	}
	must(t, os.WriteFile(filepath.Join(root, "config"), []byte("[user]\nname = T\nemail = t@example.com\n[init]\ndefaultBranch = trunk\n[commit]\ngpgsign = false\n"), 0o644))
	next := filepath.Join(root, "next")
	must(t, Init(ctx, next, true, ""))
	r, err = Open(ctx, next)
	must(t, err)
	if s := status(t, r); s.Branch != "trunk" || s.Head == "" || len(s.Staged)+len(s.Unstaged) != 0 {
		t.Errorf("%+v", s)
	}

	old := filepath.Join(root, "old")
	must(t, os.Mkdir(old, 0o755))
	must(t, os.WriteFile(filepath.Join(old, "README.md"), []byte("mine"), 0o644))
	must(t, Init(ctx, old, true, "Node"))
	r, err = Open(ctx, old)
	must(t, err)
	if text, _ := r.readFile("README.md"); text != "mine" || status(t, r).Head != "" || len(status(t, r).Unstaged) != 2 {
		t.Errorf("%q %+v", text, status(t, r))
	}
	for path, want := range map[string]string{old: "already a repository", filepath.Join(old, "sub"): "inside another", filepath.Join(root, "no", "such"): "does not exist"} {
		if err := Init(ctx, path, false, ""); err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%s: %v", path, err)
		}
	}
	for _, kind := range IgnoreKinds() {
		if !strings.HasSuffix(ignores[kind], "\n") {
			t.Error(kind)
		}
	}
	must(t, r.CanPublish(ctx))
	must(t, r.SetHome(ctx, Slug{Owner: "me", Name: "old"}))
	if s, _ := r.GitHub(ctx); s == nil || s.Name != "old" || r.CanPublish(ctx) == nil {
		t.Errorf("%+v", s)
	}
}
