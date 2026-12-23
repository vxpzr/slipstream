// Package build runs a project's own commands to make the files of a release.
package build

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
)

// File is where a project says how it is built.
const File = ".slipstream/release.json"

// Recipe is how a project is built for one system.
type Recipe struct {
	Build []string `json:"build"`
	Test  []string `json:"test"`
	// Files maps what the commands make to the names people download. A path may have
	// one * in place of a part that changes, and both may have {version}.
	Files map[string]string `json:"files"`
	// CleanTest runs in Windows Sandbox, once the files are there. It has no internet
	// unless CleanNetwork is set.
	CleanTest    []string `json:"cleanTest,omitempty"`
	CleanNetwork bool     `json:"cleanNetwork,omitempty"`
	// GitHub is the workflow that can build this too, such as build.yml. It has to keep each
	// file under the name people download, and take the system to build as an input.
	GitHub string `json:"github,omitempty"`
	// Needs names the tools that have to be there, from Tools.
	Needs []string `json:"needs,omitempty"`
}

// Tools are the names that needs can have. Slipstream knows how to install each.
var Tools = []string{"go", "node", "wails", "nsis"}

// Systems are the names that a release file knows.
var Systems = []string{"windows", "mac", "linux"}

// Here is the system this computer runs.
func Here() string {
	if runtime.GOOS == "darwin" {
		return "mac"
	}
	return runtime.GOOS
}

var workflowName = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.-]*\.ya?ml$`)

var downloadName = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.+-]*$`)

// Parse reads a release file, and says in words what is wrong with it.
func Parse(data []byte) (map[string]Recipe, error) {
	found := map[string]Recipe{}
	d := json.NewDecoder(bytes.NewReader(bytes.TrimPrefix(data, []byte("\xef\xbb\xbf"))))
	d.DisallowUnknownFields()
	if err := d.Decode(&found); err != nil {
		return nil, fmt.Errorf("%s can't be read: %s.", File, strings.TrimPrefix(err.Error(), "json: "))
	}
	if d.Decode(new(any)) != io.EOF {
		return nil, fmt.Errorf("%s has something after its end.", File)
	}
	if len(found) == 0 {
		return nil, fmt.Errorf("%s doesn't name any system.", File)
	}
	for system, r := range found {
		wrong := func(what string) error { return fmt.Errorf("%s: %s %s.", File, system, what) }
		if !slices.Contains(Systems, system) {
			return nil, wrong("isn't a system it can have. Use windows, mac or linux")
		}
		if len(r.Build) == 0 {
			return nil, wrong("needs at least one command under build")
		}
		if r.GitHub != "" && !workflowName.MatchString(r.GitHub) {
			return nil, wrong("needs the name of a workflow under github, such as build.yml")
		}
		if system != "windows" && (len(r.CleanTest) > 0 || r.CleanNetwork) {
			return nil, wrong("can't have a cleanTest. Only windows can")
		}
		for _, tool := range r.Needs {
			if !slices.Contains(Tools, tool) || tool == "nsis" && system != "windows" {
				return nil, wrong(fmt.Sprintf("can't need %q. It can be go, node, wails or, for windows, nsis", tool))
			}
		}
		for _, command := range slices.Concat(r.Commands(), r.CleanTest) {
			if strings.TrimSpace(command) == "" || strings.ContainsAny(command, "\r\n\x00") {
				return nil, wrong("has a command that is empty or longer than one line")
			}
			// People allow what they see. Outside of ASCII there are signs that look like
			// nothing, or like another letter.
			if strings.ContainsFunc(command, func(c rune) bool { return c != '\t' && (c < ' ' || c > '~') }) {
				return nil, wrong("has a command with something other than plain English letters, numbers and signs. Put it in a script, and run that")
			}
		}
		if len(r.Files) == 0 {
			return nil, wrong("doesn't say which files to add to the release")
		}
		names := map[string]bool{}
		for path, name := range r.Files {
			if !filepath.IsLocal(filepath.FromSlash(path)) || strings.Count(path, "*") > 1 || strings.ContainsAny(path, "?[") {
				return nil, wrong("has a path that can't be used: " + path)
			}
			plain := strings.ReplaceAll(name, "{version}", "1.0.0")
			if !downloadName.MatchString(plain) {
				return nil, wrong(fmt.Sprintf("can't call a file %q. Use letters, numbers, dots, dashes and underscores", name))
			}
			if names[strings.ToLower(plain)] {
				return nil, wrong("has two files called " + name)
			}
			names[strings.ToLower(plain)] = true
		}
	}
	return found, nil
}

// Commands are all the commands that run on the computer itself, in order.
func (r Recipe) Commands() []string { return slices.Concat(r.Build, r.Test) }

// Key is different whenever anything that runs on a computer is. It is what somebody allows.
func (r Recipe) Key() string {
	r.GitHub, r.Needs = "", nil
	data, _ := json.Marshal(r)
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// Names lists what the files will be called.
func (r Recipe) Names(version string) []string {
	names := []string{}
	for _, name := range r.Files {
		names = append(names, strings.ReplaceAll(name, "{version}", version))
	}
	slices.Sort(names)
	return names
}

// Collect copies what the commands made from dir to a folder of its own, under the names
// that people will download. It returns their paths.
func (r Recipe) Collect(dir, to, version string) ([]string, error) {
	if err := os.MkdirAll(to, 0o700); err != nil {
		return nil, err
	}
	var files []string
	for path, name := range r.Files {
		path = strings.ReplaceAll(path, "{version}", version)
		found, err := find(dir, path)
		if err != nil {
			return nil, err
		}
		target := filepath.Join(to, strings.ReplaceAll(name, "{version}", version))
		if err := copyFile(found, target); err != nil {
			return nil, err
		}
		files = append(files, target)
	}
	slices.Sort(files)
	return files, nil
}

// find finds the one file that a path is about.
func find(dir, path string) (string, error) {
	folder, pattern := filepath.Split(filepath.FromSlash(path))
	if strings.Contains(folder, "*") {
		return "", fmt.Errorf("%s: only the name of a file can have a *, not its folder.", path)
	}
	folder = filepath.Join(dir, folder)
	var found []string
	entries, _ := os.ReadDir(folder)
	for _, e := range entries {
		if ok, _ := filepath.Match(pattern, e.Name()); ok || e.Name() == pattern {
			found = append(found, e.Name())
		}
	}
	switch len(found) {
	case 0:
		return "", fmt.Errorf("The commands finished, but there is no %s.", path)
	case 1:
	default:
		return "", fmt.Errorf("%s fits %d files: %s. It has to be one.", path, len(found), strings.Join(found, ", "))
	}
	file := filepath.Join(folder, found[0])
	if info, err := os.Stat(file); err != nil || !info.Mode().IsRegular() {
		return "", fmt.Errorf("%s is a folder. A release can only have files.", path)
	}
	return file, nil
}

func copyFile(from, to string) error {
	in, err := os.Open(from)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(to)
	if err != nil {
		return err
	}
	_, err = io.Copy(out, in)
	return errors.Join(err, out.Close())
}
