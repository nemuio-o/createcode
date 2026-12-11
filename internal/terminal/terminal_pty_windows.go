//go:build windows

package terminal

import (
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"syscall"
	"unicode/utf16"
	"unsafe"

	"github.com/aymanbagabas/go-pty"
	"golang.org/x/sys/windows"
)

type filterState struct {
	win32Input atomic.Bool
	modeTail   string
}

type treeState struct {
	job windows.Handle
}

// shellCommand builds the interactive cmd.exe attached to the pseudo-console.
func shellCommand(p pty.Pty, _ string) *pty.Cmd {
	executable := filepath.Join(os.Getenv("SystemRoot"), "System32", "cmd.exe")
	cmd := p.Command(executable)
	// Explicit console devices prevent redirected server handles from escaping the pseudoconsole.
	cmd.SysProcAttr = &syscall.SysProcAttr{
		CmdLine: windows.ComposeCommandLine([]string{executable, "/D", "/Q", "/C"}) + ` ""%SystemRoot%\System32\cmd.exe" /D /Q <CONIN$ >CONOUT$ 2>&1"`,
	}
	return cmd
}

// setup assigns the started process to a kill-on-close job object so Close
// terminates the whole process tree.
//
// go-pty closes the primary thread handle, so CREATE_SUSPENDED cannot be used
// and the process is briefly running before it joins the job. That window is
// safe because input is gated until the cmd prompt appears (entry.ready) and
// cmd.exe spawns no children before it receives input.
func (p *ptyProcess) setup() error {
	if p.cmd.Process == nil {
		return errors.New("terminal process was not started")
	}
	job, err := windows.CreateJobObject(nil, nil)
	if err != nil {
		p.killProcess()
		return err
	}
	limits := windows.JOBOBJECT_EXTENDED_LIMIT_INFORMATION{}
	limits.BasicLimitInformation.LimitFlags = windows.JOB_OBJECT_LIMIT_KILL_ON_JOB_CLOSE
	if _, err := windows.SetInformationJobObject(job, windows.JobObjectExtendedLimitInformation, uintptr(unsafe.Pointer(&limits)), uint32(unsafe.Sizeof(limits))); err != nil {
		windows.CloseHandle(job)
		p.killProcess()
		return err
	}
	process, err := windows.OpenProcess(windows.PROCESS_SET_QUOTA|windows.PROCESS_TERMINATE, false, uint32(p.cmd.Process.Pid))
	if err != nil {
		windows.CloseHandle(job)
		p.killProcess()
		return err
	}
	defer windows.CloseHandle(process)
	if err := windows.AssignProcessToJobObject(job, process); err != nil {
		windows.CloseHandle(job)
		p.killProcess()
		return err
	}
	p.tree.job = job
	return nil
}

func (p *ptyProcess) killProcess() {
	if p.cmd != nil && p.cmd.Process != nil {
		_ = p.cmd.Process.Kill()
	}
}

// terminateTree closes the job handle, which kills every process in it.
func (p *ptyProcess) terminateTree() error {
	if p.tree.job != 0 {
		_ = windows.CloseHandle(p.tree.job)
		p.tree.job = 0
	}
	return nil
}

func (p *ptyProcess) closePty() error {
	return p.pty.Close()
}

func (p *ptyProcess) Read(buffer []byte) (int, error) {
	n, err := p.pty.Read(buffer)
	stream := p.filter.modeTail + string(buffer[:n])
	enabled := strings.LastIndex(stream, "\x1b[?9001h")
	disabled := strings.LastIndex(stream, "\x1b[?9001l")
	if enabled >= 0 || disabled >= 0 {
		p.filter.win32Input.Store(enabled > disabled)
	}
	if len(stream) > 16 {
		stream = stream[len(stream)-16:]
	}
	p.filter.modeTail = stream
	return n, err
}

func (p *ptyProcess) Write(buffer []byte) (int, error) {
	if !p.filter.win32Input.Load() {
		return p.pty.Write(buffer)
	}
	var encoded strings.Builder
	text := strings.ReplaceAll(string(buffer), "\r\n", "\r")
	text = strings.ReplaceAll(text, "\n", "\r")
	for _, ch := range utf16.Encode([]rune(text)) {
		vk, control := 0, 0
		switch ch {
		case 13:
			vk = 13
		case 8:
			vk = 8
		case 27:
			vk = 27
		case 3:
			vk = 67
			control = 8
		}
		fmt.Fprintf(&encoded, "\x1b[%d;0;%d;1;%d;1_", vk, ch, control)
	}
	bytes := []byte(encoded.String())
	for len(bytes) > 0 {
		n, err := p.pty.Write(bytes)
		bytes = bytes[n:]
		if err != nil {
			return 0, err
		}
		if n == 0 {
			return 0, io.ErrShortWrite
		}
	}
	return len(buffer), nil
}

func promptReady(output string) bool { return strings.Contains(output, ">") }
