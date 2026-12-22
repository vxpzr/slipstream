package main

import (
	"context"
	"errors"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"

	"github.com/vxpzr/slipstream/internal/agent"
)

// AgentApp is an AI app on this computer that Slipstream can add itself to.
type AgentApp struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	Connected bool   `json:"connected"`
	// Restart is whether the app only notices a change once it is started again.
	Restart bool   `json:"restart"`
	Problem string `json:"problem"`
}

type appSettings struct {
	AgentApp
	file, key string
}

// aiApps finds the AI apps that are here, and where each keeps its settings.
func aiApps() []appSettings {
	home, err := os.UserHomeDir()
	if err != nil {
		return nil
	}
	var out []appSettings
	add := func(id, name string, restart bool, file, key string) {
		out = append(out, appSettings{AgentApp{ID: id, Name: name, Restart: restart}, file, key})
	}
	if claudeCode() != "" {
		file := filepath.Join(home, ".claude.json")
		if dir := os.Getenv("CLAUDE_CONFIG_DIR"); dir != "" {
			file = filepath.Join(dir, ".claude.json")
		}
		add("claude-code", "Claude Code", false, file, "mcpServers")
	}
	config, err := os.UserConfigDir()
	if err != nil {
		return out
	}
	if dir := claudeDesktop(config); dir != "" {
		add("claude-desktop", "Claude Desktop", true, filepath.Join(dir, "claude_desktop_config.json"), "mcpServers")
	}
	if dir := filepath.Join(home, ".cursor"); exists(dir) {
		add("cursor", "Cursor", false, filepath.Join(dir, "mcp.json"), "mcpServers")
	}
	if dir := filepath.Join(config, "Code", "User"); exists(dir) {
		add("vscode", "VS Code", false, filepath.Join(dir, "mcp.json"), "servers")
	}
	return out
}

// claudeDesktop finds the folder with Claude Desktop's settings. On Windows that has
// moved more than once, and what an older version left behind may still be there.
func claudeDesktop(config string) string {
	var dirs []string
	if local := os.Getenv("LOCALAPPDATA"); runtime.GOOS == "windows" && local != "" {
		for _, pattern := range []string{
			filepath.Join(local, "Claude-Data", "claude_*"),
			filepath.Join(local, "Packages", "Claude_*", "LocalCache", "Roaming", "Claude"),
		} {
			found, _ := filepath.Glob(pattern)
			dirs = append(dirs, found...)
		}
	}
	for _, dir := range append(dirs, filepath.Join(config, "Claude")) {
		if exists(filepath.Join(dir, "claude_desktop_config.json")) || exists(filepath.Join(dir, "Preferences")) {
			return dir
		}
	}
	return ""
}

// Apps lists the AI apps on this computer, and whether each has Slipstream.
func (s *AgentService) Apps() []AgentApp {
	out := []AgentApp{}
	for _, a := range aiApps() {
		entry, err := agent.Added(a.file, a.key)
		if err != nil {
			a.Problem = err.Error()
		}
		a.Connected = entry != nil && entry.Ours() && exists(entry.Command)
		out = append(out, a.AgentApp)
	}
	return out
}

// ConnectApps adds Slipstream to one AI app, or to all of them without an ID. What went
// wrong is in the answer, because one app must not stop the others.
func (s *AgentService) ConnectApps(ctx context.Context, id string) ([]AgentApp, error) {
	setup := s.Setup()
	if setup.Problem != "" {
		return nil, errors.New(setup.Problem)
	}
	self, err := os.Executable()
	if err != nil {
		return nil, err
	}
	return s.eachApp(id, func(a appSettings) error { return addTo(ctx, a, self) }), nil
}

// DisconnectApps takes Slipstream out again.
func (s *AgentService) DisconnectApps(ctx context.Context, id string) []AgentApp {
	return s.eachApp(id, func(a appSettings) error {
		if entry, err := agent.Added(a.file, a.key); err != nil || entry == nil || !entry.Ours() {
			return err
		}
		return removeFrom(ctx, a)
	})
}

