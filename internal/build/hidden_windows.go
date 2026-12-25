package build

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"golang.org/x/sys/windows"
)

// Newer versions of Windows Sandbox come with a command, wsb, that starts one without a
// window. Programs only get a desktop in there once somebody signs in, though, and that
// opens the window. So this hides it as soon as it is there.

var (
	user32              = windows.NewLazySystemDLL("user32.dll")
	showWindow          = user32.NewProc("ShowWindow")
	setForegroundWindow = user32.NewProc("SetForegroundWindow")
)

type hiddenWindow struct {
	id   string
	mu   sync.Mutex
	show bool
	seen []windows.HWND // that were hidden
	quit chan struct{}
	once sync.Once
}

func wsb(ctx context.Context, args ...string) (string, error) {
	base, err := windows.KnownFolderPath(windows.FOLDERID_LocalAppData, 0)
	if err != nil {
		return "", err
	}
	ctx, cancel := context.WithTimeout(ctx, time.Minute)
	defer cancel()
	cmd := exec.CommandContext(ctx, filepath.Join(base, "Microsoft", "WindowsApps", "wsb.exe"), args...)
	cmd.SysProcAttr = &syscall.SysProcAttr{HideWindow: true, CreationFlags: windows.CREATE_NO_WINDOW}
	cmd.WaitDelay = time.Second
	var out, problem bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &problem
	if err := cmd.Run(); err != nil && !errors.Is(err, exec.ErrWaitDelay) {
		return "", fmt.Errorf("wsb %s: %w %s", args[0], err, strings.TrimSpace(problem.String()+out.String()))
	}
	return out.String(), nil
}

func hiddenSandbox(ctx context.Context, file string) (*hiddenWindow, error) {
	about, err := os.ReadFile(file)
	if err != nil {
		return nil, err
	}
	out, err := wsb(ctx, "start", "--raw", "--config", string(about))
	if err != nil {
		return nil, err
	}
	var started struct{ Id string }
	if err := json.Unmarshal([]byte(out), &started); err != nil || started.Id == "" {
		return nil, fmt.Errorf("wsb start said %q", out)
	}
	w := &hiddenWindow{id: started.Id, quit: make(chan struct{})}
	go w.watch()
	if _, err := wsb(ctx, "connect", "--id", w.id); err != nil {
		w.Close()
		return nil, err
	}
	return w, nil
}

// watch hides the window whenever it appears, which it does a few times at first. No other
// Sandbox was open, so every window of that program is this one's.
func (w *hiddenWindow) watch() {
	begun := time.Now()
	var ids []uint32
	var looked time.Time
	for {
		if time.Since(looked) > 50*time.Millisecond {
			ids, looked = programs("windowssandboxremotesession"), time.Now()
		}
		if len(ids) > 0 {
			w.hide(ids)
		}
		wait := 5 * time.Millisecond
		if time.Since(begun) > 20*time.Second {
			wait = 100 * time.Millisecond
		}
		select {
		case <-w.quit:
			return
		case <-time.After(wait):
		}
	}
}

// Windows can only keep so many callbacks, so there is one for all.
var (
	eachWindow = syscall.NewCallback(func(window windows.HWND, _ uintptr) uintptr {
		if windows.IsWindowVisible(window) {
			visible = append(visible, window)
		}
		return 1
	})
	visible     []windows.HWND
	visibleLock sync.Mutex
)

func (w *hiddenWindow) hide(ids []uint32) {
	visibleLock.Lock()
	visible = nil
	_ = windows.EnumWindows(eachWindow, nil)
	all := visible
	visibleLock.Unlock()
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.show {
		return
	}
	for _, window := range all {
		var id uint32
		if _, err := windows.GetWindowThreadProcessId(window, &id); err == nil && slices.Contains(ids, id) {
			_, _, _ = showWindow.Call(uintptr(window), windows.SW_HIDE)
			if !slices.Contains(w.seen, window) {
				w.seen = append(w.seen, window)
			}
		}
	}
}

// Show lets the user see it, or hides it again.
func (w *hiddenWindow) Show(show bool) {
	w.mu.Lock()
	defer w.mu.Unlock()
	w.show = show // if not, watch hides it
	if !show {
		return
	}
	for _, window := range w.seen {
		_, _, _ = showWindow.Call(uintptr(window), windows.SW_SHOWNORMAL)
		_, _, _ = setForegroundWindow.Call(uintptr(window))
	}
}

// Close ends the Sandbox, and the program that has its window. That one would otherwise
// stay to say that the connection is gone.
func (w *hiddenWindow) Close() {
	w.once.Do(func() {
		_, _ = wsb(context.Background(), "stop", "--id", w.id)
		for _, id := range programs("windowssandboxremotesession") {
			if process, err := os.FindProcess(int(id)); err == nil {
				_ = process.Kill()
				_ = process.Release()
			}
		}
		close(w.quit)
	})
}
