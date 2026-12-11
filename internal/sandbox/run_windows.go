//go:build windows

package sandbox

import (
	"context"
	"errors"
	"fmt"
	"os"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"
)

const (
	jobObjectCPURateControlEnable  = 0x00000001
	jobObjectCPURateControlHardCap = 0x00000004
)

// jobObjectCPURateControlInformation mirrors JOBOBJECT_CPU_RATE_CONTROL_INFORMATION.
type jobObjectCPURateControlInformation struct {
	ControlFlags uint32
	CpuRate      uint32
}

func runPlatform(ctx context.Context, profile Profile, argv []string, cwd, windowsShellCommand string) (res Result, err error) {
	started := time.Now()
	defer func() { res.Duration = time.Since(started) }()

	var appContainer *appContainerRun
	if profile.RequireAppContainer {
		appContainer, err = prepareAppContainerRun(profile, cwd, argv[0])
		if err != nil {
			return res, err
		}
		defer func() {
			if closeErr := appContainer.Close(); closeErr != nil {
				err = errors.Join(err, closeErr)
			}
		}()
	}

	outRead, outWrite, err := makeCapturePipe()
	if err != nil {
		return res, fmt.Errorf("sandbox: create stdout capture: %w", err)
	}
	errRead, errWrite, err := makeCapturePipe()
	if err != nil {
		outRead.Close()
		outWrite.Close()
		return res, fmt.Errorf("sandbox: create stderr capture: %w", err)
	}
	outCap := startCapture(outRead)
	errCap := startCapture(errRead)
	writeEnds := []*os.File{outWrite, errWrite}
	closeWriteEnds := func() {
		for i, f := range writeEnds {
			if f != nil {
				_ = f.Close()
				writeEnds[i] = nil
			}
		}
	}
	defer closeWriteEnds()

	inherit := &windows.SecurityAttributes{
		Length:        uint32(unsafe.Sizeof(windows.SecurityAttributes{})),
		InheritHandle: 1,
	}
	nul, err := windows.CreateFile(windows.StringToUTF16Ptr("NUL"), windows.GENERIC_READ,
		windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE, inherit, windows.OPEN_EXISTING, 0, 0)
	if err != nil {
		return res, fmt.Errorf("sandbox: open NUL: %w", err)
	}

	jobProfile := profile
	if appContainer != nil {
		// A strict AppContainer run must not leave a child process alive after
		// its per-run ACLs and profile are removed.
		jobProfile.KillOnClose = true
	}
	job, err := createJobObject(jobProfile)
	if err != nil {
		windows.CloseHandle(nul)
		return res, err
	}
	jobClosed := false
	defer func() {
		if !jobClosed {
			windows.CloseHandle(job)
		}
	}()

	command := argv
	var applicationName *uint16
	if appContainer != nil {
		command = append([]string{appContainer.executable}, argv[1:]...)
		applicationName = windows.StringToUTF16Ptr(appContainer.executable)
	}
	commandLine := windows.ComposeCommandLine(command)
	if windowsShellCommand != "" {
		if len(command) != 4 || command[1] != "/D" || command[2] != "/C" || command[3] != windowsShellCommand {
			windows.CloseHandle(nul)
			return res, errors.New("sandbox: Windows shell command does not match the command line")
		}
		commandLine = windows.ComposeCommandLine(command[:3]) + " " + windowsShellCommand
	}
	cmdline, err := windows.UTF16PtrFromString(commandLine)
	if err != nil {
		windows.CloseHandle(nul)
		return res, fmt.Errorf("sandbox: command line: %w", err)
	}
	cwdPtr, err := windows.UTF16PtrFromString(cwd)
	if err != nil {
		windows.CloseHandle(nul)
		return res, fmt.Errorf("sandbox: working directory: %w", err)
	}
	envValues := BuildEnv(profile.EnvAllowlist)
	envValues = applyExtraEnv(envValues, profile.ExtraEnv)
	if appContainer != nil {
		envValues, err = appContainer.childEnvironment(profile)
		if err != nil {
			windows.CloseHandle(nul)
			return res, fmt.Errorf("sandbox: AppContainer environment: %w", err)
		}
	}
	env := makeEnvBlock(envValues)

	si := windows.StartupInfo{
		Cb:         uint32(unsafe.Sizeof(windows.StartupInfo{})),
		Flags:      windows.STARTF_USESTDHANDLES | windows.STARTF_USESHOWWINDOW,
		ShowWindow: windows.SW_HIDE,
		StdInput:   nul,
		StdOutput:  windows.Handle(outWrite.Fd()),
		StdErr:     windows.Handle(errWrite.Fd()),
	}
	flags := uint32(windows.CREATE_SUSPENDED | windows.CREATE_NEW_PROCESS_GROUP |
		windows.CREATE_UNICODE_ENVIRONMENT | windows.CREATE_NO_WINDOW)
	startupInfo := &si
	var siEx windows.StartupInfoEx
	if appContainer != nil {
		handles := []windows.Handle{nul, windows.Handle(outWrite.Fd()), windows.Handle(errWrite.Fd())}
		if err := appContainer.prepareAttributes(handles); err != nil {
			windows.CloseHandle(nul)
			return res, fmt.Errorf("sandbox: AppContainer process attributes: %w", err)
		}
		siEx = windows.StartupInfoEx{
			StartupInfo:             si,
			ProcThreadAttributeList: appContainer.attributes.List(),
		}
		siEx.StartupInfo.Cb = uint32(unsafe.Sizeof(siEx))
		startupInfo = &siEx.StartupInfo
		flags |= windows.EXTENDED_STARTUPINFO_PRESENT
	}
	var pi windows.ProcessInformation
	err = windows.CreateProcess(applicationName, cmdline, nil, nil, true, flags, &env[0], cwdPtr, startupInfo, &pi)
	windows.CloseHandle(nul)
	closeWriteEnds()
	if err != nil {
		return res, fmt.Errorf("sandbox: start %q: %w", argv[0], err)
	}
	processClosed := false
	threadClosed := false
	defer func() {
		if !threadClosed {
			windows.CloseHandle(pi.Thread)
		}
		if !processClosed {
			windows.CloseHandle(pi.Process)
		}
	}()

	if err := windows.AssignProcessToJobObject(job, pi.Process); err != nil {
		windows.TerminateProcess(pi.Process, 1)
		windows.WaitForSingleObject(pi.Process, 5000)
		return res, fmt.Errorf("sandbox: assign process to job object: %w", err)
	}
	if appContainer != nil {
		res.AppContainerEnforced = true
		res.DenyReadEnforced = true
	}
	if _, err := windows.ResumeThread(pi.Thread); err != nil {
		windows.TerminateJobObject(job, 1)
		windows.WaitForSingleObject(pi.Process, 5000)
		return res, fmt.Errorf("sandbox: resume process: %w", err)
	}
	windows.CloseHandle(pi.Thread)
	threadClosed = true

	cancelled := false
	for {
		event, waitErr := windows.WaitForSingleObject(pi.Process, 100)
		if waitErr != nil {
			windows.TerminateJobObject(job, 1)
			windows.WaitForSingleObject(pi.Process, 5000)
			return res, fmt.Errorf("sandbox: wait: %w", waitErr)
		}
		if event == windows.WAIT_OBJECT_0 {
			break
		}
		if ctx.Err() != nil {
			cancelled = true
			if err := windows.TerminateJobObject(job, 1); err != nil {
				windows.TerminateProcess(pi.Process, 1)
			}
			windows.WaitForSingleObject(pi.Process, windows.INFINITE)
			break
		}
	}

	var exitCode uint32
	if err := windows.GetExitCodeProcess(pi.Process, &exitCode); err != nil {
		return res, fmt.Errorf("sandbox: exit code: %w", err)
	}
	res.ExitCode = int(exitCode)
	windows.CloseHandle(pi.Process)
	processClosed = true

	if appContainer != nil || profile.KillOnClose {
		windows.CloseHandle(job)
		jobClosed = true
	}
	captureErr := fillCaptures(&res, outCap, errCap)

	if cancelled {
		return res, errors.Join(ctx.Err(), captureErr)
	}
	if captureErr != nil {
		return res, fmt.Errorf("sandbox: read captured output: %w", captureErr)
	}
	return res, nil
}

