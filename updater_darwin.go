package main

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/unix"
)

// stagingName starts the folder beside the app where the new copy is prepared. After the
// swap it holds the old one, which is still running, until the next start.
const stagingName = ".slipstream-update-"

// updateFile is the download that holds this app, or nothing if there is none for this Mac.
func updateFile() string {
	if runtime.GOARCH != "arm64" {
		return ""
	}
	return "Slipstream-Mac-Apple-Silicon.dmg"
}

// installedApp is the .app this runs from, if it is in an Applications folder. One that
// was opened straight from the DMG or from Downloads isn't installed.
func installedApp() string {
	self, err := os.Executable()
	if err != nil {
		return ""
	}
	bundle, inside := strings.CutSuffix(filepath.Dir(self), ".app/Contents/MacOS")
	if !inside {
		return ""
	}
	home, _ := os.UserHomeDir()
	for _, folder := range []string{"/Applications/", home + "/Applications/"} {
		if strings.HasPrefix(bundle, folder) {
			return bundle + ".app"
		}
	}
	return ""
}

func canUpdate() bool {
	app := installedApp()
	return app != "" && updateFile() != "" && unix.Access(app, unix.W_OK) == nil && unix.Access(filepath.Dir(app), unix.W_OK) == nil
}

func putInPlace(ctx context.Context, dmg, version string) error {
	return swapApp(ctx, dmg, installedApp(), version)
}

// swapApp replaces what is inside app with the one in the DMG. The two change places in a
// single step, so there is a whole app there at every moment, and nothing changes if this
// fails. The .app folder itself stays, because the Dock would follow it if it moved.
func swapApp(ctx context.Context, dmg, app, version string) (err error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Minute)
	defer cancel()

	staging, err := os.MkdirTemp(filepath.Dir(app), stagingName)
	if err != nil {
		return err
	}
	defer func() {
		if err != nil {
			os.RemoveAll(staging)
		}
	}()
	next := filepath.Join(staging, filepath.Base(app))
	if err := copyFromImage(ctx, dmg, next); err != nil {
		return err
	}
	if _, err := tool(ctx, "/usr/bin/codesign", "--verify", "--deep", "--strict", next); err != nil {
		return err
	}
	for key, want := range map[string]string{"CFBundleShortVersionString": version, "CFBundleIdentifier": "io.github.vxpzr.slipstream"} {
		got, err := tool(ctx, "/usr/libexec/PlistBuddy", "-c", "Print :"+key, filepath.Join(next, "Contents", "Info.plist"))
		if err != nil {
			return err
		}
		if got != want {
			return fmt.Errorf("the new app has %s %q, not %q", key, got, want)
		}
	}
	if err := unix.RenamexNp(filepath.Join(next, "Contents"), filepath.Join(app, "Contents"), unix.RENAME_SWAP); err != nil {
		return err
	}
	// macOS remembers an app's details until its date changes.
	now := time.Now()
	if err := os.Chtimes(app, now, now); err != nil {
		log.Printf("update: %v", err)
	}
	return nil
}

func copyFromImage(ctx context.Context, dmg, to string) error {
	mount, err := os.MkdirTemp("", "slipstream-image-")
	if err != nil {
		return err
	}
	defer os.Remove(mount) // only ever an empty folder once the image is gone
	if _, err := tool(ctx, "/usr/bin/hdiutil", "attach", "-nobrowse", "-readonly", "-noautoopen", "-mountpoint", mount, dmg); err != nil {
		return err
	}
	defer func() {
		// Even if the update was cancelled, don't leave the image open.
		if _, err := tool(context.Background(), "/usr/bin/hdiutil", "detach", "-force", mount); err != nil {
			log.Printf("update: %v", err)
		}
	}()
	_, err = tool(ctx, "/usr/bin/ditto", filepath.Join(mount, "Slipstream.app"), to)
	return err
}

func tool(ctx context.Context, name string, args ...string) (string, error) {
	out, err := exec.CommandContext(ctx, name, args...).CombinedOutput()
	text := strings.TrimSpace(string(out))
	if err != nil {
		return "", fmt.Errorf("%s: %w: %s", filepath.Base(name), err, text)
	}
	return text, nil
}

// startNew leaves a small script behind, which opens the version now in place once this
// one has closed. If the two were ever open together, the Dock would show an icon for each.
func startNew() error {
	app := installedApp()
	if app == "" {
		return errors.New("the app is not installed")
	}
	const script = `pid=$1; shift
for i in $(seq 200); do kill -0 "$pid" 2> /dev/null || break; sleep 0.05; done
sleep 0.2
exec /usr/bin/open -n "$@" --args --restarted "$pid"`
	args := []string{"-c", script, "sh", strconv.Itoa(os.Getpid())}
	if dir := os.Getenv("SLIPSTREAM_CONFIG_DIR"); dir != "" {
		args = append(args, "--env", "SLIPSTREAM_CONFIG_DIR="+dir)
	}
	cmd := exec.Command("/bin/sh", append(args, app)...)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true} // so it outlives this app
	return cmd.Start()
}

// clearOldCopies removes what earlier updates moved aside.
func clearOldCopies() {
	app := installedApp()
	if app == "" {
		return
	}
	old, _ := filepath.Glob(filepath.Join(filepath.Dir(app), stagingName+"*"))
	for _, folder := range old {
		if err := os.RemoveAll(folder); err != nil {
			log.Printf("old copy: %v", err)
		}
	}
}
