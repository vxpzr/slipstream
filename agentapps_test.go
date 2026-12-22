package main

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/vxpzr/slipstream/internal/agent"
)

// pretendHome keeps a test away from the AI apps that are really on this computer.
func pretendHome(t *testing.T) (home, config string) {
	home = t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("LOCALAPPDATA", filepath.Join(home, "Local"))
	t.Setenv("APPDATA", filepath.Join(home, "Roaming"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	t.Setenv("CLAUDE_CONFIG_DIR", "")
	t.Setenv("PATH", "")
	config, err := os.UserConfigDir()
	if err != nil {
		t.Fatal(err)
	}
	return home, config
}

func put(t *testing.T, text string, parts ...string) string {
	t.Helper()
	file := filepath.Join(parts...)
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte(text), 0o644); err != nil {
		t.Fatal(err)
	}
	return file
}

func TestConnectApp(t *testing.T) {
	home, config := pretendHome(t)
	rig := &AgentService{}
	if apps := rig.Apps(); len(apps) != 0 {
		t.Fatal(apps)
	}
	cursor := put(t, "", home, ".cursor", "mcp.json")
	code := put(t, "{\"servers\": {}, // mine\n}", config, "Code", "User", "mcp.json")
	desktop := put(t, `{"preferences":{"a":1}}`, config, "Claude", "claude_desktop_config.json")
	if runtime.GOOS == "windows" {
		desktop = put(t, `{"preferences":{"a":1}}`, home, "Local", "Claude-Data", "claude_x", "claude_desktop_config.json")
	}
	if apps, err := rig.ConnectApp(t.Context(), "cursor"); err != nil || len(apps) != 3 {
		t.Fatal(apps, err)
	}
	if e, _ := agent.Added(desktop, "mcpServers"); e != nil {
		t.Error("connected more than the one that was picked")
	}
	rig.ConnectApp(t.Context(), "claude-desktop")
	apps, _ := rig.ConnectApp(t.Context(), "vscode")
	self, _ := os.Executable()
	for _, a := range apps {
		if (a.ID == "vscode") != (a.Problem != "") {
			t.Errorf("%+v", a)
		}
	}
	// A test program isn't called slipstream, so look at the files themselves.
	for _, file := range []string{cursor, desktop} {
		if e, err := agent.Added(file, "mcpServers"); err != nil || e == nil || e.Command != self {
			t.Error(file, e, err)
		}
	}
	if data, _ := os.ReadFile(code); !strings.Contains(string(data), "// mine") {
		t.Error("changed a file it could not read")
	}
}

func TestForgetApps(t *testing.T) {
	home, _ := pretendHome(t)
	t.Setenv("SLIPSTREAM_CONFIG_DIR", t.TempDir())
	file := filepath.Join(home, ".cursor", "mcp.json")
	os.Mkdir(filepath.Dir(file), 0o755)
	agent.Add(file, "mcpServers", filepath.Join(home, "app", "slipstream.exe"))
	forgetApps(filepath.Join(home, "elsewhere"))
	if e, _ := agent.Added(file, "mcpServers"); e == nil {
		t.Error("took out another copy")
	}
	forgetApps(filepath.Join(home, "app"))
	if e, _ := agent.Added(file, "mcpServers"); e != nil {
		t.Error("still there")
	}
}

func TestOpener(t *testing.T) {
	t.Setenv("SLIPSTREAM_CONFIG_DIR", t.TempDir())
	var opened atomic.Int32
	o := &opener{open: func() error {
		opened.Add(1)
		link, err := agent.Listen(agentSocket(), func(context.Context, agent.Request) (string, error) { return "hello", nil })
		if err == nil {
			t.Cleanup(func() { link.Close() })
		}
		return err
	}}
	if _, err := o.call(t.Context(), agent.Request{}); !errors.Is(err, agent.ErrNotOpen) || opened.Load() != 0 {
		t.Fatal("opened while AI apps are turned off", err)
	}
	setSwitch(true)
	var all sync.WaitGroup
	for range 5 {
		all.Go(func() {
			if text, err := o.call(t.Context(), agent.Request{}); text != "hello" {
				t.Error(text, err)
			}
		})
	}
	all.Wait()
	if opened.Load() != 1 {
		t.Error("opened", opened.Load(), "times")
	}
}

func TestAgentOutside(t *testing.T) {
	r := newAgentRig(t)
	other := filepath.Join(t.TempDir(), "cafe")
	os.MkdirAll(filepath.Join(other, "deep"), 0o755)
	shop := r.dir
	r.dir = other
	r.git("init", "-q", "-b", "main")
	r.dir = shop
	use := func(folder string) error {
		_, err := r.call("status", map[string]any{"repository": folder})
		return err
	}
	r.allow("read")
	if err := use(other); err == nil || !strings.Contains(err.Error(), "isn't in Slipstream's list") {
		t.Error("looking only:", err)
	}
	r.allow("ask")
	for _, folder := range []string{t.TempDir(), "cafe", `\\server\share\cafe`, "//server/share/cafe"} {
		if err := use(folder); err == nil || !strings.Contains(err.Error(), "isn't in Slipstream's list") {
			t.Error(folder, err)
		}
	}
	wait := r.answering(false, false, nil)
	if err := use(other); !errors.Is(err, errRefused) {
		t.Error(err)
	}
	wait()
	if err := use(other); !errors.Is(err, errRefused) { // without asking again
		t.Error(err)
	}
	clear(r.s.declined)
	wait = r.answering(true, true, func(a AgentAsk) {
		if a.Local || a.Repo != "cafe" {
			t.Errorf("%+v", a)
		}
	})
	if err := use(filepath.Join(other, "deep")); err != nil {
		t.Error(err)
	}
	wait()
	if err := use("cafe"); err != nil {
		t.Error("not on the list:", err)
	}
	if first := r.s.repos.Recents()[0].Name; first != "shop" {
		t.Error("would open next time:", first)
	}
}
