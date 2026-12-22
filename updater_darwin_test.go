package main

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestSwapApp(t *testing.T) {
	ctx, dir := context.Background(), t.TempDir()
	do := func(name string, args ...string) {
		t.Helper()
		if _, err := tool(ctx, name, args...); err != nil {
			t.Fatal(err)
		}
	}
	// build makes a small app that says which version it is.
	build := func(at, version string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Join(at, "Contents", "MacOS"), 0o755); err != nil {
			t.Fatal(err)
		}
		do("/bin/cp", "/usr/bin/true", filepath.Join(at, "Contents", "MacOS", "slipstream"))
		plist := `<?xml version="1.0" encoding="UTF-8"?><plist version="1.0"><dict><key>CFBundleExecutable</key><string>slipstream</string><key>CFBundleIdentifier</key><string>io.github.vxpzr.slipstream</string><key>CFBundleShortVersionString</key><string>` + version + `</string></dict></plist>`
		if err := os.WriteFile(filepath.Join(at, "Contents", "Info.plist"), []byte(plist), 0o644); err != nil {
			t.Fatal(err)
		}
		do("/usr/bin/codesign", "--force", "--sign", "-", at)
	}
	apps := filepath.Join(dir, "Applications")
	app := filepath.Join(apps, "Slipstream.app")
	build(app, "1.0.0")
	image := func(name string, change func(app string)) string {
		t.Helper()
		source := filepath.Join(dir, name)
		build(filepath.Join(source, "Slipstream.app"), "2.0.0")
		change(filepath.Join(source, "Slipstream.app"))
		dmg := source + ".dmg"
		do("/usr/bin/hdiutil", "create", "-quiet", "-volname", "Test", "-srcfolder", source, dmg)
		return dmg
	}
	has := func(version string) {
		t.Helper()
		if text, err := os.ReadFile(filepath.Join(app, "Contents", "Info.plist")); err != nil || !strings.Contains(string(text), version) {
			t.Errorf("the app is not version %s: %v", version, err)
		}
	}
	entries := func() int {
		found, _ := os.ReadDir(apps)
		return len(found)
	}

	good := image("good", func(string) {})
	broken := image("broken", func(app string) {
		if err := os.WriteFile(filepath.Join(app, "Contents", "Info.plist"), []byte("changed"), 0o644); err != nil {
			t.Fatal(err)
		}
	})
	if err := swapApp(ctx, broken, app, "2.0.0"); err == nil {
		t.Error("accepted an app that was changed after signing")
	}
	if err := swapApp(ctx, good, app, "3.0.0"); err == nil {
		t.Error("accepted a different version from the one announced")
	}
	has("1.0.0")
	if n := entries(); n != 1 {
		t.Errorf("a failed update left %d things behind", n-1)
	}
	if err := swapApp(ctx, good, app, "2.0.0"); err != nil {
		t.Fatal(err)
	}
	has("2.0.0")
	if n := entries(); n != 2 {
		t.Errorf("the old copy should wait beside the new one, but there are %d things", n)
	}
}
