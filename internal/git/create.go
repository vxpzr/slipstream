package git

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// ignores are short starting points. They keep out what each kind of project makes for
// itself, and files that tend to hold secrets.
var ignores = map[string]string{
	"Node":   "node_modules/\ndist/\nbuild/\ncoverage/\n*.log\n",
	"Python": "__pycache__/\n*.py[cod]\n.venv/\nvenv/\ndist/\nbuild/\n*.egg-info/\n.pytest_cache/\n",
	"Go":     "/bin/\n*.exe\n*.test\n*.out\n",
	"Rust":   "/target/\n",
	"Java":   "target/\nbuild/\n.gradle/\n*.class\n",
	"C#":     "bin/\nobj/\n.vs/\n*.user\n",
	"C++":    "build/\nout/\n*.o\n*.obj\n*.exe\n",
	"Unity":  "/[Ll]ibrary/\n/[Tt]emp/\n/[Oo]bj/\n/[Bb]uild/\n/[Bb]uilds/\n/[Ll]ogs/\n/[Uu]ser[Ss]ettings/\n*.csproj\n*.sln\n",
	"Swift":  ".build/\nDerivedData/\nxcuserdata/\n",
}

const alwaysIgnored = "\n# Settings that may hold secrets\n.env\n.env.*\n!.env.example\n\n# Made by the system\n.DS_Store\nThumbs.db\n"

func IgnoreKinds() []string { return slices.Sorted(maps.Keys(ignores)) }

// Init makes a repository. A new one starts with a first commit of the files that were
// asked for. In a folder that already has files, nothing is committed or replaced.
func Init(ctx context.Context, dir string, readme bool, ignore string) error {
	if ignore != "" && ignores[ignore] == "" {
		return errors.New("There is no .gitignore for that.")
	}
	parent := filepath.Dir(dir)
	if info, err := os.Stat(parent); err != nil || !info.IsDir() {
		return fmt.Errorf("The folder %s does not exist.", parent)
	}
	entries, err := os.ReadDir(dir)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return fmt.Errorf("%s can't be used: it is not a folder.", dir)
	}
	isNew := err != nil
	in := dir
	if isNew {
		in = parent
	}
	if res, err := run(ctx, in, quickTimeout, "", "rev-parse", "--show-toplevel"); err == nil {
		root := strings.TrimSpace(res.out)
		if a, err := os.Stat(root); err == nil {
			if b, err := os.Stat(dir); err == nil && os.SameFile(a, b) {
				return errors.New("That folder is already a repository. Open it instead.")
			}
		}
		return fmt.Errorf("That is inside another repository, %s. Choose a place outside it.", root)
	} else if !strings.Contains(err.Error(), "not a git repository") {
		return err
	}
	branch := "main"
	if res, err := run(ctx, in, quickTimeout, "", "config", "init.defaultBranch"); err == nil && checkBranchName(strings.TrimSpace(res.out)) == nil {
		branch = strings.TrimSpace(res.out)
	}
	if isNew {
		if err := os.Mkdir(dir, 0o755); err != nil {
			return err
		}
	}
	if _, err := run(ctx, dir, quickTimeout, "", "init", "-q", "-b", branch); err != nil {
		if isNew {
			os.RemoveAll(filepath.Join(dir, ".git"))
			os.Remove(dir)
		}
		return err
	}

	files := map[string]string{}
	if readme {
		files["README.md"] = "# " + filepath.Base(dir) + "\n"
	}
	if ignore != "" {
		files[".gitignore"] = ignores[ignore] + alwaysIgnored
	}
	for name, text := range files {
		f, err := os.OpenFile(filepath.Join(dir, name), os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
		if errors.Is(err, fs.ErrExist) {
			continue // theirs is better
		}
		if err != nil {
			return err
		}
		_, err = f.WriteString(text)
		if err := errors.Join(err, f.Close()); err != nil {
			return err
		}
	}
	if len(entries) > 0 || len(files) == 0 {
		return nil
	}
	r, err := Open(ctx, dir)
	if err != nil {
		return err
	}
	if err := r.Stage(ctx, slices.Collect(maps.Keys(files))); err != nil {
		return err
	}
	// Git may not know who the user is yet. The files are ready to commit in that case.
	_, _ = r.Commit(ctx, "First commit", "")
	return nil
}

// SetHome makes a new repository on GitHub this one's remote.
func (r *Repo) SetHome(ctx context.Context, home Slug) error {
	address, err := home.AddressLike("")
	if err != nil {
		return err
	}
	return r.change(ctx, quickTimeout, "", "remote", "add", "origin", address)
}

// CanPublish says why a repository can't get a home on GitHub, if it can't.
func (r *Repo) CanPublish(ctx context.Context) error {
	names, err := r.remoteNames(ctx)
	if err == nil && len(names) > 0 {
		err = errors.New("This repository already has a remote.")
	}
	return err
}
