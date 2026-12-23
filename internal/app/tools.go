package app

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/vxpzr/slipstream/internal/build"
	"github.com/vxpzr/slipstream/internal/git"
)

// Tool is a program that Slipstream or a build needs, and can be asked to install.
type Tool struct {
	ID      string `json:"id"`
	Name    string `json:"name"`
	About   string `json:"about"`
	Found   bool   `json:"found"`
	Version string `json:"version"`
	Label   string `json:"label"` // on the button that gets it
	After   string `json:"after"` // the name of another one that has to be there first
}

// knownTool is how to find and install one. All of it is written here: a repository can say
// that it needs a tool, but never where that comes from.
type knownTool struct {
	id, name, about string
	program         string
	version         string // what makes the program say its version
	winget          string
	page            string
	only            string // the one system it is for
}

const wailsPackage = "github.com/wailsapp/wails/v3/cmd/wails3@v3.1.0"

// The order is the one to install them in: Wails is made with Go.
var knownTools = []knownTool{
	{id: "git", name: "Git", about: "Slipstream uses it for everything it does with your repositories.", program: "git", version: "--version", winget: "Git.Git", page: "https://git-scm.com/downloads"},
	{id: "go", name: "Go", about: "Builds apps written in Go.", program: "go", version: "version", winget: "GoLang.Go", page: "https://go.dev/dl/"},
	{id: "node", name: "Node.js", about: "Builds web pages, and apps that use them.", program: "node", version: "--version", winget: "OpenJS.NodeJS.LTS", page: "https://nodejs.org/en/download"},
	{id: "wails", name: "Wails", about: "Makes desktop apps from Go and web pages.", program: "wails3", version: "version", page: "https://v3.wails.io/getting-started/installation/"},
	{id: "nsis", name: "NSIS", about: "Makes installers for Windows.", program: "makensis", version: "/VERSION", winget: "NSIS.NSIS", page: "https://nsis.sourceforge.io/Download", only: "windows"},
}

func toolByID(id string) *knownTool {
	for i, t := range knownTools {
		if t.id == id && (t.only == "" || t.only == runtime.GOOS) {
			return &knownTools[i]
		}
	}
	return nil
}

// buildPath is where builds look for their programs.
func buildPath() string {
	if path := build.Path(); path != "" {
		return path
	}
	return os.Getenv("PATH")
}

// find is where a tool is, or nothing. It looks where builds do.
func (t knownTool) find() string {
	for _, dir := range filepath.SplitList(buildPath()) {
		if !filepath.IsAbs(dir) { // it would depend on the folder that this runs in
			continue
		}
		if file, err := exec.LookPath(filepath.Join(dir, t.program)); err == nil {
			return file
		}
	}
	return ""
}

// refreshTools notices what was installed since Slipstream opened.
func refreshTools() {
	findTools()
	build.ForgetPath()
}

// Tests change these.
var appleGit, xcodeSelect = "/usr/bin/git", "/usr/bin/xcode-select"

var versionNumber = regexp.MustCompile(`\d+\.\d+(\.\d+)*`)

