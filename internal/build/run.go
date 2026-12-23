package build

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"strings"
	"sync"
	"time"
)

const maxLine = 4000

// Run runs one command of a recipe in dir, the way a terminal would, and hands on each
// line it prints. When it ends or ctx is cancelled, everything it started is stopped too.
func Run(ctx context.Context, dir, command string, env []string, print func(line string)) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	cmd := shell(command)
	cmd.Dir = dir
	cmd.Env = append(os.Environ(), env...)
	out := &lines{print: print}
	cmd.Stdout, cmd.Stderr = out, out // one writer, so their lines stay in order
	cmd.WaitDelay = 2 * time.Second
	stop, err := startTree(cmd)
	if err != nil {
		return fmt.Errorf("The command could not be started: %w", err)
	}
	finished := make(chan struct{})
	var stopper sync.WaitGroup
	stopper.Go(func() {
		select {
		case <-ctx.Done():
			stop()
		case <-finished:
		}
	})
	err = cmd.Wait()
	close(finished)
	stopper.Wait()
	stop() // whatever it left running in the background
	out.flush()
	if ctx.Err() != nil {
		return ctx.Err()
	}
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		return fmt.Errorf("It ended with code %d.", exit.ExitCode())
	}
	if errors.Is(err, exec.ErrWaitDelay) {
		return nil // it was done, but something in the background kept the output open
	}
	return err
}

var colours = regexp.MustCompile(`\x1b(\[[0-9;?]*[A-Za-z]|\][^\x07\x1b]*(\x07|\x1b\\))`)

// lines splits what a program prints into lines without colours. A line that draws over
// itself, as progress bars do, is given as it was in the end.
type lines struct {
	print func(string)
	mu    sync.Mutex
	part  []byte
}

func (l *lines) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.part = append(l.part, p...)
	for {
		i := bytes.IndexByte(l.part, '\n')
		if i < 0 {
			if len(l.part) > 16*maxLine {
				l.part = append([]byte(nil), l.part[len(l.part)-maxLine:]...)
			}
			return len(p), nil
		}
		l.say(l.part[:i])
		l.part = l.part[i+1:]
	}
}

func (l *lines) say(line []byte) {
	line = bytes.TrimRight(line, "\r")
	line = line[bytes.LastIndexByte(line, '\r')+1:]
	text := colours.ReplaceAllString(strings.ToValidUTF8(string(line), "?"), "")
	if len(text) > maxLine {
		text = strings.ToValidUTF8(text[:maxLine], "") + "…"
	}
	l.print(text)
}

func (l *lines) flush() {
	l.mu.Lock()
	defer l.mu.Unlock()
	if len(l.part) > 0 {
		l.say(l.part)
		l.part = nil
	}
}
