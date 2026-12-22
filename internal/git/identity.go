package git

import (
	"context"
	"errors"
	"os/exec"
	"strings"
)

// Works is whether Git runs at all. It returns what is wrong if not.
func Works(ctx context.Context) error {
	_, err := run(ctx, "", quickTimeout, "", "--version")
	return err
}

// HideWindow keeps a command from flashing up a console window.
func HideWindow(cmd *exec.Cmd) { hideWindow(cmd) }

// SetIdentity sets the name and email address for commits in every repository.
func SetIdentity(ctx context.Context, name, email string) error {
	name, email = strings.TrimSpace(name), strings.TrimSpace(email)
	if name == "" || strings.ContainsAny(name, "<>\r\n") {
		return errors.New("Enter your name, without < or >.")
	}
	if at := strings.Index(email, "@"); at < 1 || at == len(email)-1 || strings.ContainsAny(email, " <>\r\n") {
		return errors.New("Enter an email address, such as me@example.com.")
	}
	if _, err := run(ctx, "", quickTimeout, "", "config", "--global", "user.name", name); err != nil {
		return err
	}
	_, err := run(ctx, "", quickTimeout, "", "config", "--global", "user.email", email)
	return err
}
