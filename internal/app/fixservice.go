package app

import (
	"context"
	"errors"
	"fmt"
	"os/exec"
	"regexp"
	"runtime"
	"strings"
	"time"

	"github.com/vxpzr/slipstream/internal/git"
)

// FixService knows a few problems that a command can fix, and can run it for the user.
// Every command is written here. None is ever taken from an error message.
type FixService struct {
	accounts *AccountService
}

// Fix is one problem, and what to do about it.
type Fix struct {
	ID      string `json:"id"`
	Title   string `json:"title"`
	Text    string `json:"text"`
	Note    string `json:"note"`    // what will happen when it runs
	Command string `json:"command"` // for the user to run instead
	Shell   string `json:"shell"`   // where they would
	Run     bool   `json:"run"`     // whether Slipstream can run it
	Label   string `json:"label"`   // on the button that does
	Link    string `json:"link"`
	Page    string `json:"page"` // what the link is
	// Identity is set when the command needs the user's name and email address.
	Identity bool   `json:"identity"`
	Name     string `json:"name"`
}

func shellName(goos string) string {
	if goos == "windows" {
		return "PowerShell"
	}
	return "Terminal"
}

var (
	noLicence   = regexp.MustCompile(`(?i)not agreed to the Xcode license`)
	noDevTools  = regexp.MustCompile(`(?i)no developer tools were found|invalid active developer path|xcode-select --install`)
	noGit       = regexp.MustCompile(`Git was not found`)
	noIdentity  = regexp.MustCompile(`Please tell me who you are|empty ident name|unable to auto-detect email address`)
	noLargeFile = regexp.MustCompile(`git-lfs: (command )?not found|'lfs' is not a git command`)
)

// fixFor finds the fix for an error on one kind of system. has is whether a program is there.
func fixFor(goos, message string, has func(string) bool) *Fix {
	mac, windows := goos == "darwin", goos == "windows"
	f := &Fix{Shell: shellName(goos), Label: "Run it for me", Run: true}
	switch {
	case mac && noLicence.MatchString(message):
		f.ID, f.Title = "xcode-license", "Accept Apple's Xcode licence"
		f.Text = "Git on this Mac comes with Xcode, and it won't work until you accept Apple's licence. This often happens after Xcode updates."
		f.Note = "Running this accepts the licence for you. macOS asks for your password, which Slipstream never sees."
		f.Command, f.Label = "sudo xcodebuild -license accept", "Accept and run it"
		f.Link, f.Page = "https://www.apple.com/legal/sla/docs/xcode.pdf", "Read the licence"
	case mac && (noDevTools.MatchString(message) || noGit.MatchString(message)):
		f.ID, f.Title = "mac-tools", "Install Apple's developer tools"
		f.Text = "Slipstream needs Git, which comes with Apple's Command Line Tools."
		f.Note = "Apple's own window opens and does the rest. It can take a few minutes."
		f.Command = "xcode-select --install"
	case windows && noGit.MatchString(message):
		f.ID, f.Title = "windows-git", "Install Git"
		f.Text = "Slipstream needs Git, and it isn't on this computer."
		f.Command = "winget install --id Git.Git --exact --source winget --accept-package-agreements --accept-source-agreements"
		f.Note = "This downloads Git for Windows with Microsoft's winget and accepts their terms. Windows may ask for permission."
		f.Link, f.Page = "https://git-scm.com/downloads/win", "Download it yourself"
		if !has("winget") {
			f.Run, f.Command, f.Note = false, "", "Download it from Git's website, install it, then try again."
			f.Page = "Open the download page"
		}
	case windows && message == sandboxOff:
		f.ID, f.Title = "sandbox", "Turn on Windows Sandbox"
		f.Text = "It is a clean Windows in a window, which forgets everything when it closes. Slipstream tests releases in it, so you see what people get who have never had your app."
		f.Note = "It is part of Windows, and needs about 1 GB of space. Windows asks for permission first, and may need a restart afterwards."
		f.Command, f.Label = `Enable-WindowsOptionalFeature -Online -All -FeatureName "Containers-DisposableClientVM"`, "Turn it on"
		f.Shell = "PowerShell as an administrator"
		f.Link, f.Page = "https://learn.microsoft.com/windows/security/application-security/application-isolation/windows-sandbox/", "About Windows Sandbox"
	case noIdentity.MatchString(message):
		f.ID, f.Title, f.Identity = "identity", "Tell Git who you are", true
		f.Text = "Git puts a name and an email address on every commit, and it doesn't have yours yet."
		f.Note = "Anyone who can see a repository can see these. GitHub shows a private address you can use under Settings, Emails."
		f.Link, f.Page = "https://github.com/settings/emails", "Find my private address"
	case mac && noLargeFile.MatchString(message) && has("brew"):
		f.ID, f.Title = "mac-lfs", "Install Git LFS"
		f.Text = "This repository keeps its large files with Git LFS, which isn't on this Mac."
		f.Note = "This downloads Git LFS with Homebrew."
		f.Command = "brew install git-lfs"
	default:
		return nil
	}
	return f
}

