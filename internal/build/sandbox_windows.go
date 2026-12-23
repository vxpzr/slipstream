package build

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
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
	list, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPPROCESS, 0)
	if err != nil {
		return nil
	}
	defer windows.CloseHandle(list)
	entry := windows.ProcessEntry32{}
	entry.Size = uint32(unsafe.Sizeof(entry))
	for err = windows.Process32First(list, &entry); err == nil; err = windows.Process32Next(list, &entry) {
		if strings.HasPrefix(strings.ToLower(windows.UTF16ToString(entry.ExeFile[:])), "windowssandbox") {
			return errors.New("Windows Sandbox is open already. Close it, then try again.")
		}
	}
	return nil
}

func openSandbox(_ CleanTest, file string) error {
	cmd := exec.Command(sandboxProgram(), file)
	if err := cmd.Start(); err != nil {
		return err
	}
	go cmd.Wait()
	return nil
}
