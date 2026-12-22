package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/vxpzr/slipstream/internal/agent"
	"github.com/vxpzr/slipstream/internal/git"
)

const (
	askTimeout  = 5 * time.Minute
	maxActivity = 50
)

// AgentService answers AI apps. It is off until the user turns it on. What an app may
// look at is decided here, and nothing changes until the user has allowed it.
type AgentService struct {
	app      *application.App
	window   application.Window
	repos    *RepoService
	pulls    *PullService
	settings *SettingsService

	linking sync.Mutex // held while the link is opened or closed
	link    io.Closer

	mu       sync.Mutex
	problem  string
	waiting  []*question
	lastID   int
	trusted  map[string]bool // apps the user stopped being asked about, per repository
	activity []AgentEvent    // newest first

	changing sync.Mutex // changes are made one at a time
}

func NewAgentService(repos *RepoService, pulls *PullService, settings *SettingsService) *AgentService {
	s := &AgentService{repos: repos, pulls: pulls, settings: settings, trusted: map[string]bool{}}
	settings.changed = s.apply
	return s
}

// AgentAsk is a change an AI app wants to make, for the user to allow or refuse.
type AgentAsk struct {
	ID     int         `json:"id"`
	Client string      `json:"client"`
	Wants  string      `json:"wants"` // follows "wants to"
	Repo   string      `json:"repo"`
	Path   string      `json:"path"`
	Facts  []AgentFact `json:"facts"`
	Text   string      `json:"text"`
	Items  []string    `json:"items"`
	Label  string      `json:"label"` // on the button that allows it
	// Local is whether it only touches this computer and can be undone. Only then can
	// the user choose not to be asked again.
	Local bool `json:"local"`
}

type AgentFact struct {
	Name string `json:"name"`
	Text string `json:"text"`
}

// AgentEvent is something an AI app did or tried.
type AgentEvent struct {
	Time   int64  `json:"time"`
	Client string `json:"client"`
	Text   string `json:"text"`
	State  string `json:"state"` // looked, done, refused or failed
}

type AgentState struct {
	Connected bool         `json:"connected"` // whether AI apps can reach this window
	Problem   string       `json:"problem"`
	Asks      []AgentAsk   `json:"asks"`
	Activity  []AgentEvent `json:"activity"`
}

type question struct {
	AgentAsk
	answer chan answer
}

type answer struct{ allow, always bool }

// ServiceStartup opens the link once the app runs, and tries again now and then in case
// another copy of Slipstream had it and has closed since.
func (s *AgentService) ServiceStartup(ctx context.Context, _ application.ServiceOptions) error {
	go func() {
		s.apply()
		tick := time.NewTicker(5 * time.Second)
		defer tick.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-tick.C:
				s.connect()
			}
		}
	}()
	return nil
}

func (s *AgentService) ServiceShutdown() error {
	s.linking.Lock()
	defer s.linking.Unlock()
	if s.link != nil {
		s.link.Close()
		s.link = nil
	}
	return nil
}

func (s *AgentService) may() string { return s.settings.Get().Agents }

// apply follows a change in the settings.
func (s *AgentService) apply() {
	if s.may() != "ask" {
		s.mu.Lock()
		clear(s.trusted)
		for _, q := range s.waiting {
			q.reply(answer{})
		}
		s.mu.Unlock()
	}
	s.connect()
}

func (s *AgentService) connect() {
	s.linking.Lock()
	defer s.linking.Unlock()
	on := s.may() == "read" || s.may() == "ask"
	problem := ""
	switch {
	case !on && s.link != nil:
		s.link.Close()
		s.link = nil
	case on && s.link == nil:
		link, err := agent.Listen(agentSocket(), s.handle)
		if errors.Is(err, agent.ErrTaken) {
			problem = "Another Slipstream window is answering AI apps. This one takes over when it closes."
		} else if err != nil {
			log.Printf("ai apps: %v", err)
			problem = "AI apps can't connect. Restarting Slipstream may help."
		} else {
			s.link = link
		}
	case !on:
		return
	}
	s.mu.Lock()
	changed := s.problem != problem
	s.problem = problem
	s.mu.Unlock()
	if changed {
		s.tell()
	}
}

