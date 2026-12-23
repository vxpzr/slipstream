//go:build !windows

package build

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
)

func shell(command string) *exec.Cmd {
	cmd := exec.Command("/bin/sh", "-c", command)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	return cmd
}

const marker = "slipstream-path:"

// Path is where the commands find their programs. An app that is opened from Finder isn't
// told what the user added in their shell, so this asks the shell.
func Path() string {
	pathLock.Lock()
	defer pathLock.Unlock()
	if knownPath == "" {
		knownPath = askPath()
	}
	return knownPath
}

var (
	pathLock  sync.Mutex
	knownPath string
)

// ForgetPath makes Path ask again, for when something was installed.
func ForgetPath() {
	pathLock.Lock()
	defer pathLock.Unlock()
	knownPath = ""
}

func askPath() string {
	path := os.Getenv("PATH")
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if name := os.Getenv("SHELL"); runtime.GOOS == "darwin" && name != "" {
		cmd := exec.CommandContext(ctx, name, "-ilc", `printf '\n`+marker+`%s\n' "$PATH"`)
		cmd.WaitDelay = time.Second
		out, _ := cmd.Output()
		for line := range strings.SplitSeq(string(out), "\n") {
			if found, ok := strings.CutPrefix(line, marker); ok && found != "" {
				path = found + ":" + path
			}
		}
	}
	// Go's own places. Its installer only tells shells that are opened later.
	if home, err := os.UserHomeDir(); err == nil && runtime.GOOS == "darwin" {
		path += ":/usr/local/go/bin:" + filepath.Join(home, "go", "bin")
	}
	return path
}

// startTree starts a program in a group, which everything it starts belongs to as well.
func startTree(cmd *exec.Cmd) (stop func(), err error) {
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	group := -cmd.Process.Pid
	return sync.OnceFunc(func() { _ = syscall.Kill(group, syscall.SIGKILL) }), nil
}

// KeepAwake stops the computer from going to sleep by itself until it is told to let go.
func KeepAwake() (letGo func()) {
	if runtime.GOOS != "darwin" {
		return func() {}
	}
	// It ends by itself when Slipstream does.
	cmd := exec.Command("/usr/bin/caffeinate", "-i", "-w", strconv.Itoa(os.Getpid()))
	if cmd.Start() != nil {
		return func() {}
	}
	return sync.OnceFunc(func() {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	})
}
