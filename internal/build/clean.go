package build

import (
	"context"
	_ "embed"
	"encoding/json"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"time"
)

// CleanTest is a test in a Windows that has nothing on it, and is thrown away afterwards.
type CleanTest struct {
	Dir      string // an empty folder to work in
	Code     string // the project as it was built
	Files    string // what people will download
	Commands []string
	Network  bool
	Env      map[string]string
	// Opened gets the window if Sandbox runs without showing it. Nil if it can't be hidden.
	Opened func(SandboxWindow)
}

// SandboxWindow is a Sandbox that this computer's user doesn't see unless they ask to.
type SandboxWindow interface {
	Show(bool)
	Close()
}

// SandboxState is whether this computer can do clean tests.
type SandboxState string

const (
	SandboxReady   SandboxState = "ready"
	SandboxOff     SandboxState = "off"  // it can be turned on
	SandboxMissing SandboxState = "none" // this edition or system doesn't have it
)

var (
	//go:embed clean.ps1
	cleanScript []byte

	startLimit = 4 * time.Minute  // the first start after an update takes a while
	beatLimit  = 30 * time.Second // without a sign of life
	hereEvery  = 2 * time.Second  // how often Sandbox hears that Slipstream is still there
	cleanLimit = time.Hour
)

type mappedFolder struct {
	HostFolder, SandboxFolder string
	ReadOnly                  bool
}

// sandboxFile describes the Sandbox to start. Its programs can read what was built, and
// write only to the results.
func (c CleanTest) sandboxFile() ([]byte, error) {
	network := "Disable"
	if c.Network {
		network = "Enable"
	}
	return xml.MarshalIndent(struct {
		XMLName              xml.Name       `xml:"Configuration"`
		VGpu                 string         `xml:"vGPU"`
		Networking           string         `xml:"Networking"`
		AudioInput           string         `xml:"AudioInput"`
		VideoInput           string         `xml:"VideoInput"`
		ClipboardRedirection string         `xml:"ClipboardRedirection"`
		PrinterRedirection   string         `xml:"PrinterRedirection"`
		Folders              []mappedFolder `xml:"MappedFolders>MappedFolder"`
		Command              string         `xml:"LogonCommand>Command"`
	}{
		VGpu: "Disable", Networking: network, AudioInput: "Disable", VideoInput: "Disable", ClipboardRedirection: "Disable", PrinterRedirection: "Disable",
		Folders: []mappedFolder{
			{filepath.Join(c.Dir, "in"), `C:\slipstream`, true},
			{c.Code, `C:\code`, true},
			{c.Files, `C:\files`, true},
			{filepath.Join(c.Dir, "out"), `C:\results`, false},
		},
		Command: `powershell.exe -NoProfile -ExecutionPolicy Bypass -WindowStyle Hidden -File C:\slipstream\clean.ps1`,
	}, "", "  ")
}

// Run does the test, and hands on what its commands print.
func (c CleanTest) Run(ctx context.Context, print func(string)) error {
	if err := waitForSandbox(ctx); err != nil {
		return err
	}
	defer func() { sandboxClosed.Store(time.Now().Unix()) }()
	return c.run(ctx, openSandbox, print)
}

var sandboxClosed atomic.Int64 // when the last test was over

// waitForSandbox waits for the one of the last test, which takes a while to close. If the
// user has one open, it says so at once.
func waitForSandbox(ctx context.Context) error {
	for {
		err := sandboxFree()
		if err == nil || time.Since(time.Unix(sandboxClosed.Load(), 0)) > time.Minute {
			return err
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(200 * time.Millisecond):
		}
	}
}