const sandboxOff = "Windows Sandbox is off"

// Sandbox is how to turn on Windows Sandbox.
func (s *FixService) Sandbox() *Fix { return s.Find(sandboxOff) }

// turnOnSandbox asks Windows for permission, and has it add the feature. Its answers are
// numbers: 1223 is that the user said no, and 3010 that it needs a restart.
const turnOnSandbox = `$i = New-Object Diagnostics.ProcessStartInfo "$env:windir\System32\dism.exe", '/online /enable-feature /featurename:Containers-DisposableClientVM /all /norestart /quiet'
$i.Verb = 'runas'; $i.UseShellExecute = $true; $i.WindowStyle = 'Hidden'
try { $p = [Diagnostics.Process]::Start($i) } catch { exit $_.Exception.InnerException.NativeErrorCode }
$p.WaitForExit(); exit $p.ExitCode`

func sandboxResult(code int) (string, error) {
	switch code {
	case 0:
		return "done", nil
	case 1223:
		return "cancelled", nil
	case 3010:
		return "restart", nil
	}
	return "", fmt.Errorf("Windows couldn't turn it on (error %d). Try it in Settings, under Optional features, More Windows features.", code)
}

func hasProgram(name string) bool {
	_, err := exec.LookPath(name)
	return err == nil
}

// Find returns the fix for an error, or nothing if there is none.
func (s *FixService) Find(message string) *Fix {
	f := fixFor(runtime.GOOS, message, hasProgram)
	if f != nil && f.Identity {
		if account, err := s.accounts.Current(); err == nil && account != nil {
			if f.Name = account.Name; f.Name == "" {
				f.Name = account.Login
			}
		}
	}
	return f
}

// Check looks for trouble with Git itself.
func (s *FixService) Check(ctx context.Context) *Fix {
	if err := git.Works(ctx); err != nil {
		return s.Find(err.Error())
	}
	return nil
}

// Run does a fix. It returns done, started if another window has taken over, restart if
// the computer has to do that first, or cancelled if the user said no to the system.
func (s *FixService) Run(ctx context.Context, id, name, email string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Minute)
	defer cancel()
	switch runtime.GOOS + " " + id {
	case "darwin xcode-license":
		// macOS shows its own password window for this.
		err := runFix(ctx, "/usr/bin/osascript", "-e", `do shell script "/usr/bin/xcodebuild -license accept" with administrator privileges`)
		if err != nil && strings.Contains(err.Error(), "-128") {
			return "cancelled", nil
		}
		if err != nil {
			return "", err
		}
	case "darwin mac-tools":
		if err := runFix(ctx, "/usr/bin/xcode-select", "--install"); err != nil && !strings.Contains(err.Error(), "already") {
			return "", err
		}
		return "started", nil
	case "darwin mac-lfs":
		if err := runFix(ctx, "brew", "install", "git-lfs"); err != nil {
			return "", err
		}
		return "done", nil
	case "windows windows-git":
		if err := runFix(ctx, "winget", "install", "--id", "Git.Git", "--exact", "--source", "winget",
			"--accept-package-agreements", "--accept-source-agreements", "--disable-interactivity"); err != nil {
			return "", err
		}
		findTools()
	case "windows sandbox":
		cmd := exec.CommandContext(ctx, "powershell.exe", "-NoProfile", "-NonInteractive", "-Command", turnOnSandbox)
		git.HideWindow(cmd)
		err := cmd.Run()
		var exit *exec.ExitError
		if err != nil && !errors.As(err, &exit) {
			return "", err
		}
		return sandboxResult(cmd.ProcessState.ExitCode())
	default:
		if id != "identity" {
			return "", errors.New("Slipstream can't run that here.")
		}
		return "done", git.SetIdentity(ctx, name, email)
	}
	if err := git.Works(ctx); err != nil {
		return "", fmt.Errorf("It ran, but Git still doesn't work. %w", err)
	}
	return "done", nil
}

func runFix(ctx context.Context, program string, args ...string) error {
	cmd := exec.CommandContext(ctx, program, args...)
	git.HideWindow(cmd)
	out, err := cmd.CombinedOutput()
	if err == nil {
		return nil
	}
	// Installers print a lot. What went wrong comes last.
	lines := strings.FieldsFunc(strings.TrimSpace(string(out)), func(r rune) bool { return r == '\n' || r == '\r' })
	if len(lines) == 0 {
		return err
	}
	return errors.New(strings.TrimSpace(strings.Join(lines[max(0, len(lines)-3):], "\n")))
}