// agentSocket is where a connector finds the open app. On Windows it is not in AppData,
// because apps from the Microsoft Store see a copy of their own of that.
func agentSocket() string {
	if runtime.GOOS == "windows" && os.Getenv("SLIPSTREAM_CONFIG_DIR") == "" {
		if home, err := os.UserHomeDir(); err == nil {
			return filepath.Join(home, ".slipstream", "agent.sock")
		}
	}
	return configFile("agent.sock")
}

// tell lets the interface know that something here is different.
func (s *AgentService) tell() { s.emit("agent") }

func (s *AgentService) emit(name string, data ...any) {
	if s.app != nil {
		s.app.Event.Emit(name, data...)
	}
}

func (s *AgentService) State() AgentState {
	s.linking.Lock()
	connected := s.link != nil
	s.linking.Unlock()
	s.mu.Lock()
	defer s.mu.Unlock()
	out := AgentState{Connected: connected, Problem: s.problem, Asks: []AgentAsk{}, Activity: slices.Clone(s.activity)}
	for _, q := range s.waiting {
		out.Asks = append(out.Asks, q.AgentAsk)
	}
	return out
}

func (q *question) reply(a answer) {
	select {
	case q.answer <- a:
	default: // answered already
	}
}

// Answer is the user's reply. With always, that app isn't asked about again for changes
// on this computer to that repository, until Slipstream closes.
func (s *AgentService) Answer(id int, allow, always bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, q := range s.waiting {
		if q.ID == id {
			q.reply(answer{allow, always && q.Local})
		}
	}
}

var (
	errRefused = errors.New("The user said no. Don't try to do it another way. Ask them what they would like instead.")
	errLooking = errors.New("The user only lets AI apps look, not change anything. They can allow it in Slipstream's settings, under AI apps.")
)

// permit returns once the user has allowed something, or with why it can't be done.
func (s *AgentService) permit(ctx context.Context, ask AgentAsk) error {
	key := ask.Client + "\n" + ask.Path
	s.mu.Lock()
	if s.may() != "ask" {
		s.mu.Unlock()
		return errLooking
	}
	if ask.Local && s.trusted[key] {
		s.mu.Unlock()
		return nil
	}
	s.lastID++
	ask.ID = s.lastID
	q := &question{ask, make(chan answer, 1)}
	s.waiting = append(s.waiting, q)
	s.mu.Unlock()
	s.tell()
	if s.window != nil && !s.window.IsFocused() {
		s.window.Flash(true)
	}
	defer func() {
		s.mu.Lock()
		s.waiting = slices.DeleteFunc(s.waiting, func(o *question) bool { return o == q })
		s.mu.Unlock()
		s.tell()
	}()
	select {
	case a := <-q.answer:
		if !a.allow {
			return errRefused
		}
		if a.always {
			s.mu.Lock()
			s.trusted[key] = true
			s.mu.Unlock()
		}
		return nil
	case <-ctx.Done():
		return errors.New("The request was cancelled.")
	case <-time.After(askTimeout):
		return errors.New("The user didn't answer. Ask them to look at Slipstream, then try again.")
	}
}

func (s *AgentService) note(client, text, state string) {
	s.mu.Lock()
	s.activity = slices.Insert(s.activity, 0, AgentEvent{Time: time.Now().Unix(), Client: client, Text: text, State: state})
	s.activity = s.activity[:min(len(s.activity), maxActivity)]
	s.mu.Unlock()
	s.tell()
}

