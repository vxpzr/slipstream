package git

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"time"
)

var (
	shorthand = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9-]*/[A-Za-z0-9._-]+$`)
	scpLike   = regexp.MustCompile(`^[A-Za-z0-9._-]+@[A-Za-z0-9.-]+:[^:]`)
	scheme    = regexp.MustCompile(`^(https?|ssh|git|file)://`)
	phase     = regexp.MustCompile(`^(?:remote: )?([A-Z][a-z]+(?: [a-z]+)*):\s+(\d+)%`)
)

// CloneSource reads what someone might paste: an address, or just owner/name for
// GitHub. It returns the address to clone and a name for the folder.
func CloneSource(text string) (address, name string, err error) {
	address = strings.TrimSpace(text)
	if shorthand.MatchString(address) {
		address = "https://github.com/" + address
	}
	if !scheme.MatchString(address) && !scpLike.MatchString(address) {
		return "", "", errors.New("Enter an address such as https://github.com/owner/name, or just owner/name.")
	}
	name = strings.TrimSuffix(strings.TrimRight(address, "/"), ".git")
	name = name[strings.LastIndexAny(name, "/:\\")+1:]
	return address, name, nil
}

// Clone copies a repository into dir, which must be new or empty. If it fails or
// is cancelled, it leaves nothing behind.
func Clone(ctx context.Context, address, dir string, progress func(step string, percent int)) error {
	address, _, err := CloneSource(address)
	if err != nil {
		return err
	}
	entries, err := os.ReadDir(dir)
	isNew := errors.Is(err, os.ErrNotExist)
	if err != nil && !isNew {
		return fmt.Errorf("%s can't be used: it is not a folder.", dir)
	}
	if len(entries) > 0 {
		return fmt.Errorf("%s already has files in it. Choose another name or place.", dir)
	}
	parent := filepath.Dir(dir)
	if info, err := os.Stat(parent); err != nil || !info.IsDir() {
		return fmt.Errorf("The folder %s does not exist.", parent)
	}

	args := []string{"clone", "--progress", "--", address, dir}
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = parent
	cmd.WaitDelay = 3 * time.Second
	cmd.Env = environment(ctx, args[0])
	hideWindow(cmd)
	out := &progressReader{report: progress}
	cmd.Stderr = out
	err = cmd.Run()
	if err == nil {
		return nil
	}
	// Anything in there came from this clone, because it was new or empty before.
	if isNew {
		os.RemoveAll(dir)
	} else if left, _ := os.ReadDir(dir); len(left) > 0 {
		for _, e := range left {
			os.RemoveAll(filepath.Join(dir, e.Name()))
		}
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if errors.Is(err, exec.ErrNotFound) {
		return errors.New("Git was not found. Install Git, then restart Slipstream.")
	}
	message := strings.TrimSpace(strings.Join(out.said, "\n"))
	if message == "" {
		return err
	}
	if known := explain(message); known != message {
		return errors.New(known)
	}
	if strings.Contains(message, "not found") || strings.Contains(message, "could not read Username") {
		return errors.New("That repository could not be found, or you don't have access to it.")
	}
	return errors.New(message)
}

// progressReader picks progress out of what Git prints and keeps the rest.
type progressReader struct {
	report func(string, int)
	part   []byte
	said   []string
}

func (p *progressReader) Write(data []byte) (int, error) {
	p.part = append(p.part, data...)
	for {
		i := bytes.IndexAny(p.part, "\r\n")
		if i < 0 {
			if len(p.part) > 64<<10 {
				p.part = nil
			}
			return len(data), nil
		}
		line := strings.TrimSpace(string(p.part[:i]))
		p.part = p.part[i+1:]
		if m := phase.FindStringSubmatch(line); m != nil {
			n, _ := strconv.Atoi(m[2])
			p.report(m[1], n)
		} else if line != "" && !strings.HasPrefix(line, "Cloning into") && !strings.HasPrefix(line, "remote: ") {
			if p.said = append(p.said, line); len(p.said) > 20 {
				p.said = p.said[1:]
			}
		}
	}
}
