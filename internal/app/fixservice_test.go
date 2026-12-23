package app

import "testing"

func TestFixFor(t *testing.T) {
	yes, no := func(string) bool { return true }, func(string) bool { return false }
	licence := "You have not agreed to the Xcode license agreements. Please run 'sudo xcodebuild -license' from within a Terminal window to review and agree to the Xcode and Apple SDKs license agreements."
	for _, c := range []struct {
		goos, message string
		has           func(string) bool
		want          string
		run           bool
	}{
		{"darwin", licence, yes, "xcode-license", true},
		{"windows", licence, yes, "", false},
		{"darwin", "xcrun: error: invalid active developer path (/Library/Developer/CommandLineTools), missing xcrun at: /Library", yes, "mac-tools", true},
		{"darwin", "xcode-select: note: No developer tools were found, requesting install.", yes, "mac-tools", true},
		{"windows", "Git was not found. Install Git, then restart Slipstream.", yes, "windows-git", true},
		{"windows", "Git was not found. Install Git, then restart Slipstream.", no, "windows-git", false},
		{"windows", "Author identity unknown\n\n*** Please tell me who you are.\n\nRun\n", yes, "identity", true},
		{"darwin", "git-lfs filter-process: git-lfs: command not found", yes, "mac-lfs", true},
		{"darwin", "git-lfs filter-process: git-lfs: command not found", no, "", false},
		{"darwin", "fatal: not a git repository", yes, "", false},
		{"windows", sandboxOff, yes, "sandbox", true},
		{"darwin", sandboxOff, yes, "", false},
	} {
		f := fixFor(c.goos, c.message, c.has)
		if (f == nil) != (c.want == "") || f != nil && (f.ID != c.want || f.Run != c.run || f.Run && f.Command == "" && !f.Identity) {
			t.Errorf("%s, %.40q gave %+v", c.goos, c.message, f)
		}
	}
}

func TestSandboxResult(t *testing.T) {
	for code, want := range map[int]string{0: "done", 1223: "cancelled", 3010: "restart", 87: ""} {
		if got, err := sandboxResult(code); got != want || (err != nil) != (want == "") {
			t.Error(code, got, err)
		}
	}
}