func (s *AgentService) eachApp(id string, do func(appSettings) error) []AgentApp {
	s.linkingApps.Lock()
	defer s.linkingApps.Unlock()
	problems := map[string]string{}
	for _, a := range aiApps() {
		if id != "" && a.ID != id {
			continue
		}
		if err := do(a); err != nil {
			log.Printf("ai apps: %s: %v", a.Name, err)
			problems[a.ID] = err.Error()
		}
	}
	out := s.Apps()
	for i := range out {
		if p := problems[out[i].ID]; p != "" {
			out[i].Problem = p
		}
	}
	return out
}

func addTo(ctx context.Context, a appSettings, self string) error {
	entry, err := agent.Added(a.file, a.key)
	if err != nil {
		return err
	}
	if entry != nil && !entry.Ours() {
		return agent.ErrOther
	}
	if entry != nil && samePath(entry.Command, self) {
		return nil
	}
	if a.ID != "claude-code" {
		return agent.Add(a.file, a.key, self)
	}
	// Claude Code writes to its file all the time, so it has to do this itself.
	if entry != nil {
		if err := claudeCommand(ctx, "remove", "--scope", "user", "slipstream"); err != nil {
			return err
		}
	}
	return claudeCommand(ctx, "add", "--scope", "user", "slipstream", "--", self, "--mcp")
}

func claudeCommand(ctx context.Context, args ...string) error {
	claude := claudeCode()
	if claude == "" {
		return errors.New("Claude Code isn't on this computer.")
	}
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	return runFix(ctx, claude, append([]string{"mcp"}, args...)...)
}

// repairApps corrects the AI apps that still look for Slipstream where it used to be.
func (s *AgentService) repairApps(ctx context.Context) {
	self, err := os.Executable()
	if err != nil || s.Setup().Problem != "" {
		return
	}
	s.eachApp("", func(a appSettings) error {
		entry, err := agent.Added(a.file, a.key)
		if err != nil || entry == nil || !entry.Ours() || exists(entry.Command) {
			return nil
		}
		return addTo(ctx, a, self)
	})
}

// forgetApps takes a copy of Slipstream that was uninstalled out of the AI apps.
func forgetApps(folder string) {
	setSwitch(false)
	for _, a := range aiApps() {
		entry, err := agent.Added(a.file, a.key)
		if err != nil || entry == nil || !entry.Ours() || !samePath(filepath.Dir(entry.Command), filepath.Clean(folder)) {
			continue
		}
		if err := removeFrom(context.Background(), a); err != nil {
			log.Printf("ai apps: %s: %v", a.Name, err)
		}
	}
}

func removeFrom(ctx context.Context, a appSettings) error {
	if a.ID == "claude-code" {
		return claudeCommand(ctx, "remove", "--scope", "user", "slipstream")
	}
	return agent.Remove(a.file, a.key)
}

// switchFile is there while AI apps may use Slipstream. A connector looks at it instead
// of the settings, which it can't always see: apps from the Microsoft Store get their own
// copy of AppData.
func switchFile() string { return filepath.Join(filepath.Dir(agentSocket()), "agent.on") }

func setSwitch(on bool) {
	if !on {
		os.Remove(switchFile())
	} else if err := os.WriteFile(switchFile(), nil, 0o600); err != nil {
		log.Printf("ai apps: %v", err)
	}
}

const openTimeout = 30 * time.Second

// opener opens Slipstream when an AI app needs it and it is closed.
type opener struct {
	mu     sync.Mutex
	open   func() error
	failed time.Time // so that an app which can't answer isn't opened again and again
}