// handle does what an AI app asked for.
func (s *AgentService) handle(ctx context.Context, r agent.Request) (text string, err error) {
	defer func() {
		if p := recover(); p != nil {
			log.Printf("ai apps: %s: %v", r.Tool, p)
			text, err = "", errors.New("Something went wrong in Slipstream.")
		}
	}()
	if may := s.may(); may != "read" && may != "ask" {
		return "", agent.ErrNotOpen
	}
	tool := agent.Find(r.Tool)
	do := agentTools[r.Tool]
	if tool == nil || do == nil {
		return "", errors.New("This version of Slipstream doesn't have that tool.")
	}
	args, err := readArgs(r.Arguments)
	if err != nil {
		return "", err
	}
	job := &agentJob{s: s, client: r.Client, args: args}
	if r.Tool != "list_repositories" {
		if job.repo, job.name, err = s.find(ctx, args.Repository); err != nil {
			return "", err
		}
	}
	if !tool.Annotations.ReadOnly && s.may() != "ask" {
		return "", errLooking
	}
	text, err = do(job, ctx)
	text = clipText(text)
	where := ""
	if job.name != "" {
		where = " in " + job.name
	}
	switch {
	case errors.Is(err, errRefused):
		s.note(r.Client, tool.Title+where, "refused")
	case err != nil:
		s.note(r.Client, tool.Title+where, "failed")
	case tool.Annotations.ReadOnly:
		s.note(r.Client, tool.Title+where, "looked")
	default:
		s.note(r.Client, job.did+where, "done")
		s.emit("agent-done", AgentDone{Path: job.repo.Path, Text: r.Client + ": " + job.did, Step: job.step, Online: tool.Annotations.OpenWorld})
	}
	return text, err
}

// AgentDone tells the interface what changed, and the step in the timeline that undoes it.
type AgentDone struct {
	Path string `json:"path"`
	Text string `json:"text"`
	Step string `json:"step"`
	// Online means that something on GitHub may have changed too.
	Online bool `json:"online"`
}

func samePath(a, b string) bool {
	if runtime.GOOS == "linux" {
		return a == b
	}
	return strings.EqualFold(a, b)
}

// find looks for a repository among those in Slipstream's list. Others are out of reach.
func (s *AgentService) find(ctx context.Context, want string) (*git.Repo, string, error) {
	want = strings.TrimSpace(want)
	var found []RepoInfo
	folder := filepath.ToSlash(filepath.Clean(want))
	for _, r := range s.repos.Recents() {
		root := filepath.ToSlash(filepath.Clean(r.Path))
		if samePath(root, folder) || len(folder) > len(root) && folder[len(root)] == '/' && samePath(folder[:len(root)], root) {
			found = []RepoInfo{r}
			break
		}
		if strings.EqualFold(r.Name, want) {
			found = append(found, r)
		}
	}
	if len(found) == 0 {
		return nil, "", fmt.Errorf("%q isn't in Slipstream's list. Call list_repositories to see what is, or ask the user to open it in Slipstream.", want)
	}
	if len(found) > 1 {
		return nil, "", fmt.Errorf("There is more than one repository called %q. Give its folder instead.", want)
	}
	repo, err := s.repos.load(ctx, found[0].Path)
	return repo, found[0].Name, err
}

type agentArgs struct {
	Repository  string   `json:"repository"`
	Path        string   `json:"path"`
	AllBranches bool     `json:"all_branches"`
	Skip        int      `json:"skip"`
	Limit       int      `json:"limit"`
	Commit      string   `json:"commit"`
	FromLine    int      `json:"from_line"`
	ToLine      int      `json:"to_line"`
	Closed      bool     `json:"closed"`
	Branch      string   `json:"branch"`
	Files       []string `json:"files"`
	Summary     string   `json:"summary"`
	Description string   `json:"description"`
	Name        string   `json:"name"`
	Step        string   `json:"step"`
	Title       string   `json:"title"`
	Base        string   `json:"base"`
	Draft       bool     `json:"draft"`
	Number      int      `json:"number"`
	Build       int64    `json:"build"`
	AllJobs     bool     `json:"all_jobs"`
	Text        string   `json:"text"`
	Code        bool     `json:"code"`
	Thread      string   `json:"conversation"`
	Method      string   `json:"method"`
	Choices     []string `json:"choices"`
	Message     string   `json:"message"`
	Stash       string   `json:"stash"`
	Result      []struct {
		Commits     []string `json:"commits"`
		Summary     string   `json:"summary"`
		Description string   `json:"description"`
	} `json:"result"`
}

