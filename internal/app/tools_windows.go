package app

import (
	"os"
	"path/filepath"
	"strings"

	"golang.org/x/sys/windows/registry"
)

// findTools adds the folders of programs that were installed after Slipstream opened, or
// that don't tell Windows where they are. The ones it already has stay first.
func findTools() {
	var dirs []string
	for _, at := range []struct {
		root registry.Key
		path string
	}{{registry.LOCAL_MACHINE, `SYSTEM\CurrentControlSet\Control\Session Manager\Environment`}, {registry.CURRENT_USER, "Environment"}} {
		key, err := registry.OpenKey(at.root, at.path, registry.QUERY_VALUE)
		if err != nil {
			continue
		}
		if value, _, err := key.GetStringValue("Path"); err == nil {
			if full, err := registry.ExpandString(value); err == nil {
				value = full
			}
			dirs = append(dirs, filepath.SplitList(value)...)
		}
		key.Close()
	}
	programs := os.Getenv("ProgramFiles")
	dirs = append(dirs, filepath.Join(programs, "Git", "cmd"), filepath.Join(os.Getenv("LocalAppData"), "Programs", "Git", "cmd"),
		filepath.Join(programs, "Go", "bin"), filepath.Join(programs, "nodejs"), filepath.Join(os.Getenv("ProgramFiles(x86)"), "NSIS"))
	if home, err := os.UserHomeDir(); err == nil {
		dirs = append(dirs, filepath.Join(home, "go", "bin"))
	}
	path := os.Getenv("PATH")
	have := map[string]bool{}
	plain := func(dir string) string { return strings.ToLower(filepath.Clean(dir)) }
	for _, dir := range filepath.SplitList(path) {
		have[plain(dir)] = true
	}
	for _, dir := range dirs {
		if filepath.IsAbs(dir) && !have[plain(dir)] && exists(dir) {
			have[plain(dir)] = true
			path = strings.TrimSuffix(path, ";") + ";" + dir
		}
	}
	os.Setenv("PATH", path)
}
