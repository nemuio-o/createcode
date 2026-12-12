//go:build windows

package sandbox

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"golang.org/x/sys/windows"
)

func TestRunEnvAllowlist(t *testing.T) {
	t.Setenv("SANDBOX_TEST_SECRET_TOKEN", "top-secret-value")
	t.Setenv("SANDBOX_TEST_VISIBLE", "visible-value")
	res, err := Run(context.Background(), Profile{
		Name:         "env",
		KillOnClose:  true,
		EnvAllowlist: []string{"SANDBOX_TEST_VISIBLE"},
	}, helperArgs("env", "SANDBOX_TEST_SECRET_TOKEN", "SANDBOX_TEST_VISIBLE", "PATH"))
	if err != nil {
		t.Fatalf("Run: %v (stderr: %s)", err, res.Stderr)
	}
	if res.ExitCode != 0 {
		t.Fatalf("exit = %d, stderr = %s", res.ExitCode, res.Stderr)
	}
	values := map[string]string{}
	for _, line := range strings.Split(strings.TrimSpace(res.Stdout), "\n") {
		if k, v, ok := strings.Cut(line, "="); ok {
			values[k] = v
		}
	}
	if values["SANDBOX_TEST_SECRET_TOKEN"] != "" {
		t.Fatalf("secret leaked: %q", values["SANDBOX_TEST_SECRET_TOKEN"])
	}
	if values["SANDBOX_TEST_VISIBLE"] != "visible-value" {
		t.Fatalf("allowlisted env = %q", values["SANDBOX_TEST_VISIBLE"])
	}
	if values["PATH"] == "" {
		t.Fatal("PATH was not inherited")
	}
}

func TestRunTimeoutKillsProcess(t *testing.T) {
	dir := t.TempDir()
	pidFile := filepath.Join(dir, "pid")
	started := time.Now()
	res, err := Run(context.Background(), Profile{
		Name:           "timeout",
		KillOnClose:    true,
		TimeoutSec:     1,
		AllowWriteDirs: []string{dir},
	}, helperArgs("sleep", "30", pidFile))
	if !errors.Is(err, ErrTimeout) {
		t.Fatalf("err = %v, want ErrTimeout (stderr: %s)", err, res.Stderr)
	}
	if !res.TimedOut {
		t.Fatal("TimedOut is false")
	}
	if elapsed := time.Since(started); elapsed > 10*time.Second {
		t.Fatalf("timeout took %v", elapsed)
	}
	waitPIDGone(t, readPID(t, pidFile), 5*time.Second)
}

func TestRunCancelKillsProcessTree(t *testing.T) {
	dir := t.TempDir()
	pidFile := filepath.Join(dir, "pid")
	ctx, cancel := context.WithCancel(context.Background())
	time.AfterFunc(500*time.Millisecond, cancel)
	res, err := Run(ctx, Profile{
		Name:           "cancel",
		KillOnClose:    true,
		AllowWriteDirs: []string{dir},
	}, helperArgs("tree", pidFile, "30"))
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled (stderr: %s)", err, res.Stderr)
	}
	waitPIDGone(t, readPID(t, pidFile), 5*time.Second)
}

func TestRunMemoryLimit(t *testing.T) {
	res, err := Run(context.Background(), Profile{
		Name:        "memory",
		KillOnClose: true,
		MaxMemoryMB: 128,
		TimeoutSec:  20,
	}, helperArgs("memory", "256"))
	if err != nil {
		t.Fatalf("Run: %v (stderr: %s)", err, res.Stderr)
	}
	if res.ExitCode == 0 {
		t.Fatalf("child succeeded despite memory limit (stdout: %s)", res.Stdout)
	}
	low := strings.ToLower(res.Stderr)
	if !strings.Contains(low, "out of memory") && !strings.Contains(low, "threadsanitizer") {
		t.Fatalf("child did not fail from the memory limit: exit=%d stderr=%q", res.ExitCode, res.Stderr)
	}
}

func TestKillOnCloseKillsChildTree(t *testing.T) {
	dir := t.TempDir()
	pidFile := filepath.Join(dir, "pid")
	res, err := Run(context.Background(), Profile{
		Name:           "kill-on-close",
		KillOnClose:    true,
		TimeoutSec:     20,
		AllowWriteDirs: []string{dir},
	}, helperArgs("spawn", pidFile))
	if err != nil {
		t.Fatalf("Run: %v (stderr: %s)", err, res.Stderr)
	}
	if res.ExitCode != 0 {
		t.Fatalf("exit = %d, stderr = %s", res.ExitCode, res.Stderr)
	}
	waitPIDGone(t, readPID(t, pidFile), 5*time.Second)
}

