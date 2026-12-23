package build

import (
	"os/exec"
	"runtime"
	"sync"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

func shell(command string) *exec.Cmd {
	cmd := exec.Command("cmd.exe")
	cmd.SysProcAttr = &syscall.SysProcAttr{
		CmdLine:       `cmd.exe /d /s /c "` + command + `"`, // cmd has quoting rules of its own
		HideWindow:    true,
		CreationFlags: windows.CREATE_NO_WINDOW | windows.CREATE_SUSPENDED,
	}
	return cmd
}

// Path is where the commands find their programs, or nothing to leave it as it is.
func Path() string { return "" }

// ForgetPath makes Path look again.
func ForgetPath() {}

var resume = windows.NewLazySystemDLL("ntdll.dll").NewProc("NtResumeProcess")

// startTree starts a program in a job, which everything it starts belongs to as well.
// Windows ends the job by itself if Slipstream is gone. The program only begins once it
// is in there, so nothing can slip out.
func startTree(cmd *exec.Cmd) (stop func(), err error) {
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return nil, err
	}
	stop = sync.OnceFunc(func() {
		_ = windows.TerminateJobObject(job, 1)
		_ = windows.CloseHandle(job)
	})
	limits := windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION{}
	limits.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
	if _, err = windows.SetInformationJobObject(job, windows.JobObjectExtendedLimitInformation, uintptr(unsafe.Pointer(&limits)), uint32(unsafe.Sizeof(limits))); err != nil {
		stop()
		return nil, err
	}
	if err = cmd.Start(); err != nil {
		stop()
		return nil, err
	}
	const suspendResume = 0x0800
	process, err := windows.OpenProcess(windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE|suspendResume, false, uint32(cmd.Process.Pid))
	if err == nil {
		defer windows.CloseHandle(process)
		if err = windows.AssignProcessToJobObject(job, process); err == nil {
			if status, _, _ := resume.Call(uintptr(process)); status != 0 {
				err = windows.NTStatus(status)
			}
		}
	}
	if err != nil {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		stop()
		return nil, err
	}
	return stop, nil
}

var stayAwake = windows.NewLazySystemDLL("kernel32.dll").NewProc("SetThreadExecutionState")

// KeepAwake stops the computer from going to sleep by itself until it is told to let go.
func KeepAwake() (letGo func()) {
	const continuous, system = 0x80000000, 1
	done := make(chan struct{})
	go func() {
		runtime.LockOSThread() // Windows remembers this for each thread
		defer runtime.UnlockOSThread()
		stayAwake.Call(continuous | system)
		<-done
		stayAwake.Call(continuous)
	}()
	return sync.OnceFunc(func() { close(done) })
}