func (o *opener) call(ctx context.Context, r agent.Request) (string, error) {
	ask := func() (string, error) { return agent.Call(ctx, agentSocket(), r) }
	text, err := ask()
	if !errors.Is(err, agent.ErrNotOpen) || !exists(switchFile()) {
		return text, err
	}
	o.mu.Lock() // several calls may come at once, and one window is enough
	defer o.mu.Unlock()
	if text, err = ask(); !errors.Is(err, agent.ErrNotOpen) {
		return text, err
	}
	if time.Since(o.failed) < 5*time.Minute {
		return "", agent.ErrNotOpen
	}
	if err := o.open(); err != nil {
		o.failed = time.Now()
		log.Printf("could not open Slipstream: %v", err)
		return "", agent.ErrNotOpen
	}
	for end := time.Now().Add(openTimeout); time.Now().Before(end); {
		select {
		case <-ctx.Done():
			return "", ctx.Err()
		case <-time.After(200 * time.Millisecond):
		}
		if agent.Open(agentSocket()) {
			// Let the other calls through while this one waits for its answer.
			o.mu.Unlock()
			text, err = ask()
			o.mu.Lock()
			return text, err
		}
	}
	o.failed = time.Now()
	return "", agent.ErrNotOpen
}

// openSlipstream starts the app on its own, so that it stays when the AI app closes.
func openSlipstream() error {
	self, err := os.Executable()
	if err != nil {
		return err
	}
	cmd := exec.Command(self)
	if os.Getenv("SLIPSTREAM_CONFIG_DIR") == "" { // which a new session would not know about
		switch bundle, _, inside := strings.Cut(self, ".app/Contents/MacOS/"); {
		case runtime.GOOS == "windows":
			// Started by the desktop, it is outside the limits an AI app may run within.
			cmd = exec.Command(filepath.Join(os.Getenv("SystemRoot"), "explorer.exe"), self)
		case inside:
			cmd = exec.Command("/usr/bin/open", bundle+".app")
		}
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	go cmd.Wait()
	return nil
}

// outside asks about a repository that isn't in Slipstream's list, and adds it if the
// user agrees. An AI app is often working in a folder that was never opened here.
func (s *AgentService) outside(ctx context.Context, client, want string) (*RepoInfo, error) {
	root := repoRoot(want)
	if root == "" {
		return nil, errNotListed
	}
	if real, err := filepath.EvalSymlinks(root); err == nil {
		root = real // which is how Git sees it, and so how it is in the list
	}
	s.adding.Lock() // an app may ask for several things at once
	defer s.adding.Unlock()
	if repo := s.listed(root); repo != nil {
		return repo, nil
	}
	if time.Since(s.declined[root]) < time.Minute {
		return nil, errRefused
	}
	err := s.permit(ctx, AgentAsk{Client: client, Wants: "use another repository", Repo: filepath.Base(root), Path: root,
		Facts: []AgentFact{{"Folder", root}}, Text: "It isn't in Slipstream's list. If you allow this, it's added to the list, and AI apps can use it from now on.", Label: "Add repository"})
	if errors.Is(err, errRefused) {
		s.declined[root] = time.Now()
	}
	if err != nil {
		return nil, err
	}
	repo, err := s.repos.load(ctx, root)
	if err != nil {
		return nil, err
	}
	// Not first, because that is the one that opens next time.
	info := RepoInfo{Path: repo.Path, Name: filepath.Base(filepath.FromSlash(repo.Path))}
	if err := s.repos.Remember(info, 1); err != nil {
		return nil, err
	}
	s.emit("agent-repos")
	return &info, nil
}

var errNotListed = errors.New("not in the list")

func (s *AgentService) listed(folder string) *RepoInfo {
	for _, r := range s.repos.Recents() {
		if samePath(filepath.Clean(filepath.FromSlash(r.Path)), folder) {
			return &r
		}
	}
	return nil
}

// repoRoot finds the repository a folder is in by looking, without running Git there.
// Folders on other computers don't count: only looking at one would send a sign-in there.
func repoRoot(folder string) string {
	if !filepath.IsAbs(folder) || strings.HasPrefix(filepath.ToSlash(folder), "//") {
		return ""
	}
	for dir := filepath.Clean(folder); ; dir = filepath.Dir(dir) {
		if exists(filepath.Join(dir, ".git")) {
			return dir
		}
		if dir == filepath.Dir(dir) {
			return ""
		}
	}
}
