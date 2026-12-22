package main

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"sync"
	"syscall"
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// UpdateService keeps an installed copy up to date. The new version is put in place
// while the app runs. It is used from the next start, or when someone clicks to restart.
type UpdateService struct {
	app     *application.App
	window  *application.WebviewWindow
	resumed *Handoff // set when this copy was started by a restart

	checking sync.Mutex // one check at a time
	mu       sync.Mutex
	state    UpdateState
}

type UpdateState struct {
	// Empty, checking, current, available, downloading, installing, ready or problem.
	// Available is for a copy that can't update itself.
	Step    string `json:"step"`
	Version string `json:"version"`
	Percent int    `json:"percent"`
}

// Handoff is what a restart passes on, so the app comes back as it was.
type Handoff struct {
	Repo      string `json:"repo"`
	Page      string `json:"page"` // what the interface wants back, in its own form
	X         int    `json:"x"`
	Y         int    `json:"y"`
	Width     int    `json:"width"`
	Height    int    `json:"height"`
	Maximised bool   `json:"maximised"`
}

func (s *UpdateService) State() UpdateState {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.state
}

func (s *UpdateService) set(state UpdateState) UpdateState {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.state = state
	return state
}

// Check looks for a newer version and, in an installed copy, puts it in place.
func (s *UpdateService) Check(ctx context.Context) UpdateState {
	s.checking.Lock()
	defer s.checking.Unlock()
	if state := s.State(); state.Step == "ready" {
		return state
	}
	s.set(UpdateState{Step: "checking"})
	found, err := latestRelease(ctx)
	if err != nil {
		log.Printf("update check: %v", err)
		return s.set(UpdateState{Step: "problem"})
	}
	if found == nil || !newerThan(found.version, appVersion()) {
		return s.set(UpdateState{Step: "current"})
	}
	if !canUpdate() {
		return s.set(UpdateState{Step: "available", Version: found.version})
	}
	if err := s.install(ctx, found); err != nil {
		log.Printf("update to %s: %v", found.version, err)
		if errors.Is(err, fs.ErrPermission) {
			return s.set(UpdateState{Step: "available", Version: found.version})
		}
		return s.set(UpdateState{Step: "problem", Version: found.version})
	}
	return s.set(UpdateState{Step: "ready", Version: found.version})
}

func (s *UpdateService) install(ctx context.Context, found *release) error {
	dir, err := os.MkdirTemp("", "slipstream-update-")
	if err != nil {
		return err
	}
	defer os.RemoveAll(dir)
	file, err := found.download(ctx, dir, func(percent int) {
		s.set(UpdateState{Step: "downloading", Version: found.version, Percent: percent})
	})
	if err != nil {
		return err
	}
	s.set(UpdateState{Step: "installing", Version: found.version, Percent: 100})
	return putInPlace(ctx, file, found.version)
}

// Restart closes the app and opens the version that is now in place.
func (s *UpdateService) Restart(state Handoff) error {
	if s.window != nil {
		state.Maximised = s.window.IsMaximised()
		bounds := s.window.Bounds()
		state.X, state.Y, state.Width, state.Height = bounds.X, bounds.Y, bounds.Width, bounds.Height
	}
	if err := saveConfig("restart.json", state); err != nil {
		log.Printf("restart: %v", err)
	}
	if err := startNew(); err != nil {
		log.Printf("restart: %v", err)
		return errors.New("Slipstream couldn't restart. Close it and open it again to finish updating.")
	}
	s.app.Quit()
	return nil
}

// Resumed is how the app was before it restarted. It is nil after a normal start.
func (s *UpdateService) Resumed() *Handoff { return s.resumed }

// takeHandoff waits for the old copy to finish closing, then picks up where it was.
func takeHandoff(pid string) *Handoff {
	if id, err := strconv.Atoi(pid); err == nil {
		waitForExit(id, 10*time.Second)
	}
	waitForBrowser(5 * time.Second)
	file := configFile("restart.json")
	data, err := os.ReadFile(file)
	os.Remove(file)
	state := &Handoff{}
	if err == nil {
		err = json.Unmarshal(data, state)
	}
	if err != nil {
		log.Printf("restart: %v", err)
	}
	return state
}

func waitForExit(pid int, limit time.Duration) {
	process, err := os.FindProcess(pid)
	if err != nil {
		return // already gone
	}
	if runtime.GOOS != "windows" {
		// Only a parent can wait for a process there, so ask whether it still exists.
		for end := time.Now().Add(limit); process.Signal(syscall.Signal(0)) == nil && time.Now().Before(end); {
			time.Sleep(50 * time.Millisecond)
		}
		return
	}
	done := make(chan struct{})
	go func() {
		process.Wait()
		close(done)
	}()
	select {
	case <-done:
	case <-time.After(limit):
	}
}

// waitForBrowser waits until the old copy's browser part has let go of its files. It
// holds this one open for as long as it runs, and the new copy can't share them.
func waitForBrowser(limit time.Duration) {
	base, err := os.UserConfigDir()
	if err != nil {
		return
	}
	lock := filepath.Join(base, appFile, "EBWebView", "lockfile")
	for end := time.Now().Add(limit); exists(lock) && time.Now().Before(end); {
		time.Sleep(50 * time.Millisecond)
	}
}
