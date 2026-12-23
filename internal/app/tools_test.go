package app

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"

	"github.com/vxpzr/slipstream/internal/build"
)

func TestToolsAreKnown(t *testing.T) {
	for _, id := range build.Tools {
		if !slices.ContainsFunc(knownTools, func(k knownTool) bool { return k.id == id }) {
			t.Errorf("a release file can need %s, but nothing can install it", id)
		}
	}
	// The one that is installed has to fit the one that Slipstream itself is made with.
	_, version, _ := strings.Cut(wailsPackage, "@")
	if !strings.Contains(string(rootFile("go.mod")), "github.com/wailsapp/wails/v3 "+version+"\n") {
		t.Error("go.mod has another version of Wails than", version)
	}
	if missingTools([]string{"go"}) == nil || len(missingTools([]string{"go"})) != 0 {
		t.Error("it doesn't find the Go that runs this")
	}
	for in, want := range map[string]string{"": "", "Go": "Go", "Go,Wails": "Go and Wails", "Go,Node.js,Wails": "Go, Node.js and Wails"} {
		if got := listOf(strings.FieldsFunc(in, func(c rune) bool { return c == ',' })); got != want {
			t.Error(got)
		}
	}
}

func TestToolsList(t *testing.T) {
	s := &FixService{}
	for _, tool := range s.Tools(t.Context()) {
		if (tool.ID == "go" || tool.ID == "git") && (!tool.Found || tool.Version == "") {
			t.Errorf("%+v", tool)
		}
		if s.Tool(tool.ID) == nil {
			t.Error("no way to install", tool.ID)
		}
	}
	if s.Tool("format-disk") != nil || !s.Fixed(t.Context(), "tool-go") {
		t.Error("it mixes up tools")
	}
	if _, err := s.Run(t.Context(), "tool-format-disk", "", ""); err == nil {
		t.Error("ran something unknown")
	}
}

func TestToolFix(t *testing.T) {
	yes, no := func(string) bool { return true }, func(string) bool { return false }
	for _, c := range []struct {
		goos, id string
		has      func(string) bool
		run      bool
		command  string
	}{
		{"windows", "nsis", yes, true, "winget install --id NSIS.NSIS --exact"},
		{"windows", "go", no, false, ""},
		{"windows", "wails", no, true, "go install " + wailsPackage},
		{"darwin", "node", no, true, ""},
		{"darwin", "wails", no, true, "go install " + wailsPackage},
		{"linux", "go", no, false, ""},
	} {
		known := knownTools[slices.IndexFunc(knownTools, func(k knownTool) bool { return k.id == c.id })]
		f := toolFix(c.goos, known, c.has)
		if f.Run != c.run || !strings.HasPrefix(f.Command, c.command) || (f.Command == "") != (c.command == "") || f.Note == "" || !strings.HasPrefix(f.Link, "https://") {
			t.Errorf("%s %s: %+v", c.goos, c.id, f)
		}
	}
}

func TestAppleInstaller(t *testing.T) {
	sum := sha256.Sum256([]byte("a package"))
	good := hex.EncodeToString(sum[:])
	given := good
	goFile := "go1.27.5.darwin-" + runtime.GOARCH + ".pkg"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/dl/":
			fmt.Fprintf(w, `[{"version":"go1.28rc1","stable":false,"files":[{"filename":"go1.28.darwin-%[1]s.pkg","os":"darwin","arch":"%[1]s","kind":"installer","sha256":"x"}]},
				{"version":"go1.27.5","stable":true,"files":[{"filename":"other.pkg","os":"darwin","arch":"none","kind":"installer"},{"filename":"%[2]s","os":"darwin","arch":"%[1]s","kind":"installer","sha256":"%[3]s"}]}]`, runtime.GOARCH, goFile, given)
		case "/node/index.json":
			fmt.Fprint(w, `[{"version":"v27.0.0","lts":false},{"version":"v26.15.1","lts":"Name"},{"version":"v24.1.0","lts":"Older"}]`)
		case "/node/v26.15.1/SHASUMS256.txt":
			fmt.Fprintf(w, "aaaa  node-v26.15.1.tar.gz\n%s  node-v26.15.1.pkg\n", given)
		case "/dl/" + goFile, "/node/v26.15.1/node-v26.15.1.pkg":
			fmt.Fprint(w, "a package")
		default:
			w.WriteHeader(404)
		}
	}))
	defer server.Close()
	wasGo, wasNode := goDownloads, nodeDownloads
	defer func() { goDownloads, nodeDownloads = wasGo, wasNode }()
	goDownloads, nodeDownloads = server.URL+"/dl/", server.URL+"/node/"
	for id, name := range map[string]string{"go": goFile, "node": "node-v26.15.1.pkg"} {
		given = good
		file, err := appleInstaller(t.Context(), id)
		if err != nil || filepath.Base(file) != name {
			t.Fatal(file, err)
		}
		if data, _ := os.ReadFile(file); string(data) != "a package" {
			t.Error(string(data))
		}
		os.RemoveAll(filepath.Dir(file))
		given = strings.Repeat("0", 64)
		if _, err := appleInstaller(t.Context(), id); err == nil || !strings.Contains(err.Error(), "damaged") {
			t.Error("took one that was changed on the way:", err)
		}
	}
}

