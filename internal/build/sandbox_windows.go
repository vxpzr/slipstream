package build

import (
	"context"
	"errors"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

func sandboxProgram() string {
	system, err := windows.GetSystemDirectory()
	if err != nil {
		return ""
	}
	return filepath.Join(system, "WindowsSandbox.exe")
}

// Sandbox tells whether Windows Sandbox is here. Home editions don't have it.
func Sandbox() SandboxState {
	if _, err := os.Stat(sandboxProgram()); err == nil {
		return SandboxReady
	}
	key, err := registry.OpenKey(registry.LOCAL_MACHINE, `SOFTWARE\Microsoft\Windows NT\CurrentVersion`, registry.QUERY_VALUE)
	if err != nil {
		return SandboxMissing
	}
	defer key.Close()
	edition, _, err := key.GetStringValue("EditionID")
	if err != nil || strings.HasPrefix(edition, "Core") || strings.HasPrefix(edition, "Server") {
		return SandboxMissing
	}
	return SandboxOff
}

// sandboxFree is an error if a Sandbox is open. It may be the user's own, and Windows
// doesn't promise that there can be two.
func sandboxFree() error {
	all, server := programs("windowssandbox"), programs("windowssandboxserver")
	if len(all) == 0 {
		return nil
	}
	// The server stays for a while after the last Sandbox has closed.
	if len(all) == len(server) {
		if out, err := wsb(context.Background(), "list", "--raw"); err == nil && !strings.Contains(out, `"Id"`) {
			return nil
		}
	}
	return errors.New("Windows Sandbox is open already. Close it, then try again.")
}

// programs finds what is running by the start of its name, in small letters.
func programs(prefix string) []uint32 {
	list, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return nil
	}
	defer windows.CloseHandle(list)
	var found []uint32
	entry := windows.ProcessEntry32{}
	entry.Size = uint32(unsafe.Sizeof(entry))
	for err = windows.Process32First(list, &entry); err == nil; err = windows.Process32Next(list, &entry) {
		if strings.HasPrefix(strings.ToLower(windows.UTF16ToString(entry.ExeFile[:])), prefix) {
			found = append(found, entry.ProcessID)
		}
	}
	return found
}

// openSandbox starts a Sandbox without showing it, if this Windows can do that.
func openSandbox(ctx context.Context, c CleanTest, file string) (SandboxWindow, error) {
	window, err := hiddenSandbox(ctx, file)
	if err == nil {
		return window, nil
	}
	log.Printf("Windows Sandbox can't run hidden: %v", err)
	for range 100 { // until the one that didn't work is gone
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if sandboxFree() == nil {
			break
		}
		time.Sleep(200 * time.Millisecond)
	}
	cmd := exec.Command(sandboxProgram(), file)
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	go cmd.Wait()
	return nil, nil
}
