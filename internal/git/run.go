// Package git drives the user's own Git installation, so their hooks, commit
// signing, credentials and config all keep working.
package git

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"time"
)

const (
	quickTimeout = time.Minute
	slowTimeout  = 10 * time.Minute // network calls, and commits that run hooks
	maxOutput    = 32 << 20
)

// Repo is a working tree on disk. The zero value is not usable; call Open.
type Repo struct {
	Path   string
	gitDir string
	// write keeps our own commands from fighting over Git's index lock.
	write sync.Mutex
	// timing is held while the timeline is being written. Take it before write.
	timing sync.Mutex
}

// cappedBuffer keeps the first maxOutput bytes and drops the rest, so a huge
// diff cannot exhaust memory.
type cappedBuffer struct {
	bytes.Buffer
	truncated bool
}

func (b *cappedBuffer) Write(p []byte) (int, error) {
	n := len(p)
	if room := maxOutput - b.Len(); n > room {
		b.truncated = true
		p = p[:max(room, 0)]
	}
	b.Buffer.Write(p)
	return n, nil
}

type result struct {
	out       string
	truncated bool
}

// Error is a failed Git command, with Git's own explanation.
type Error struct {
	Args   []string
	Code   int
	Stderr string
}

func (e *Error) Error() string {
	if e.Stderr != "" {
		return e.Stderr
	}
	return fmt.Sprintf("git %s failed (exit code %d)", strings.Join(e.Args, " "), e.Code)
}

func run(ctx context.Context, dir string, timeout time.Duration, stdin string, args ...string) (result, error) {
	return runWith(ctx, "git", dir, timeout, stdin, args...)
}

type envKey struct{}

// withEnv sets environment variables for the Git commands run with a context.
func withEnv(ctx context.Context, vars ...string) context.Context {
	return context.WithValue(ctx, envKey{}, vars)
}

func environment(ctx context.Context, command string) []string {
	literal := "1" // a file named "*.go" means that file
	if command == "stash" {
		literal = "0" // stash uses a pattern of its own to clear away new files
	}
	extra, _ := ctx.Value(envKey{}).([]string)
	return append(append(append(os.Environ(), signIn(ctx, command)...),
		"GIT_TERMINAL_PROMPT=0", // there is no terminal to answer in
		"GIT_OPTIONAL_LOCKS=0",  // background reads must not block the user's own commands
		"GIT_LITERAL_PATHSPECS="+literal,
		"GIT_EDITOR=:", // keep the messages Git suggests, because there is no editor to show
		"GIT_SEQUENCE_EDITOR=:",
		"LC_ALL=C",
	), extra...)
}

func runWith(ctx context.Context, program, dir string, timeout time.Duration, stdin string, args ...string) (result, error) {
	var out cappedBuffer
	err := runTo(ctx, program, dir, timeout, stdin, &out, args...)
	return result{out: out.String(), truncated: out.truncated}, err
}

// runTo is runWith for output that is too big to keep.
func runTo(ctx context.Context, program, dir string, timeout time.Duration, stdin string, out io.Writer, args ...string) error {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()

	cmd := exec.CommandContext(ctx, program, args...)
	cmd.Dir = dir
	cmd.WaitDelay = 2 * time.Second
	cmd.Env = environment(ctx, args[0])
	hideWindow(cmd)
	if stdin != "" {
		cmd.Stdin = strings.NewReader(stdin)
	}
	var stderr cappedBuffer
	cmd.Stdout, cmd.Stderr = out, &stderr

	err := cmd.Run()
	if err == nil {
		return nil
	}
	if errors.Is(err, exec.ErrNotFound) {
		return errors.New("Git was not found. Install Git, then restart Slipstream.")
	}
	if ctx.Err() == context.DeadlineExceeded {
		return fmt.Errorf("git %s took too long and was stopped", args[0])
	}
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		msg := strings.TrimSpace(stderr.String())
		if kept, ok := out.(*cappedBuffer); ok && msg == "" {
			msg = strings.TrimSpace(kept.String()) // e.g. "nothing to commit" goes to stdout
		}
		return &Error{Args: args, Code: exit.ExitCode(), Stderr: explain(msg)}
	}
	return err
}

// directGit is the program behind Git for Windows' launcher. Skipping the launcher
// saves starting a second process on every read. Commands that change things still
// use the launcher, because it sets up the environment that hooks rely on.
var directGit = sync.OnceValue(func() string {
	if runtime.GOOS != "windows" {
		return "git"
	}
	res, err := run(context.Background(), "", quickTimeout, "", "--exec-path")
	if err != nil {
		return "git"
	}
	path := filepath.Join(strings.TrimSpace(res.out), "git.exe")
	if _, err := os.Stat(path); err != nil {
		return "git"
	}
	return path
})

func (r *Repo) read(ctx context.Context, args ...string) (result, error) {
	return runWith(ctx, directGit(), r.Path, quickTimeout, "", args...)
}

func (r *Repo) change(ctx context.Context, timeout time.Duration, stdin string, args ...string) error {
	r.write.Lock()
	defer r.write.Unlock()
	_, err := run(ctx, r.Path, timeout, stdin, args...)
	return err
}

// Open finds the repository that contains path.
func Open(ctx context.Context, path string) (*Repo, error) {
	info, err := os.Stat(path)
	if err != nil {
		return nil, fmt.Errorf("%s could not be opened", path)
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("%s is not a folder", path)
	}
	res, err := run(ctx, path, quickTimeout, "", "rev-parse", "--show-toplevel", "--absolute-git-dir")
	if err != nil {
		if strings.Contains(err.Error(), "not a git repository") {
			return nil, fmt.Errorf("%s is not a Git repository", path)
		}
		return nil, err
	}
	lines := strings.Split(strings.TrimRight(res.out, "\r\n"), "\n")
	if len(lines) != 2 {
		return nil, fmt.Errorf("%s has no working files to show", path)
	}
	return &Repo{Path: strings.TrimSpace(lines[0]), gitDir: strings.TrimSpace(lines[1])}, nil
}
