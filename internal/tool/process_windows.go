//go:build windows

package tool

import (
	"fmt"
	"os/exec"
	"syscall"
	"unsafe"

	"golang.org/x/sys/windows"
)

type windowsShellProcessTree struct {
	job windows.Handle
}

func newPlatformShellProcessTree() shellProcessTree {
	return &windowsShellProcessTree{}
}

func (p *windowsShellProcessTree) prepare(cmd *exec.Cmd) error {
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return shellProcessFailure("create_job", err)
	}
	p.job = job

	limits := windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION{}
	limits.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
	if _, err := windows.SetInformationJobObject(
		job,
		windows.JobObjectExtendedLimitInformation,
		uintptr(unsafe.Pointer(&limits)),
		uint32(unsafe.Sizeof(limits)),
	); err != nil {
		p.close()
		return shellProcessFailure("configure_job", err)
	}
	cmd.SysProcAttr = &syscall.SysProcAttr{
		HideWindow:    true,
		CreationFlags: windows.CREATE_SUSPENDED,
	}
	return nil
}

func (p *windowsShellProcessTree) start(cmd *exec.Cmd) error {
	if err := cmd.Start(); err != nil {
		return shellProcessFailure("create_process", err)
	}
	process, err := windows.OpenProcess(windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE, false, uint32(cmd.Process.Pid))
	if err != nil {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		return shellProcessFailure("open_process", err)
	}
	defer windows.CloseHandle(process)
	if err := windows.AssignProcessToJobObject(p.job, process); err != nil {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
		return shellProcessFailure("assign_job", err)
	}
	thread, err := firstProcessThread(uint32(cmd.Process.Pid))
	if err != nil {
		_ = windows.TerminateJobObject(p.job, 1)
		_ = cmd.Wait()
		return shellProcessFailure("find_thread", err)
	}
	defer windows.CloseHandle(thread)
	previousSuspendCount, err := windows.ResumeThread(thread)
	if err != nil || previousSuspendCount == ^uint32(0) {
		_ = windows.TerminateJobObject(p.job, 1)
		_ = cmd.Wait()
		if err == nil {
			err = fmt.Errorf("resume thread returned an invalid suspend count")
		}
		return shellProcessFailure("resume_thread", err)
	}
	return nil
}

func firstProcessThread(processID uint32) (windows.Handle, error) {
	snapshot, err := windows.CreateToolhelp32Snapshot(windows.TH32CS_SNAPTHREAD, 0)
	if err != nil {
		return 0, err
	}
	defer windows.CloseHandle(snapshot)

	entry := windows.ThreadEntry32{Size: uint32(unsafe.Sizeof(windows.ThreadEntry32{}))}
	for err := windows.Thread32First(snapshot, &entry); err == nil; err = windows.Thread32Next(snapshot, &entry) {
		if entry.OwnerProcessID != processID {
			continue
		}
		thread, openErr := windows.OpenThread(windows.THREAD_SUSPEND_RESUME, false, entry.ThreadID)
		if openErr == nil {
			return thread, nil
		}
	}
	return 0, fmt.Errorf("no accessible thread for process %d", processID)
}

func (p *windowsShellProcessTree) kill(cmd *exec.Cmd) {
	if p.job != 0 {
		if err := windows.TerminateJobObject(p.job, 1); err != nil {
			// Closing a job configured with KILL_ON_JOB_CLOSE is an independent
			// termination path when TerminateJobObject itself fails.
			_ = windows.CloseHandle(p.job)
			p.job = 0
		}
	}
	if cmd.Process != nil {
		_ = cmd.Process.Kill()
	}
}

func (p *windowsShellProcessTree) close() {
	if p.job != 0 {
		_ = windows.CloseHandle(p.job)
		p.job = 0
	}
}