func (c CleanTest) run(ctx context.Context, open func(ctx context.Context, c CleanTest, file string) (SandboxWindow, error), print func(string)) error {
	in, out := filepath.Join(c.Dir, "in"), filepath.Join(c.Dir, "out")
	work, err := json.Marshal(map[string]any{"commands": c.Commands, "env": c.Env})
	if err != nil {
		return err
	}
	about, err := c.sandboxFile()
	if err != nil {
		return err
	}
	file := filepath.Join(c.Dir, "clean.wsb")
	if err := errors.Join(os.MkdirAll(in, 0o700), os.MkdirAll(out, 0o700), os.WriteFile(filepath.Join(in, "work.json"), work, 0o600),
		os.WriteFile(filepath.Join(in, "clean.ps1"), cleanScript, 0o600), os.WriteFile(file, about, 0o600)); err != nil {
		return err
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	window, err := open(ctx, c, file)
	if ctx.Err() != nil {
		if window != nil {
			window.Close()
		}
		return ctx.Err()
	}
	if err != nil {
		return fmt.Errorf("Windows Sandbox could not be started: %w", err)
	}
	if window != nil && c.Opened != nil {
		c.Opened(window)
	}

	r := &cleanRun{in: in, out: out, print: &lines{print: print}, number: 1}
	defer r.close()
	print("Starting a clean Windows")
	ctx, cancel := context.WithTimeout(ctx, cleanLimit)
	defer cancel()
	err = r.watch(ctx)
	r.stop(window)
	if errors.Is(err, context.DeadlineExceeded) {
		return errors.New("The clean test took more than an hour.")
	}
	return err
}

// cleanRun follows a test through the files that it writes.
type cleanRun struct {
	in     string
	out    string
	print  *lines
	number int
	files  [2]*os.File // what the command that is running prints, and its errors
	beat   string
	last   time.Time // that beat was a new one
	here   time.Time // that Sandbox was last told that this still runs
	times  int
}

// small reads one of the short files. What is in there comes from the programs that were
// tested, so it has to be a file, and only its start counts.
func (r *cleanRun) small(name string) string {
	file := r.open(name)
	if file == nil {
		return ""
	}
	defer file.Close()
	data, _ := io.ReadAll(io.LimitReader(file, 2000))
	return strings.TrimSpace(string(data))
}

func (r *cleanRun) open(name string) *os.File {
	root, err := os.OpenRoot(r.out) // links to places outside of it don't open
	if err != nil {
		return nil
	}
	defer root.Close()
	file, err := root.Open(name)
	if err != nil {
		return nil
	}
	if info, err := file.Stat(); err != nil || !info.Mode().IsRegular() {
		file.Close()
		return nil
	}
	return file
}

func (r *cleanRun) alive() bool {
	if now := r.small("beat.txt"); now != "" && now != r.beat {
		r.beat, r.last = now, time.Now()
	}
	limit := beatLimit
	if r.beat == "" {
		limit = startLimit
	}
	return time.Since(r.last) < limit
}

func (r *cleanRun) watch(ctx context.Context) error {
	r.last = time.Now()
	for {
		// A hidden Sandbox would stay open for good if Slipstream crashed.
		if time.Since(r.here) > hereEvery {
			r.here = time.Now()
			r.times++
			_ = os.WriteFile(filepath.Join(r.in, "here"), []byte(strconv.Itoa(r.times)), 0o600)
		}
		end := r.small("end.txt") // before the output, which is complete once this is there
		r.follow(end != "")
		if end != "" {
			r.print.flush()
			if problem := r.small("problem.txt"); problem != "" {
				return errors.New("The clean test could not run: " + problem)
			}
			if code, err := strconv.Atoi(end); err != nil || code != 0 {
				return fmt.Errorf("The clean test ended with code %s.", end)
			}
			return nil
		}
		if !r.alive() {
			if r.beat == "" {
				return errors.New("Windows Sandbox didn't get ready. Open it from the Start menu once to see whether it works, then try again.")
			}
			return errors.New("Windows Sandbox was closed before the test was done.")
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(100 * time.Millisecond):
		}
	}
}

// follow prints what is new. all is whether every command is done.
func (r *cleanRun) follow(all bool) {
	for {
		name := strconv.Itoa(r.number)
		for i, kind := range []string{".out", ".err"} {
			if r.files[i] == nil {
				r.files[i] = r.open(name + kind)
			}
			if r.files[i] != nil {
				_, _ = io.Copy(r.print, r.files[i])
			}
		}
		next := r.open(strconv.Itoa(r.number+1) + ".out")
		if next == nil {
			return
		}
		next.Close()
		// The next command has begun, so this one can't say any more. Read its last words.
		for i := range r.files {
			if r.files[i] != nil {
				_, _ = io.Copy(r.print, r.files[i])
			}
		}
		r.print.flush()
		r.close()
		r.number++
	}
}

func (r *cleanRun) close() {
	for i := range r.files {
		if r.files[i] != nil {
			r.files[i].Close()
			r.files[i] = nil
		}
	}
}

// stop closes Sandbox, and waits a little for it to be gone.
func (r *cleanRun) stop(window SandboxWindow) {
	_ = os.WriteFile(filepath.Join(r.in, "stop"), nil, 0o600)
	if window != nil {
		window.Close()
		return
	}
	for range 100 {
		if time.Since(r.last) > 3*time.Second {
			return
		}
		r.alive()
		time.Sleep(100 * time.Millisecond)
	}
}