// A release file that needs what isn't there stops before anything runs, here and for others.
func TestBuildNeedsTools(t *testing.T) {
	was := knownTools
	defer func() { knownTools = was }()
	knownTools = slices.Clone(was)
	for i := range knownTools {
		if knownTools[i].id == "wails" {
			knownTools[i].program = "slipstream-has-no-such-program"
		}
	}
	f := newFarRig(t, "echo x")
	f.b().here = "windows"
	data := `{"windows":{"needs":["go","wails"],"build":["echo x"],"files":{"a":"a"}},"mac":{"needs":["go","wails"],"build":["echo x"],"files":{"a":"a"}}}`
	f.write(".slipstream/release.json", data)
	f.git("add", ".slipstream")
	f.git("commit", "-qm", "Needs")
	f.git("push", "-q", "web", "HEAD:refs/heads/main")
	f.release()
	plan := f.plan()
	if len(plan.Systems) != 2 || !slices.Equal(plan.Systems[0].Lacks, []string{"Wails"}) || len(plan.Systems[1].Lacks) != 0 {
		t.Errorf("%+v", plan)
	}
	if err := f.b().Build(f.Context(), f.path, f.repo, 3, "windows", plan.Key); err == nil || !strings.Contains(err.Error(), "needs Wails first") {
		t.Error(err)
	}
	f.start()
	if state := f.ends("failed"); !strings.Contains(state.Error, "That computer needs Wails first") {
		t.Error(state.Error)
	}
	if g := f.guest(func(g GuestState) bool { return g.State == "failed" }); !slices.Equal(g.Lacks, []string{"Wails"}) || g.Asking {
		t.Errorf("%+v", g)
	}
}

// Without Apple's tools, a Mac's git opens a window whenever it runs.
func TestAppleGitIsLeftAlone(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("needs a shell script")
	}
	dir := t.TempDir()
	script := func(name, text string) string {
		file := filepath.Join(dir, name)
		if err := os.WriteFile(file, []byte("#!/bin/sh\n"+text+"\n"), 0o700); err != nil {
			t.Fatal(err)
		}
		return file
	}
	ran := filepath.Join(dir, "ran")
	wasGit, wasSelect := appleGit, xcodeSelect
	t.Cleanup(func() { appleGit, xcodeSelect = wasGit, wasSelect; build.ForgetPath() })
	appleGit = script("git", "touch '"+ran+"'; echo git version 2.50.1")
	t.Setenv("SHELL", "")
	t.Setenv("PATH", dir+":"+os.Getenv("PATH"))
	build.ForgetPath()

	xcodeSelect = script("select", "exit 2")
	if got := toolByID("git").look(t.Context()); got.Found || exists(ran) {
		t.Errorf("%+v, and it ran: %v", got, exists(ran))
	}
	xcodeSelect = script("select", "exit 0")
	if got := toolByID("git").look(t.Context()); !got.Found || got.Version != "2.50.1" {
		t.Errorf("%+v", got)
	}
}
