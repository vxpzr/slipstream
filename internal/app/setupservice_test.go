package app

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// The test program stands in for the installer: it does what it is told and leaves.
func TestMain(m *testing.M) {
	if file := os.Getenv("SETUP_TEST_LOG"); file != "" {
		line := ""
		if len(os.Args) > 1 {
			line = strings.Join(os.Args[1:], " ")
		}
		os.WriteFile(file, []byte(line), 0o600)
		if os.Getenv("SETUP_TEST_OPEN") != "" {
			os.Exit(5)
		}
		if _, folder, ok := strings.Cut(line, "/D="); ok {
			os.WriteFile(filepath.Join(folder, appFile), []byte("app"), 0o600)
		}
		if _, folder, ok := strings.Cut(line, "_?="); ok {
			os.Remove(filepath.Join(folder, appFile))
			os.Remove(filepath.Join(folder, "uninstall.exe"))
		}
		os.Exit(0)
	}
	changelog, versionFile = string(rootFile("CHANGELOG.md")), rootFile("build/windows/info.json")
	os.Exit(m.Run())
}

func rootFile(name string) []byte {
	data, err := os.ReadFile(filepath.Join("..", "..", name))
	if err != nil {
		panic(err)
	}
	return data
}

func TestSetup(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("only Windows has an installer")
	}
	self, _ := os.Executable()
	log := filepath.Join(t.TempDir(), "log")
	t.Setenv("SETUP_TEST_LOG", log)
	folder := filepath.Join(t.TempDir(), "My apps", "Slipstream")

	s, err := newSetup([]string{"install", self, folder, "1.2.3"})
	if err != nil || s.Info().Mode != "install" || s.Info().Version != "1.2.3" {
		t.Fatalf("unexpected setup: %+v, %v", s, err)
	}
	if problem := s.Run(folder, true); problem != "" {
		t.Fatal(problem)
	}
	if got, _ := os.ReadFile(log); string(got) != "/S /DESKTOP /D="+folder {
		t.Errorf("the installer was given %q", got)
	}
	if left, _ := filepath.Glob(filepath.Join(folder, "*.tmp")); len(left) > 0 {
		t.Errorf("left %v behind", left)
	}

	if s, _ = newSetup([]string{"install", self, folder}); s.Info().Mode != "update" {
		t.Errorf("an existing copy should be updated, got %q", s.Info().Mode)
	}
	t.Setenv("SETUP_TEST_OPEN", "yes")
	if problem := s.Run(folder, false); !strings.Contains(problem, "is open") {
		t.Errorf("a running app gave %q", problem)
	}
	t.Setenv("SETUP_TEST_OPEN", "")

	file := filepath.Join(t.TempDir(), "file")
	os.WriteFile(file, nil, 0o600)
	for _, bad := range []string{"relative", filepath.Join(file, "Slipstream")} {
		if problem := s.Run(bad, false); !strings.Contains(problem, "Choose another") {
			t.Errorf("%s gave %q", bad, problem)
		}
	}

	uninstaller := filepath.Join(folder, "uninstall.exe")
	data, _ := os.ReadFile(self)
	os.WriteFile(uninstaller, data, 0o700)
	s, _ = newSetup([]string{"remove", uninstaller, folder})
	if problem := s.Run("", false); problem != "" {
		t.Fatal(problem)
	}
	if exists(uninstaller) || exists(filepath.Join(folder, appFile)) {
		t.Error("the app is still there")
	}
}

func TestInstallFolder(t *testing.T) {
	apps := filepath.Join(t.TempDir(), "apps")
	want := filepath.Join(apps, "Slipstream")
	if got := installFolder(apps); got != want {
		t.Errorf("got %s", got)
	}
	if got := installFolder(want); got != want {
		t.Errorf("got %s", got)
	}
}