func makeCapturePipe() (read, write *os.File, err error) {
	read, write, err = os.Pipe()
	if err != nil {
		return nil, nil, err
	}
	if err := windows.SetHandleInformation(windows.Handle(read.Fd()), windows.HANDLE_FLAG_INHERIT, 0); err != nil {
		read.Close()
		write.Close()
		return nil, nil, err
	}
	if err := windows.SetHandleInformation(windows.Handle(write.Fd()), windows.HANDLE_FLAG_INHERIT, windows.HANDLE_FLAG_INHERIT); err != nil {
		read.Close()
		write.Close()
		return nil, nil, err
	}
	return read, write, nil
}

func createJobObject(profile Profile) (windows.Handle, error) {
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		return 0, fmt.Errorf("sandbox: create job object: %w", err)
	}
	info := windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION{}
	flags := uint32(0)
	if profile.KillOnClose {
		flags |= windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
	}
	if profile.MaxMemoryMB > 0 {
		flags |= windows.JOB_OBJECT_LIMIT_PROCESS_MEMORY
		info.ProcessMemoryLimit = uintptr(profile.MaxMemoryMB) * 1024 * 1024
	}
	info.BasicLimitInformation.LimitFlags = flags
	if flags != 0 {
		if _, err := windows.SetInformationJobObject(job, windows.JobObjectExtendedLimitInformation,
			uintptr(unsafe.Pointer(&info)), uint32(unsafe.Sizeof(info))); err != nil {
			windows.CloseHandle(job)
			return 0, fmt.Errorf("sandbox: set job limits: %w", err)
		}
	}
	if profile.MaxCPUPercent > 0 {
		rate := jobObjectCPURateControlInformation{
			ControlFlags: jobObjectCPURateControlEnable | jobObjectCPURateControlHardCap,
			CpuRate:      uint32(profile.MaxCPUPercent) * 100,
		}
		if _, err := windows.SetInformationJobObject(job, windows.JobObjectCpuRateControlInformation,
			uintptr(unsafe.Pointer(&rate)), uint32(unsafe.Sizeof(rate))); err != nil {
			windows.CloseHandle(job)
			return 0, fmt.Errorf("sandbox: set cpu rate limit: %w", err)
		}
	}
	return job, nil
}

func makeEnvBlock(env []string) []uint16 {
	block := make([]uint16, 0, len(env)*8+2)
	for _, kv := range env {
		block = append(block, windows.StringToUTF16(kv)...)
	}
	if len(block) == 0 {
		block = append(block, 0)
	}
	block = append(block, 0)
	return block
}
