package build

import (
	"context"
	"encoding/xml"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// here runs the script that Sandbox would run, on this computer.
func here(t *testing.T) (func(CleanTest, string) error, *sync.WaitGroup) {
	var all sync.WaitGroup
	t.Cleanup(all.Wait)
	return func(c CleanTest, _ string) error {
		in := filepath.Join(c.Dir, "in")
		cmd := exec.Command("powershell.exe", "-NoProfile", "-ExecutionPolicy", "Bypass", "-File", filepath.Join(in, "clean.ps1"),
			"-In", in, "-Code", c.Code, "-Files", c.Files, "-Out", filepath.Join(c.Dir, "out"), "-Stay")
		all.Go(func() {
			if out, err := cmd.CombinedOutput(); err != nil {
				t.Logf("script: %v %s", err, out)
			}
		})
		return nil
	}, &all
}

func cleanRig(t *testing.T, commands ...string) CleanTest {
	c := CleanTest{Dir: t.TempDir(), Code: t.TempDir(), Files: t.TempDir(), Commands: commands, Env: map[string]string{"SLIPSTREAM_VERSION": "1.2.0"}}
	os.WriteFile(filepath.Join(c.Code, "here.txt"), []byte("the code"), 0o600)
	os.WriteFile(filepath.Join(c.Files, "App.exe"), []byte("the app"), 0o600)
	return c
}

func TestClean(t *testing.T) {
	t.Parallel()
	c := cleanRig(t, `echo "Version" %SLIPSTREAM_VERSION%& type here.txt& echo.`, `type "%SLIPSTREAM_FILES%\App.exe"& echo. & echo trouble 1>&2`, "exit 3", "echo never")
	open, _ := here(t)
	var got []string
	err := c.run(t.Context(), open, func(line string) { got = append(got, strings.TrimSpace(line)) })
	if err == nil || !strings.Contains(err.Error(), "code 3") {
		t.Error(err)
	}
	if text := strings.Join(got, "|"); text != `Starting a clean Windows|"Version" 1.2.0|the code|the app|trouble` {
		t.Error(text)
	}
}

func TestCleanPasses(t *testing.T) {
	t.Parallel()
	c := cleanRig(t, "echo fine")
	open, _ := here(t)
	if err := c.run(t.Context(), open, func(string) {}); err != nil {
		t.Error(err)
	}
}

func TestCleanStops(t *testing.T) {
	t.Parallel()
	c := cleanRig(t, "echo begun& ping -n 8 127.0.0.1 >nul")
	open, script := here(t)
	ctx, cancel := context.WithCancel(t.Context())
	begun := time.Now()
	err := c.run(ctx, open, func(line string) {
		if strings.Contains(line, "begun") {
			cancel()
		}
	})
	if err != context.Canceled || time.Since(begun) > 20*time.Second {
		t.Error(err, time.Since(begun))
	}
	script.Wait()
}

func TestSandboxFile(t *testing.T) {
	c := CleanTest{Dir: `C:\Tom & <Jerry>`, Code: `C:\c`, Files: `C:\f`}
	data, err := c.sandboxFile()
	if err != nil {
		t.Fatal(err)
	}
	var back struct {
		Networking string
		Folders    []mappedFolder `xml:"MappedFolders>MappedFolder"`
	}
	if err := xml.Unmarshal(data, &back); err != nil || back.Networking != "Disable" || len(back.Folders) != 4 || back.Folders[0].HostFolder != `C:\Tom & <Jerry>\in` {
		t.Errorf("%v %+v\n%s", err, back, data)
	}
	for _, f := range back.Folders {
		if f.ReadOnly == (f.SandboxFolder == `C:\results`) {
			t.Errorf("%+v", f)
		}
	}
	c.Network = true
	if data, _ := c.sandboxFile(); !strings.Contains(string(data), "<Networking>Enable<") {
		t.Error(string(data))
	}
}

func TestSandboxState(t *testing.T) {
	if s := Sandbox(); s != SandboxReady && s != SandboxOff && s != SandboxMissing {
		t.Error(s)
	}
}

// This opens a real Sandbox, so it only runs when asked to: SLIPSTREAM_SANDBOX=1.
func TestRealSandbox(t *testing.T) {
	if os.Getenv("SLIPSTREAM_SANDBOX") == "" {
		t.Skip("SLIPSTREAM_SANDBOX isn't set")
	}
	c := cleanRig(t,
		`echo I am %USERNAME%, version %SLIPSTREAM_VERSION%& type here.txt& echo.& type "%SLIPSTREAM_FILES%\App.exe"& echo.`,
		`(echo x> C:\code\new.txt) 2>nul && echo CAN WRITE CODE || echo code is safe`,
		`(echo x> C:\slipstream\new.txt) 2>nul && echo CAN WRITE WORK || echo work is safe`,
		`curl.exe -s -m 5 https://example.com >nul && echo ONLINE || echo offline`,
		`exit 7`)
	var got []string
	begun := time.Now()
	err := c.Run(t.Context(), func(line string) {
		t.Logf("%5.1fs %s", time.Since(begun).Seconds(), line)
		got = append(got, strings.TrimSpace(line))
	})
	if err == nil || !strings.Contains(err.Error(), "code 7") {
		t.Error(err)
	}
	text := strings.Join(got, "|")
	for _, want := range []string{"version 1.2.0", "the code", "the app", "code is safe", "work is safe", "offline"} {
		if !strings.Contains(text, want) {
			t.Errorf("no %q", want)
		}
	}
	for end := time.Now().Add(20 * time.Second); sandboxFree() != nil; time.Sleep(200 * time.Millisecond) {
		if time.Now().After(end) {
			t.Fatal("Sandbox is still open")
		}
	}
	t.Logf("%5.1fs closed", time.Since(begun).Seconds())
}
