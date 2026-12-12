package remote

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

const testConfig = `{"hosts":{"box":{"host":"example.test","user":"tester","port":2222,"identity":"/keys/id_ed25519","workdir":"/srv/work dir"},"plain":{"host":"plain.example"}}}`

const fakeSSHWindows = `@echo off
if defined FAKE_LOG >>"%FAKE_LOG%" echo %*
if "%FAKE_MODE%"=="timeout" (
  ping -n 30 127.0.0.1 >nul
  exit /b 0
)
if "%FAKE_MODE%"=="big" (
  type "%FAKE_BIG%"
  exit /b 0
)
if defined FAKE_STDOUT echo %FAKE_STDOUT%
if defined FAKE_STDERR echo %FAKE_STDERR% 1>&2
if defined FAKE_EXIT exit /b %FAKE_EXIT%
exit /b 0
`

const fakeSSHUnix = `#!/bin/sh
if [ -n "$FAKE_LOG" ]; then
  printf '%s\n' "$@" >> "$FAKE_LOG"
fi
case "$FAKE_MODE" in
  timeout) sleep 30 ;;
  big) cat "$FAKE_BIG" ;;
esac
[ -n "$FAKE_STDOUT" ] && printf '%s\n' "$FAKE_STDOUT"
[ -n "$FAKE_STDERR" ] && printf '%s\n' "$FAKE_STDERR" >&2
exit "${FAKE_EXIT:-0}"
`

const fakeSCPWindows = `@echo off
if defined FAKE_SCP_LOG >>"%FAKE_SCP_LOG%" echo %*
if defined FAKE_SCP_STDERR echo %FAKE_SCP_STDERR% 1>&2
if defined FAKE_SCP_EXIT exit /b %FAKE_SCP_EXIT%
exit /b 0
`

const fakeSCPUnix = `#!/bin/sh
if [ -n "$FAKE_SCP_LOG" ]; then
  printf '%s\n' "$@" >> "$FAKE_SCP_LOG"
fi
[ -n "$FAKE_SCP_STDERR" ] && printf '%s\n' "$FAKE_SCP_STDERR" >&2
exit "${FAKE_SCP_EXIT:-0}"
`

func writeTestConfig(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "ssh.json")
	if err := os.WriteFile(path, []byte(testConfig), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CREATECODE_SSH_CONFIG", path)
	return path
}