func (t knownTool) look(ctx context.Context) Tool {
	out := Tool{ID: t.id, Name: t.name, About: t.about, Label: "Install"}
	file := t.find()
	if file == "" {
		return out
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	// A Mac always has this git, but without Apple's tools it opens a window that offers them.
	// This looks every time somebody comes back to Slipstream, so it must not.
	if file == appleGit && exec.CommandContext(ctx, xcodeSelect, "-p").Run() != nil {
		return out
	}
	cmd := exec.CommandContext(ctx, file, t.version)
	cmd.Dir, cmd.Env, cmd.WaitDelay = os.TempDir(), append(os.Environ(), "PATH="+buildPath()), time.Second
	git.HideWindow(cmd)
	said, err := cmd.CombinedOutput()
	// Apple's git also doesn't work until somebody accepts the licence of Xcode.
	if out.Found = t.id != "git" || err == nil; out.Found {
		out.Version = versionNumber.FindString(string(said))
	}
	return out
}

// Tools lists what Slipstream can install, and what of it is there.
func (s *FixService) Tools(ctx context.Context) []Tool {
	refreshTools()
	var known []knownTool
	for _, t := range knownTools {
		if toolByID(t.id) != nil {
			known = append(known, t)
		}
	}
	out := make([]Tool, len(known))
	var all sync.WaitGroup
	for i, t := range known {
		all.Go(func() { out[i] = t.look(ctx) })
	}
	all.Wait()
	at := func(id string) int { return slices.IndexFunc(out, func(t Tool) bool { return t.ID == id }) }
	if !out[at("go")].Found && !out[at("wails")].Found {
		out[at("wails")].After = "Go"
	}
	if state := build.Sandbox(); state != build.SandboxMissing {
		out = append(out, Tool{ID: "sandbox", Name: "Windows Sandbox", About: "Tests a release in a clean Windows, which forgets everything afterwards.", Found: state == build.SandboxReady, Label: "Turn it on"})
	}
	return out
}

// missingTools gives the names of the ones that aren't here.
func missingTools(needs []string) []string {
	missing := func() []string {
		out := []string{}
		for _, id := range needs {
			if t := toolByID(id); t != nil && t.find() == "" {
				out = append(out, t.name)
			}
		}
		return out
	}
	out := missing()
	if len(out) > 0 { // it may have been installed a moment ago
		findTools()
		out = missing()
	}
	return out
}

// listOf puts names into a sentence.
func listOf(names []string) string {
	if len(names) < 2 {
		return strings.Join(names, "")
	}
	return strings.Join(names[:len(names)-1], ", ") + " and " + names[len(names)-1]
}

// Tool is how to install one, or nothing if Slipstream doesn't know it.
func (s *FixService) Tool(id string) *Fix {
	if id == "sandbox" {
		return s.Sandbox()
	}
	t := toolByID(id)
	if t == nil {
		return nil
	}
	if id == "git" && runtime.GOOS == "darwin" {
		return fixFor(runtime.GOOS, "Git was not found", hasProgram)
	}
	return toolFix(runtime.GOOS, *t, hasProgram)
}

func toolFix(goos string, t knownTool, has func(string) bool) *Fix {
	f := &Fix{ID: "tool-" + t.id, Title: "Install " + t.name, Text: t.about, Shell: shellName(goos), Run: true, Label: "Install it for me", Link: t.page, Page: "Download it yourself"}
	switch {
	case t.id == "wails":
		f.Command = "go install " + wailsPackage
		f.Note = "Go downloads Wails and builds it, which can take a few minutes."
		f.Page = "About Wails"
	case goos == "windows" && has("winget"):
		f.Command = wingetCommand(t.winget)
		f.Note = "This downloads " + t.name + " with Microsoft's winget and accepts their terms. Windows may ask for permission."
	case goos == "darwin" && (t.id == "go" || t.id == "node"):
		f.Note = "This downloads " + t.name + " from its own website and checks that it arrived whole. Then Apple's installer opens and does the rest."
		f.Label = "Download and open it"
	default:
		f.Run, f.Note, f.Page = false, "Download it from its website, install it, then try again.", "Open the download page"
	}
	return f
}

func wingetCommand(id string) string {
	return "winget install --id " + id + " --exact --source winget --accept-package-agreements --accept-source-agreements"
}

func winget(ctx context.Context, id string) error {
	return runFix(ctx, "winget", append(strings.Fields(wingetCommand(id))[1:], "--disable-interactivity")...)
}

// Fixed is whether a fix has worked by now.
func (s *FixService) Fixed(ctx context.Context, id string) bool {
	refreshTools()
	if t := toolByID(strings.TrimPrefix(id, "tool-")); t != nil && strings.HasPrefix(id, "tool-") {
		return t.look(ctx).Found
	}
	return git.Works(ctx) == nil
}

// installTool gets a tool. It returns done, or started if Apple's installer has taken over.
func installTool(ctx context.Context, id string) (string, error) {
	t := toolByID(id)
	if t == nil {
		return "", errors.New("Slipstream can't install that here.")
	}
	var err error
	switch {
	case id == "wails":
		goTool := toolByID("go").find()
		if goTool == "" {
			return "", errors.New("Install Go first. Wails is made with it.")
		}
		cmd := exec.CommandContext(ctx, goTool, "install", wailsPackage)
		cmd.Dir, cmd.Env = os.TempDir(), append(os.Environ(), "PATH="+buildPath())
		err = runCommand(cmd)
	case runtime.GOOS == "windows":
		err = winget(ctx, t.winget)
	case runtime.GOOS == "darwin" && (id == "go" || id == "node"):
		file, err := appleInstaller(ctx, id)
		if err != nil {
			return "", err
		}
		return "started", runFix(ctx, "/usr/bin/open", file)
	default:
		return "", errors.New("Slipstream can't install that here.")
	}
	refreshTools()
	if t.look(ctx).Found { // winget also complains if it was there already
		return "done", nil
	}
	if err != nil {
		return "", err
	}
	return "", fmt.Errorf("%s was installed, but Slipstream can't find it yet. Restart Slipstream, then look again.", t.name)
}

// Where the makers of Go and Node.js keep their installers. Tests change these.
var (
	goDownloads   = "https://go.dev/dl/"
	nodeDownloads = "https://nodejs.org/dist/"
)

const largestInstaller = 1 << 30

var installerName = regexp.MustCompile(`^(go|node-v)[0-9.]+(\.darwin-(arm64|amd64))?\.pkg$`)

// appleInstaller downloads the newest installer for a Mac, and checks it against the sum
// that its maker gives.
func appleInstaller(ctx context.Context, id string) (string, error) {
	find := newestGo
	if id == "node" {
		find = newestNode
	}
	address, sum, err := find(ctx)
	if err != nil {
		return "", err
	}
	name := address[strings.LastIndex(address, "/")+1:]
	if !installerName.MatchString(name) {
		return "", errors.New("Slipstream couldn't find the right installer. Download it yourself.")
	}
	dir, err := os.MkdirTemp("", "slipstream-installer-") // the system clears it up
	if err != nil {
		return "", err
	}
	file := filepath.Join(dir, name)
	if err := download(ctx, address, file, sum); err != nil {
		_ = os.RemoveAll(dir)
		return "", err
	}
	return file, nil
}

func newestGo(ctx context.Context) (address, sum string, err error) {
	data, err := readAll(ctx, goDownloads+"?mode=json")
	if err != nil {
		return "", "", err
	}
	var versions []struct {
		Stable bool
		Files  []struct{ Filename, OS, Arch, Kind, SHA256 string }
	}
	if err := json.Unmarshal(data, &versions); err != nil {
		return "", "", err
	}
	for _, v := range versions {
		for _, f := range v.Files {
			if v.Stable && f.OS == "darwin" && f.Arch == runtime.GOARCH && f.Kind == "installer" {
				return goDownloads + f.Filename, f.SHA256, nil
			}
		}
	}
	return "", "", errors.New("Go has no installer for this Mac.")
}

func newestNode(ctx context.Context) (address, sum string, err error) {
	data, err := readAll(ctx, nodeDownloads+"index.json")
	if err != nil {
		return "", "", err
	}
	var versions []struct {
		Version string
		LTS     any // the name of a version that is looked after for years, or false
	}
	if err := json.Unmarshal(data, &versions); err != nil {
		return "", "", err
	}
	for _, v := range versions {
		if name, _ := v.LTS.(string); name == "" {
			continue
		}
		sums, err := readAll(ctx, nodeDownloads+v.Version+"/SHASUMS256.txt")
		if err != nil {
			return "", "", err
		}
		file := "node-" + v.Version + ".pkg"
		for line := range strings.Lines(string(sums)) {
			if sum, name, _ := strings.Cut(strings.TrimSpace(line), "  "); name == file {
				return nodeDownloads + v.Version + "/" + file, sum, nil
			}
		}
		break
	}
	return "", "", errors.New("Node.js has no installer for this Mac.")
}

func get(ctx context.Context, address string) (io.ReadCloser, error) {
	res, err := fetch(ctx, address)
	if err != nil {
		return nil, errors.New("The download didn't start. Check that you are online, then try again.")
	}
	if res.StatusCode != http.StatusOK {
		res.Body.Close()
		return nil, fmt.Errorf("The website answered with error %d. Try again later.", res.StatusCode)
	}
	return res.Body, nil
}

func readAll(ctx context.Context, address string) ([]byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	body, err := get(ctx, address)
	if err != nil {
		return nil, err
	}
	defer body.Close()
	return io.ReadAll(io.LimitReader(body, 16<<20))
}

func download(ctx context.Context, address, file, sum string) error {
	body, err := get(ctx, address)
	if err != nil {
		return err
	}
	defer body.Close()
	out, err := os.OpenFile(file, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	hash := sha256.New()
	_, err = io.Copy(io.MultiWriter(out, hash), io.LimitReader(body, largestInstaller))
	if err = errors.Join(err, out.Close()); err != nil {
		return errors.New("The download stopped halfway. Try again.")
	}
	if !strings.EqualFold(hex.EncodeToString(hash.Sum(nil)), sum) {
		return errors.New("The download was damaged on the way, so it wasn't opened. Try again.")
	}
	return nil
}
