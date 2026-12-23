package build

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

var (
	wailsName = regexp.MustCompile(`(?m)^\s*APP_NAME:\s*"?([A-Za-z0-9_.-]+)`)
	goModule  = regexp.MustCompile(`(?m)^module\s+(\S+)`)
	crateName = regexp.MustCompile(`(?m)^name\s*=\s*"([A-Za-z0-9_-]+)"`)
	mainFile  = regexp.MustCompile(`(?m)^package main\s*$`)
)

// Suggest writes a first release file for the project in dir, by looking at what it has.
// It is a start: somebody has to look it over.
func Suggest(dir string) []byte {
	read := func(name string) string {
		data, _ := os.ReadFile(filepath.Join(dir, name))
		return string(data)
	}
	name := func(re *regexp.Regexp, text string) string {
		if m := re.FindStringSubmatch(text); m != nil {
			return m[1][strings.LastIndex(m[1], "/")+1:]
		}
		return "app"
	}
	both := func(windows, mac Recipe) map[string]Recipe {
		return map[string]Recipe{"windows": windows, "mac": mac}
	}
	recipes := both(Recipe{Build: []string{}, Test: []string{}, Files: map[string]string{}}, Recipe{Build: []string{}, Test: []string{}, Files: map[string]string{}})

	module, cargo, project, tasks := read("go.mod"), read("Cargo.toml"), read("pyproject.toml"), read("Taskfile.yml")
	switch {
	case strings.Contains(module, "github.com/wailsapp/wails/v3") && tasks != "":
		app, test := name(wailsName, tasks), []string{"go test ./..."}
		recipes = both(
			Recipe{Needs: []string{"go", "node", "wails", "nsis"}, Build: []string{"wails3 package"}, Test: test, Files: map[string]string{"bin/" + app + "-amd64-installer.exe": app + "-Setup.exe"}},
			Recipe{Needs: []string{"go", "node", "wails"}, Build: []string{"wails3 task darwin:package:dmg"}, Test: test, Files: map[string]string{"bin/" + app + ".dmg": app + "-Mac.dmg"}})
	case module != "" && hasMain(dir):
		app, test := name(goModule, module), []string{"go test ./..."}
		recipes = both(
			Recipe{Needs: []string{"go"}, Build: []string{"go build -trimpath -o bin/" + app + ".exe ."}, Test: test, Files: map[string]string{"bin/" + app + ".exe": app + "-Windows.exe"}},
			Recipe{Needs: []string{"go"}, Build: []string{"go build -trimpath -o bin/" + app + " ."}, Test: test, Files: map[string]string{"bin/" + app: app + "-Mac"}})
	case strings.Contains(cargo, "[package]"):
		app, build, test := name(crateName, cargo), []string{"cargo build --release"}, []string{"cargo test"}
		recipes = both(
			Recipe{Build: build, Test: test, Files: map[string]string{"target/release/" + app + ".exe": app + "-Windows.exe"}},
			Recipe{Build: build, Test: test, Files: map[string]string{"target/release/" + app: app + "-Mac"}})
	case project != "":
		wheel := func(python string) Recipe {
			r := Recipe{Build: []string{python + " -m pip wheel --no-deps -w dist ."}, Test: []string{}, Files: map[string]string{"dist/*.whl": name(crateName, project) + "-{version}-py3-none-any.whl"}}
			if strings.Contains(project, "pytest") {
				r.Test = []string{python + " -m pytest"}
			}
			return r
		}
		recipes = both(wheel("python"), wheel("python3"))
	case read("package.json") != "":
		var about struct {
			Name    string
			Scripts map[string]string
		}
		_ = json.Unmarshal([]byte(read("package.json")), &about)
		install := "npm install"
		if read("package-lock.json") != "" {
			install = "npm ci"
		}
		r := Recipe{Needs: []string{"node"}, Build: []string{install}, Test: []string{}, Files: map[string]string{}}
		if about.Scripts["build"] != "" {
			r.Build = append(r.Build, "npm run build")
		}
		if about.Scripts["test"] != "" {
			r.Test = []string{"npm test"}
		}
		r.Build = append(r.Build, "npm pack")
		short := about.Name[strings.LastIndex(about.Name, "/")+1:]
		if !downloadName.MatchString(short) {
			short = "package"
		}
		r.Files["*.tgz"] = short + "-{version}.tgz"
		recipes = map[string]Recipe{Here(): r} // it is the same for every system
	}
	data, _ := json.MarshalIndent(recipes, "", "  ")
	return append(data, '\n')
}

func hasMain(dir string) bool {
	files, _ := filepath.Glob(filepath.Join(dir, "*.go"))
	for _, f := range files {
		if data, err := os.ReadFile(f); err == nil && mainFile.Match(data) {
			return true
		}
	}
	return false
}