func installFakes(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	if runtime.GOOS == "windows" {
		writeFile(t, filepath.Join(dir, "ssh.cmd"), fakeSSHWindows)
		writeFile(t, filepath.Join(dir, "scp.cmd"), fakeSCPWindows)
	} else {
		writeFile(t, filepath.Join(dir, "ssh"), fakeSSHUnix)
		writeFile(t, filepath.Join(dir, "scp"), fakeSCPUnix)
		if err := os.Chmod(filepath.Join(dir, "ssh"), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(filepath.Join(dir, "scp"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
}

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func readLog(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read fake log: %v", err)
	}
	return string(data)
}

func TestRunSuccessAndArguments(t *testing.T) {
	writeTestConfig(t)
	installFakes(t)
	logPath := filepath.Join(t.TempDir(), "args.log")
	t.Setenv("FAKE_LOG", logPath)
	t.Setenv("FAKE_STDOUT", "remote-out")
	t.Setenv("FAKE_STDERR", "remote-err")

	stdout, stderr, exit := NewRunner().Run(context.Background(), "box", []string{"echo", "hello world"}, 5*time.Second)
	if exit != 0 || strings.TrimSpace(stdout) != "remote-out" || strings.TrimSpace(stderr) != "remote-err" {
		t.Fatalf("Run = stdout=%q stderr=%q exit=%d", stdout, stderr, exit)
	}
	log := readLog(t, logPath)
	for _, want := range []string{"BatchMode=yes", "StrictHostKeyChecking=accept-new", "2222", "/keys/id_ed25519", "tester@example.test", "cd -- '/srv/work dir' && 'echo' 'hello world'"} {
		if !strings.Contains(log, want) {
			t.Fatalf("fake ssh args %q missing %q", log, want)
		}
	}
	if runtime.GOOS != "windows" {
		lines := strings.Split(strings.TrimSuffix(log, "\n"), "\n")
		if got := lines[len(lines)-1]; got != "cd -- '/srv/work dir' && 'echo' 'hello world'" {
			t.Fatalf("remote command = %q", got)
		}
	}
}

func TestRunInCwdOverride(t *testing.T) {
	writeTestConfig(t)
	installFakes(t)
	logPath := filepath.Join(t.TempDir(), "args.log")
	t.Setenv("FAKE_LOG", logPath)

	_, _, exit := NewRunner().RunIn(context.Background(), "box", "/tmp/other dir", []string{"pwd"}, 5*time.Second)
	if exit != 0 {
		t.Fatalf("exit = %d", exit)
	}
	if log := readLog(t, logPath); !strings.Contains(log, "cd -- '/tmp/other dir' && 'pwd'") {
		t.Fatalf("cwd override missing from %q", log)
	}
}

func TestRunFailureExitCode(t *testing.T) {
	writeTestConfig(t)
	installFakes(t)
	t.Setenv("FAKE_STDOUT", "partial")
	t.Setenv("FAKE_STDERR", "boom")
	t.Setenv("FAKE_EXIT", "7")

	stdout, stderr, exit := NewRunner().Run(context.Background(), "box", []string{"false"}, 5*time.Second)
	if exit != 7 {
		t.Fatalf("exit = %d, want 7", exit)
	}
	if !strings.Contains(stdout, "partial") || !strings.Contains(stderr, "boom") {
		t.Fatalf("stdout=%q stderr=%q", stdout, stderr)
	}
}

func TestRunTimeoutKillsTree(t *testing.T) {
	writeTestConfig(t)
	installFakes(t)
	t.Setenv("FAKE_MODE", "timeout")

	start := time.Now()
	_, stderr, exit := NewRunner().Run(context.Background(), "box", []string{"sleep"}, 400*time.Millisecond)
	elapsed := time.Since(start)
	if exit != -1 {
		t.Fatalf("exit = %d, want -1", exit)
	}
	if !strings.Contains(stderr, "timed out") {
		t.Fatalf("stderr = %q", stderr)
	}
	if elapsed > 10*time.Second {
		t.Fatalf("timeout took %s", elapsed)
	}
}

func TestRunCancellation(t *testing.T) {
	writeTestConfig(t)
	installFakes(t)
	t.Setenv("FAKE_MODE", "timeout")

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	var stderr string
	var exit int
	go func() {
		_, stderr, exit = NewRunner().Run(ctx, "box", []string{"sleep"}, 0)
		close(done)
	}()
	time.Sleep(200 * time.Millisecond)
	cancel()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("cancelled run did not return")
	}
	if exit != -1 || !strings.Contains(stderr, "cancelled") {
		t.Fatalf("stderr=%q exit=%d", stderr, exit)
	}
}

func TestRunUnknownHostRejected(t *testing.T) {
	writeTestConfig(t)
	installFakes(t)
	logPath := filepath.Join(t.TempDir(), "args.log")
	t.Setenv("FAKE_LOG", logPath)

	_, stderr, exit := NewRunner().Run(context.Background(), "not-configured", []string{"echo", "hi"}, 5*time.Second)
	if exit != -1 || !strings.Contains(stderr, "unknown ssh host") {
		t.Fatalf("stderr=%q exit=%d", stderr, exit)
	}
	if _, err := os.Stat(logPath); !os.IsNotExist(err) {
		t.Fatalf("fake ssh ran for an unknown host: err=%v", err)
	}
}

func TestRunOutputTruncation(t *testing.T) {
	writeTestConfig(t)
	installFakes(t)
	bigPath := filepath.Join(t.TempDir(), "big.txt")
	if err := os.WriteFile(bigPath, bytes.Repeat([]byte("A"), MaxOutput+4096), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("FAKE_MODE", "big")
	t.Setenv("FAKE_BIG", bigPath)

	stdout, _, exit := NewRunner().Run(context.Background(), "box", []string{"cat", "big"}, 10*time.Second)
	if exit != 0 {
		t.Fatalf("exit = %d", exit)
	}
	if !strings.Contains(stdout, "output truncated at") {
		t.Fatalf("missing truncation marker (len=%d)", len(stdout))
	}
	if !strings.HasPrefix(stdout, "AAAA") {
		t.Fatalf("stdout prefix = %q", stdout[:min(8, len(stdout))])
	}
	if len(stdout) > MaxOutput+128 {
		t.Fatalf("stdout length = %d, want <= %d", len(stdout), MaxOutput+128)
	}
}

func TestCopyToAndFrom(t *testing.T) {
	writeTestConfig(t)
	installFakes(t)
	logPath := filepath.Join(t.TempDir(), "scp.log")
	t.Setenv("FAKE_SCP_LOG", logPath)
	r := NewRunner()

	local := filepath.Join(t.TempDir(), "local file.txt")
	if err := os.WriteFile(local, []byte("data"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := r.CopyTo(context.Background(), "box", local, "/remote/dir/a b.txt"); err != nil {
		t.Fatalf("CopyTo: %v", err)
	}
	log := readLog(t, logPath)
	for _, want := range []string{"BatchMode=yes", "2222", "/keys/id_ed25519", "tester@example.test:'/remote/dir/a b.txt'"} {
		if !strings.Contains(log, want) {
			t.Fatalf("scp args %q missing %q", log, want)
		}
	}

	if err := r.CopyFrom(context.Background(), "box", "/remote/out.txt", filepath.Join(t.TempDir(), "out.txt")); err != nil {
		t.Fatalf("CopyFrom: %v", err)
	}
}

func TestCopyFailureReturnsStderr(t *testing.T) {
	writeTestConfig(t)
	installFakes(t)
	t.Setenv("FAKE_SCP_STDERR", "permission denied")
	t.Setenv("FAKE_SCP_EXIT", "3")

	err := NewRunner().CopyTo(context.Background(), "box", "local", "/remote")
	if err == nil || !strings.Contains(err.Error(), "permission denied") {
		t.Fatalf("err = %v", err)
	}
}

func TestQuoteCommand(t *testing.T) {
	cases := []struct {
		args []string
		want string
	}{
		{[]string{"rm", "-rf", "/"}, "'rm' '-rf' '/'"},
		{[]string{"echo", "a b"}, "'echo' 'a b'"},
		{[]string{"printf", "it's"}, `'printf' 'it'\''s'`},
		{[]string{"x", "$(touch /tmp/pwned); rm -rf /"}, `'x' '$(touch /tmp/pwned); rm -rf /'`},
		{[]string{""}, "''"},
	}
	for _, tc := range cases {
		if got := quoteCommand(tc.args); got != tc.want {
			t.Errorf("quoteCommand(%q) = %q, want %q", tc.args, got, tc.want)
		}
	}
	if got, want := quoteCommand([]string{"echo", "a; rm -rf /"}), `'echo' 'a; rm -rf /'`; got != want {
		t.Errorf("semicolon command = %q, want %q", got, want)
	}
}

func TestRemoteCommandAndPathQuoting(t *testing.T) {
	if got := remoteCommand("", "", "echo hi"); got != "echo hi" {
		t.Fatalf("no cwd = %q", got)
	}
	if got := remoteCommand("/work", "/override", "echo hi"); got != "cd -- '/override' && echo hi" {
		t.Fatalf("cwd precedence = %q", got)
	}
	if got := remoteCommand("/work dir", "", "echo hi"); got != "cd -- '/work dir' && echo hi" {
		t.Fatalf("workdir = %q", got)
	}
	for _, tc := range []struct{ in, want string }{
		{"/a/b.txt", "/a/b.txt"},
		{"/a b/c", "'/a b/c'"},
		{"~/file", "~/file"},
		{"-rf", "./-rf"},
		{"/a'b", `'/a'\''b'`},
	} {
		if got := quoteRemotePath(tc.in); got != tc.want {
			t.Errorf("quoteRemotePath(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestLoadConfigValidation(t *testing.T) {
	dir := t.TempDir()
	write := func(name, body string, mode os.FileMode) string {
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, []byte(body), mode); err != nil {
			t.Fatal(err)
		}
		return path
	}

	if _, err := LoadConfig(filepath.Join(dir, "missing.json")); err == nil {
		t.Fatal("missing config must fail")
	}
	cfg, err := LoadConfig(write("ok.json", testConfig, 0o600))
	if err != nil {
		t.Fatalf("valid config: %v", err)
	}
	h, err := cfg.Lookup("plain")
	if err != nil {
		t.Fatalf("plain host: %v", err)
	}
	if h.destination("plain") != "plain.example" {
		t.Fatalf("destination = %q", h.destination("plain"))
	}
	if _, err := cfg.Lookup("nope"); !errors.Is(err, ErrUnknownHost) {
		t.Fatalf("unknown host err = %v", err)
	}

	for _, tc := range []struct {
		name string
		body string
	}{
		{"bad-json.json", `{`},
		{"bad-alias.json", `{"hosts":{"-oProxyCommand=x":{}}}`},
		{"bad-host.json", `{"hosts":{"a":{"host":"-oProxyCommand=x"}}}`},
		{"bad-user.json", `{"hosts":{"a":{"user":"bad user"}}}`},
		{"bad-port.json", `{"hosts":{"a":{"port":70000}}}`},
	} {
		path := write(tc.name, tc.body, 0o600)
		cfg, err := LoadConfig(path)
		if err != nil {
			continue
		}
		alias := "a"
		if strings.Contains(tc.name, "alias") {
			alias = "-oProxyCommand=x"
		}
		if _, err := cfg.Lookup(alias); err == nil {
			t.Fatalf("%s: expected validation error", tc.name)
		}
	}

	if runtime.GOOS != "windows" {
		path := write("loose.json", testConfig, 0o644)
		if err := os.Chmod(path, 0o644); err != nil {
			t.Fatal(err)
		}
		if _, err := LoadConfig(path); err == nil {
			t.Fatal("group/other-readable config must be rejected")
		}
	}
}