func readArgs(raw json.RawMessage) (a agentArgs, err error) {
	d := json.NewDecoder(strings.NewReader(string(raw)))
	d.DisallowUnknownFields()
	if err := d.Decode(&a); err != nil {
		return a, fmt.Errorf("The arguments aren't right: %w", err)
	}
	return a, nil
}

// AgentSetup is how to connect an AI app.
type AgentSetup struct {
	Command string `json:"command"` // adds Slipstream to Claude Code
	Shell   string `json:"shell"`
	Config  string `json:"config"` // for apps that are set up with a file
	Claude  bool   `json:"claude"` // whether Claude Code is on this computer
	Problem string `json:"problem"`
}

func (s *AgentService) Setup() AgentSetup {
	self, err := os.Executable()
	if err != nil {
		return AgentSetup{Problem: "Slipstream can't tell where it is on this computer."}
	}
	if strings.Contains(self, "/AppTranslocation/") || strings.HasPrefix(self, "/Volumes/") {
		return AgentSetup{Problem: "Move Slipstream to your Applications folder first, so that AI apps can find it."}
	}
	quoted := "'" + strings.ReplaceAll(self, "'", `'\''`) + "'"
	if runtime.GOOS == "windows" {
		quoted = "'" + strings.ReplaceAll(self, "'", "''") + "'"
	}
	config, _ := json.MarshalIndent(map[string]any{"mcpServers": map[string]any{
		"slipstream": map[string]any{"command": self, "args": []string{"--mcp"}}}}, "", "  ")
	return AgentSetup{
		// PowerShell can swallow a bare --, so it is in quotes.
		Command: "claude mcp add --scope user slipstream '--' " + quoted + " --mcp",
		Shell:   shellName(runtime.GOOS), Config: string(config), Claude: claudeCode() != "",
	}
}

// claudeCode finds Claude Code, which may not be on the PATH that a window gets.
func claudeCode() string {
	if path, err := exec.LookPath("claude"); err == nil {
		return path
	}
	home, _ := os.UserHomeDir()
	for _, path := range []string{filepath.Join(home, ".local", "bin", "claude"), filepath.Join(home, ".claude", "local", "claude")} {
		if runtime.GOOS == "windows" {
			path += ".exe"
		}
		if exists(path) {
			return path
		}
	}
	return ""
}

// ConnectClaude adds Slipstream to Claude Code for this user.
func (s *AgentService) ConnectClaude(ctx context.Context) error {
	if setup := s.Setup(); setup.Problem != "" {
		return errors.New(setup.Problem)
	}
	claude := claudeCode()
	if claude == "" {
		return errors.New("Claude Code isn't on this computer.")
	}
	self, err := os.Executable()
	if err != nil {
		return err
	}
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	add := func() error {
		return runFix(ctx, claude, "mcp", "add", "--scope", "user", "slipstream", "--", self, "--mcp")
	}
	if err = add(); err != nil && strings.Contains(err.Error(), "already exists") {
		// From before, perhaps with Slipstream in another folder.
		if err = runFix(ctx, claude, "mcp", "remove", "--scope", "user", "slipstream"); err == nil {
			err = add()
		}
	}
	return err
}

// runConnector is what an AI app starts. It has no window, and only passes things on.
func runConnector() {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if self, err := os.Executable(); err == nil && runtime.GOOS == "windows" {
		go func() { // the uninstaller can't remove a program that is running
			sign := filepath.Join(filepath.Dir(self), closingFile)
			for range time.Tick(time.Second) {
				if exists(sign) {
					os.Exit(0)
				}
			}
		}()
	}
	err := agent.Serve(ctx, os.Stdin, os.Stdout, appVersion(), func(ctx context.Context, r agent.Request) (string, error) {
		return agent.Call(ctx, agentSocket(), r)
	})
	if err != nil {
		log.Fatal(err)
	}
}