func TestRunDenyReadReportsUnenforced(t *testing.T) {
	res, err := Run(context.Background(), Profile{
		Name:         "deny-read",
		KillOnClose:  true,
		DenyReadDirs: []string{"secrets"},
	}, helperArgs("echo", "ok"))
	if err != nil {
		t.Fatalf("Run: %v (stderr: %s)", err, res.Stderr)
	}
	payload := resultJSON(t, res)
	if enforced, ok := payload["deny_read_enforced"]; !ok {
		t.Fatal("deny_read_enforced is missing from JSON result")
	} else if enforced != false {
		t.Fatalf("deny_read_enforced = %v, want false", enforced)
	}
	warnings, ok := payload["warnings"].([]any)
	if !ok || len(warnings) == 0 {
		t.Fatalf("deny_read_dirs warning is missing from JSON result: %s", mustJSON(t, res))
	}
}

func TestRunAppContainerEnforcesFilesystemNetworkAndChildBoundary(t *testing.T) {
	base := t.TempDir()
	work := filepath.Join(base, "work")
	denied := filepath.Join(base, "denied")
	unlisted := filepath.Join(base, "unlisted")
	for _, dir := range []string{work, denied, unlisted} {
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	denyFile := filepath.Join(denied, "secret.txt")
	unlistedFile := filepath.Join(unlisted, "secret.txt")
	for path := range map[string]struct{}{denyFile: {}, unlistedFile: {}} {
		if err := os.WriteFile(path, []byte("host-only"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	insideFile := filepath.Join(work, "appcontainer-write.txt")
	childFile := filepath.Join(work, "appcontainer-child-write.txt")
	childPIDFile := filepath.Join(work, "appcontainer-child.pid")
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()

	protectedPaths := []string{work, denied, denyFile, unlisted, unlistedFile}
	beforeACL := make(map[string]string, len(protectedPaths))
	for _, path := range protectedPaths {
		beforeACL[path] = appContainerTestSDDL(t, path)
	}

	probeEnv := map[string]string{
		"CREATECODE_APPCONTAINER_PROBE":       "1",
		"CREATECODE_APPCONTAINER_DENY_FILE":   denyFile,
		"CREATECODE_APPCONTAINER_UNLISTED":    unlistedFile,
		"CREATECODE_APPCONTAINER_INSIDE_FILE": insideFile,
		"CREATECODE_APPCONTAINER_CHILD_FILE":  childFile,
		"CREATECODE_APPCONTAINER_CHILD_PID":   childPIDFile,
		"CREATECODE_APPCONTAINER_LISTENER":    listener.Addr().String(),
	}
	for key, value := range probeEnv {
		t.Setenv(key, value)
	}

	executable, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	allowlist := make([]string, 0, len(probeEnv))
	for key := range probeEnv {
		allowlist = append(allowlist, key)
	}
	profile := Profile{
		Name:                "appcontainer-boundary-test",
		RequireAppContainer: true,
		AllowWriteDirs:      []string{work},
		DenyReadDirs:        []string{denied},
		EnvAllowlist:        allowlist,
		KillOnClose:         false,
		TimeoutSec:          30,
	}
	res, err := RunAt(context.Background(), profile, work, []string{executable, "-test.run=^TestAppContainerBoundaryHelper$"})
	if err != nil {
		t.Fatalf("RunAt AppContainer: %v (stdout: %s, stderr: %s)", err, res.Stdout, res.Stderr)
	}
	if res.ExitCode != 0 {
		t.Fatalf("exit = %d (stdout: %s, stderr: %s)", res.ExitCode, res.Stdout, res.Stderr)
	}
	if !res.AppContainerEnforced || !res.DenyReadEnforced {
		t.Fatalf("containment result flags = %+v", res)
	}
	if strings.Contains(strings.Join(res.Warnings, "\n"), "not enforced") {
		t.Fatalf("strict AppContainer returned an unenforced warning: %+v", res.Warnings)
	}
	if got, err := os.ReadFile(insideFile); err != nil || string(got) != "inside" {
		t.Fatalf("allowed AppContainer write = %q, err = %v", got, err)
	}
	if _, err := os.Stat(filepath.Join(denied, "appcontainer-denied-write.txt")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("AppContainer created a file under the explicitly denied root: err = %v", err)
	}
	pid := readPID(t, childPIDFile)
	waitAppContainerProcessGone(t, pid, 5*time.Second)

	for _, path := range protectedPaths {
		if got := appContainerTestSDDL(t, path); got != beforeACL[path] {
			t.Errorf("ACL was not restored for %q\nbefore: %s\nafter:  %s", path, beforeACL[path], got)
		}
	}
	for _, key := range []string{"TEMP", "USERPROFILE", "APPDATA", "LOCALAPPDATA", "HOME"} {
		value := appContainerTestOutputValue(res.Stdout, key)
		if value == "" {
			t.Errorf("helper did not report isolated %s", key)
			continue
		}
		if _, err := os.Stat(value); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("per-run %s path still exists after cleanup: %q, err=%v", key, value, err)
		}
	}
}

func TestAppContainerBoundaryHelper(t *testing.T) {
	if os.Getenv("CREATECODE_APPCONTAINER_PROBE") != "1" {
		return
	}
	denyFile := os.Getenv("CREATECODE_APPCONTAINER_DENY_FILE")
	unlistedFile := os.Getenv("CREATECODE_APPCONTAINER_UNLISTED")
	insideFile := os.Getenv("CREATECODE_APPCONTAINER_INSIDE_FILE")
	childFile := os.Getenv("CREATECODE_APPCONTAINER_CHILD_FILE")
	childPIDFile := os.Getenv("CREATECODE_APPCONTAINER_CHILD_PID")
	if os.Getenv("CREATECODE_APPCONTAINER_GRANDCHILD") == "1" {
		assertAppContainerDeniedPaths(t, denyFile, unlistedFile)
		if err := os.WriteFile(childFile, []byte("grandchild"), 0o600); err != nil {
			t.Fatalf("grandchild write inside allowed root: %v", err)
		}
		time.Sleep(30 * time.Second)
		return
	}
	if os.Getenv("CREATECODE_APPCONTAINER_CHILD") == "1" {
		assertAppContainerDeniedPaths(t, denyFile, unlistedFile)
		if err := os.WriteFile(childFile, []byte("child"), 0o600); err != nil {
			t.Fatalf("child write inside allowed root: %v", err)
		}
		grandchild := exec.Command(os.Args[0], "-test.run=^TestAppContainerBoundaryHelper$")
		grandchild.Env = append(os.Environ(), "CREATECODE_APPCONTAINER_GRANDCHILD=1")
		if err := grandchild.Start(); err != nil {
			t.Fatalf("start AppContainer grandchild: %v", err)
		}
		if err := os.WriteFile(childPIDFile, []byte(strconv.Itoa(grandchild.Process.Pid)), 0o600); err != nil {
			grandchild.Process.Kill()
			t.Fatalf("write grandchild pid: %v", err)
		}
		if err := grandchild.Process.Release(); err != nil {
			t.Fatalf("release grandchild process handle: %v", err)
		}
		return
	}

	assertAppContainerDeniedPaths(t, denyFile, unlistedFile)
	if err := os.WriteFile(insideFile, []byte("inside"), 0o600); err != nil {
		t.Fatalf("write inside allowed root: %v", err)
	}
	if !strings.HasSuffix(os.Getenv("USERPROFILE"), "profile") || !strings.Contains(os.Getenv("TEMP"), "createcode-appcontainer-") {
		t.Fatalf("host profile paths were not replaced: USERPROFILE=%q TEMP=%q", os.Getenv("USERPROFILE"), os.Getenv("TEMP"))
	}
	fmt.Fprintf(os.Stdout, "TEMP=%s\nUSERPROFILE=%s\nAPPDATA=%s\nLOCALAPPDATA=%s\nHOME=%s\n", os.Getenv("TEMP"), os.Getenv("USERPROFILE"), os.Getenv("APPDATA"), os.Getenv("LOCALAPPDATA"), os.Getenv("HOME"))
	address := os.Getenv("CREATECODE_APPCONTAINER_LISTENER")
	conn, err := net.DialTimeout("tcp", address, 750*time.Millisecond)
	if err == nil {
		conn.Close()
		t.Fatalf("AppContainer connected to host loopback listener %s", address)
	}

	child := exec.Command(os.Args[0], "-test.run=^TestAppContainerBoundaryHelper$")
	child.Env = append(os.Environ(), "CREATECODE_APPCONTAINER_CHILD=1")
	if err := child.Run(); err != nil {
		t.Fatalf("AppContainer child failed to inherit the filesystem boundary: %v", err)
	}
}

func TestAppContainerPathRejectsJunctionComponents(t *testing.T) {
	base := t.TempDir()
	target := filepath.Join(base, "target")
	link := filepath.Join(base, "junction")
	if err := os.MkdirAll(filepath.Join(target, "nested"), 0o700); err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command("cmd.exe", "/C", "mklink", "/J", link, target)
	if output, err := cmd.CombinedOutput(); err != nil {
		t.Skipf("junction creation is unavailable on this host: %v (%s)", err, output)
	}
	defer os.Remove(link)
	for _, path := range []string{link, filepath.Join(link, "nested")} {
		if _, err := appContainerPath(path, true); err == nil {
			t.Errorf("accepted a path through a junction: %s", path)
		}
	}
}

func assertAppContainerDeniedPaths(t *testing.T, paths ...string) {
	t.Helper()
	for _, path := range paths {
		if _, err := os.ReadFile(path); !os.IsPermission(err) {
			t.Fatalf("read of non-allowed path %q was not denied: %v", path, err)
		}
		if err := os.WriteFile(path+".attempt", []byte("escape"), 0o600); !os.IsPermission(err) {
			t.Fatalf("write to non-allowed path %q was not denied: %v", path, err)
		}
	}
}

func appContainerTestSDDL(t *testing.T, path string) string {
	t.Helper()
	sd, err := windows.GetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		t.Fatalf("read SDDL for %q: %v", path, err)
	}
	return sd.String()
}

func appContainerTestOutputValue(output, name string) string {
	for _, line := range strings.Split(output, "\n") {
		key, value, ok := strings.Cut(strings.TrimSpace(line), "=")
		if ok && strings.EqualFold(key, name) {
			return value
		}
	}
	return ""
}

func waitAppContainerProcessGone(t *testing.T, pid int, timeout time.Duration) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		h, err := windows.OpenProcess(windows.SYNCHRONIZE|windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid))
		if err != nil {
			if errors.Is(err, windows.ERROR_INVALID_PARAMETER) {
				return
			}
			t.Fatalf("open AppContainer grandchild %d: %v", pid, err)
		}
		event, waitErr := windows.WaitForSingleObject(h, 0)
		windows.CloseHandle(h)
		if waitErr != nil {
			t.Fatalf("wait for AppContainer grandchild %d: %v", pid, waitErr)
		}
		if event == windows.WAIT_OBJECT_0 {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("AppContainer grandchild %d remained alive after RunAt returned", pid)
}

func TestRunCaptureTruncatesOutput(t *testing.T) {
	const limit = 1 << 20
	const outputBytes = limit + 512*1024
	res, err := Run(context.Background(), Profile{
		Name:        "capture",
		KillOnClose: true,
		TimeoutSec:  30,
	}, helperArgs("bulk", strconv.Itoa(outputBytes)))
	if err != nil {
		t.Fatalf("Run: %v (stderr: %s)", err, res.Stderr)
	}
	if res.ExitCode != 0 {
		t.Fatalf("exit = %d, stderr = %s", res.ExitCode, res.Stderr)
	}
	if len(res.Stdout) > limit {
		t.Fatalf("captured %d bytes, want at most %d", len(res.Stdout), limit)
	}
	payload := resultJSON(t, res)
	if truncated, ok := payload["stdout_truncated"]; !ok || truncated != true {
		t.Fatalf("stdout_truncated = %v (present=%v), want true", truncated, ok)
	}
}

func TestRunWriteInspectionRequiresInspectDirs(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	concurrent := filepath.Join(dir, "concurrent.txt")
	if err := os.WriteFile(concurrent, []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	ready := filepath.Join(dir, "ready")
	release := filepath.Join(dir, "release")
	childFile := filepath.Join(dir, "child.txt")

	type outcome struct {
		res Result
		err error
	}
	done := make(chan outcome, 1)
	go func() {
		res, err := Run(context.Background(), Profile{
			Name:           "no-inspect",
			KillOnClose:    true,
			AllowWriteDirs: []string{"allowed"},
		}, helperArgs("hold", ready, release, childFile))
		done <- outcome{res: res, err: err}
	}()
	waitForFile(t, ready, 5*time.Second)
	if err := os.WriteFile(concurrent, []byte("external change"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(release, []byte("go"), 0o644); err != nil {
		t.Fatal(err)
	}
	out := <-done
	if out.err != nil {
		t.Fatalf("Run: %v (stderr: %s)", out.err, out.res.Stderr)
	}
	if len(out.res.WriteViolations) != 0 {
		t.Fatalf("unexpected write violations without inspect_dirs: %+v", out.res.WriteViolations)
	}
	payload := resultJSON(t, out.res)
	if enabled, ok := payload["inspection_enabled"]; !ok || enabled != false {
		t.Fatalf("inspection_enabled = %v (present=%v), want false", enabled, ok)
	}
}

func TestRunWriteInspection(t *testing.T) {
	dir := t.TempDir()
	t.Chdir(dir)
	if err := os.WriteFile(filepath.Join(dir, "existing.txt"), []byte("old"), 0o644); err != nil {
		t.Fatal(err)
	}
	res, err := Run(context.Background(), Profile{
		Name:           "writes",
		KillOnClose:    true,
		AllowWriteDirs: []string{"allowed"},
		InspectDirs:    []string{"."},
	}, helperArgs("write",
		filepath.Join(dir, "allowed", "new.txt"),
		filepath.Join(dir, "blocked", "new.txt"),
		filepath.Join(dir, "existing.txt"),
	))
	if err != nil {
		t.Fatalf("Run: %v (stderr: %s)", err, res.Stderr)
	}
	if res.ExitCode != 0 {
		t.Fatalf("exit = %d, stderr = %s", res.ExitCode, res.Stderr)
	}
	got := map[string]string{}
	for _, v := range res.WriteViolations {
		got[strings.ToLower(filepath.Clean(v.Path))] = v.Change
	}
	blocked := strings.ToLower(filepath.Clean(filepath.Join(dir, "blocked", "new.txt")))
	if got[blocked] != "created" {
		t.Fatalf("blocked write not reported: %+v", res.WriteViolations)
	}
	existing := strings.ToLower(filepath.Clean(filepath.Join(dir, "existing.txt")))
	if got[existing] != "modified" {
		t.Fatalf("modified file not reported: %+v", res.WriteViolations)
	}
	allowed := strings.ToLower(filepath.Clean(filepath.Join(dir, "allowed", "new.txt")))
	if _, ok := got[allowed]; ok {
		t.Fatalf("allowed write reported: %+v", res.WriteViolations)
	}
}

func resultJSON(t *testing.T, res Result) map[string]any {
	t.Helper()
	data := mustJSON(t, res)
	var payload map[string]any
	if err := json.Unmarshal([]byte(data), &payload); err != nil {
		t.Fatalf("decode result JSON: %v (%s)", err, data)
	}
	return payload
}

func mustJSON(t *testing.T, value any) string {
	t.Helper()
	data, err := json.Marshal(value)
	if err != nil {
		t.Fatalf("encode JSON: %v", err)
	}
	return string(data)
}

func waitForFile(t *testing.T, path string, timeout time.Duration) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if _, err := os.Stat(path); err == nil {
			return
		}
		time.Sleep(20 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %s", path)
}

func readPID(t *testing.T, path string) int {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read pid file: %v", err)
	}
	pid, err := strconv.Atoi(strings.TrimSpace(string(data)))
	if err != nil {
		t.Fatalf("parse pid: %v", err)
	}
	return pid
}

func waitPIDGone(t *testing.T, pid int, timeout time.Duration) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		if !processAlive(pid) {
			return
		}
		time.Sleep(50 * time.Millisecond)
	}
	t.Fatalf("process %d is still alive", pid)
}

func processAlive(pid int) bool {
	if pid <= 0 {
		return false
	}
	h, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, uint32(pid))
	if err != nil {
		return false
	}
	defer windows.CloseHandle(h)
	var code uint32
	if err := windows.GetExitCodeProcess(h, &code); err != nil {
		return true
	}
	return code == 259
}
