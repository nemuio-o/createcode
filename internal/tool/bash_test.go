package tool

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestLimitedBuffer(t *testing.T) {
	w := &limitedBuffer{max: 5}
	if n, err := w.Write([]byte("abc")); n != 3 || err != nil {
		t.Fatalf("write = %d, %v", n, err)
	}
	if n, _ := w.Write([]byte("defg")); n != 4 {
		t.Fatalf("write n = %d, want 4", n)
	}
	if !w.truncated {
		t.Fatalf("truncated = false, want true")
	}
	if got := w.buf.String(); got != "abcde" {
		t.Fatalf("buf = %q, want abcde", got)
	}
	// Writes after truncation are accepted but dropped.
	if n, _ := w.Write([]byte("more")); n != 4 || w.buf.Len() != 5 {
		t.Fatalf("post-truncation write: n=%d len=%d", n, w.buf.Len())
	}
}

func TestLimitedBufferConcurrentWrites(t *testing.T) {
	w := &limitedBuffer{max: 128}
	var wg sync.WaitGroup
	for range 8 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for range 32 {
				_, _ = w.Write([]byte("x"))
			}
		}()
	}
	wg.Wait()
	if w.buf.Len() != 128 || !w.truncated {
		t.Fatalf("buffer len=%d truncated=%v", w.buf.Len(), w.truncated)
	}
}

func TestRunShellTruncatesOutput(t *testing.T) {
	var command string
	if runtime.GOOS == "windows" {
		command = "for /L %i in (1,1,60000) do @echo 0123456789012345678901234567890123456789"
	} else {
		command = "yes 0123456789012345678901234567890123456789 | head -n 60000"
	}
	res, err := RunShell(context.Background(), t.TempDir(), command)
	if err != nil {
		t.Fatalf("RunShell: %v", err)
	}
	if !strings.Contains(res.Output, "output truncated at") {
		t.Fatalf("output not truncated (len=%d)", len(res.Output))
	}
	if len(res.Output) > maxShellOutput+128 {
		t.Fatalf("output length = %d, want <= %d", len(res.Output), maxShellOutput+128)
	}
}

func TestRunShellSmallOutput(t *testing.T) {
	res, err := RunShell(context.Background(), t.TempDir(), "echo hello")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(res.Output, "hello") || strings.Contains(res.Output, "truncated") {
		t.Fatalf("output = %q", res.Output)
	}
}

func TestRunShellEnvTimeoutStopsCommandTreeAndReturnsPartialOutput(t *testing.T) {
	command := "printf before; sleep 8; printf after"
	if runtime.GOOS == "windows" {
		command = "echo before & ping -n 8 127.0.0.1 >NUL & echo after"
	}
	started := time.Now()
	res, err := RunShellEnvTimeout(context.Background(), t.TempDir(), command, nil, time.Second)
	if err != nil {
		t.Fatalf("RunShellEnvTimeout: %v", err)
	}
	if elapsed := time.Since(started); elapsed > 5*time.Second {
		t.Fatalf("timeout took %s, want the process tree stopped promptly", elapsed)
	}
	if !res.IsError || res.ExitCode != -1 || !strings.Contains(res.Output, "TIMEOUT after") {
		t.Fatalf("result did not report timeout: %#v", res)
	}
	if !strings.Contains(res.Stdout, "before") || strings.Contains(res.Stdout, "after") {
		t.Fatalf("partial stdout = %q, want before and no after", res.Stdout)
	}
}

func TestRunShellTimeoutMSBounds(t *testing.T) {
	ws, err := NewWorkspace(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	for _, timeout := range []int{0, 999, 600001} {
		payload, _ := json.Marshal(map[string]any{"command": "echo should-not-run", "timeout_ms": timeout})
		if _, err := (BashTool{WS: ws}).Run(context.Background(), payload); err == nil || !strings.Contains(err.Error(), "timeout_ms must be between") {
			t.Fatalf("timeout_ms=%d error = %v, want bounds error", timeout, err)
		}
	}
}

func TestRunShellCancellationIsNotReportedAsTimeout(t *testing.T) {
	command := "printf before; sleep 8"
	if runtime.GOOS == "windows" {
		command = "echo before & ping -n 8 127.0.0.1 >NUL"
	}
	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		time.Sleep(100 * time.Millisecond)
		cancel()
	}()
	res, err := RunShellEnvTimeout(ctx, t.TempDir(), command, nil, 5*time.Second)
	if err != nil {
		t.Fatalf("RunShellEnvTimeout: %v", err)
	}
	if !res.IsError || strings.Contains(res.Output, "TIMEOUT after") {
		t.Fatalf("cancellation result = %#v, want cancellation error without timeout label", res)
	}
}

func TestBashToolRunHonorsTimeoutMS(t *testing.T) {
	ws, err := NewWorkspace(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	command := "printf before; sleep 8"
	if runtime.GOOS == "windows" {
		command = "echo before & ping -n 8 127.0.0.1 >NUL"
	}
	payload, _ := json.Marshal(map[string]any{"command": command, "timeout_ms": 1000})
	started := time.Now()
	result, err := (BashTool{WS: ws}).Run(context.Background(), payload)
	if err != nil {
		t.Fatalf("BashTool.Run: %v", err)
	}
	if time.Since(started) > 5*time.Second || !result.IsError || !strings.Contains(result.Output, "TIMEOUT after") {
		t.Fatalf("BashTool.Run did not enforce timeout: elapsed=%s result=%#v", time.Since(started), result)
	}
}

func TestWindowsShellTimeoutKillsDescendantThatKeepsOutputOpen(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Windows process-tree behavior")
	}
	dir := t.TempDir()
	marker := filepath.Join(dir, "child-finished.txt")
	childScript := filepath.Join(dir, "child.ps1")
	script := "Start-Sleep -Seconds 8; Set-Content -LiteralPath '" + marker + "' -Value finished"
	if err := os.WriteFile(childScript, []byte(script), 0o600); err != nil {
		t.Fatal(err)
	}

	started := time.Now()
	command := "start \"\" /b powershell.exe -NoProfile -ExecutionPolicy Bypass -File child.ps1"
	result, err := RunShellEnvTimeout(context.Background(), dir, command, nil, time.Second)
	if err != nil {
		t.Fatalf("RunShellEnvTimeout: %v", err)
	}
	if elapsed := time.Since(started); elapsed > 5*time.Second {
		t.Fatalf("timeout took %s while a descendant retained the output pipe", elapsed)
	}
	if !result.IsError || !strings.Contains(result.Output, "TIMEOUT after") {
		t.Fatalf("result did not report timeout: %#v", result)
	}
	if _, err := os.Stat(marker); !os.IsNotExist(err) {
		t.Fatalf("descendant survived timeout and wrote its marker: stat err=%v", err)
	}
}
