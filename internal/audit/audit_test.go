package audit

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"testing"
	"time"
)

func TestRunAllChecksExecuteAndPass(t *testing.T) {
	spec := Spec{Checks: []Check{
		ShellCheck("first", "exit 0"),
		ShellCheck("second", "echo hello"),
	}}
	res := Run(context.Background(), spec)
	if !res.Passed || len(res.Checks) != 2 {
		t.Fatalf("result = %+v", res)
	}
	if !res.Checks[0].Passed || !res.Checks[1].Passed {
		t.Fatalf("checks = %+v", res.Checks)
	}
	if !strings.Contains(res.Checks[1].Stdout, "hello") {
		t.Fatalf("stdout = %q", res.Checks[1].Stdout)
	}
}

func TestRunOneFailureStillRunsTheRest(t *testing.T) {
	spec := Spec{Checks: []Check{
		ShellCheck("fails", "exit 1"),
		ShellCheck("runs", "echo second"),
	}}
	res := Run(context.Background(), spec)
	if res.Passed {
		t.Fatal("audit passed with a failing check")
	}
	if len(res.Checks) != 2 {
		t.Fatalf("checks = %d, want 2", len(res.Checks))
	}
	if res.Checks[0].Passed || !res.Checks[1].Passed {
		t.Fatalf("checks = %+v", res.Checks)
	}
	if res.Checks[0].ExitCode != 1 || !strings.Contains(res.Checks[0].Error, "exit code 1") {
		t.Fatalf("failed check = %+v", res.Checks[0])
	}
	if !strings.Contains(res.Checks[1].Stdout, "second") {
		t.Fatalf("second stdout = %q", res.Checks[1].Stdout)
	}
}

func TestRunEmptySpecFailsClosed(t *testing.T) {
	res := Run(context.Background(), Spec{})
	if res.Passed || res.Checks == nil {
		t.Fatalf("result = %+v", res)
	}
	if len(res.Checks) != 0 {
		t.Fatalf("checks = %+v", res.Checks)
	}
}

func TestRunExpectExit(t *testing.T) {
	pass := Check{Name: "three", Command: ShellCheck("", "exit 3").Command, ExpectExit: 3}
	if res := Run(context.Background(), Spec{Checks: []Check{pass}}); !res.Passed {
		t.Fatalf("expected exit 3 result = %+v", res)
	}
	fail := Check{Name: "three", Command: ShellCheck("", "exit 3").Command, ExpectExit: 0}
	if res := Run(context.Background(), Spec{Checks: []Check{fail}}); res.Passed {
		t.Fatalf("unexpected pass: %+v", res)
	}
}

func TestRunTimeout(t *testing.T) {
	check := helperCheck(t, "sleep", nil)
	check.TimeoutSec = 1
	started := time.Now()
	res := Run(context.Background(), Spec{Checks: []Check{check}})
	if res.Passed {
		t.Fatal("timed out check passed")
	}
	if !res.Checks[0].TimedOut || !strings.Contains(res.Checks[0].Error, "timed out") {
		t.Fatalf("check = %+v", res.Checks[0])
	}
	if elapsed := time.Since(started); elapsed > 30*time.Second {
		t.Fatalf("timeout took %v", elapsed)
	}
}

func TestRunNegativeExpectExitFailsClosed(t *testing.T) {
	res := Run(context.Background(), Spec{Checks: []Check{
		ShellCheck("negative", "exit 0"),
	}})
	if res.Checks[0].ExpectedExit != 0 {
		t.Fatalf("default expected exit = %d", res.Checks[0].ExpectedExit)
	}
	check := ShellCheck("negative", "exit 0")
	check.ExpectExit = -1
	res = Run(context.Background(), Spec{Checks: []Check{check}})
	if res.Passed || res.Checks[0].Error != "expect_exit must be >= 0" {
		t.Fatalf("result = %+v", res)
	}
}

func TestRunMissingCommandFailsClosed(t *testing.T) {
	res := Run(context.Background(), Spec{Checks: []Check{{
		Name:       "missing",
		Command:    []string{"createcode-audit-command-that-does-not-exist"},
		TimeoutSec: 5,
	}}})
	if res.Passed || len(res.Checks) != 1 {
		t.Fatalf("result = %+v", res)
	}
	if res.Checks[0].Passed || res.Checks[0].ExitCode != -1 || res.Checks[0].Error == "" {
		t.Fatalf("check = %+v", res.Checks[0])
	}
}

func TestRunMasksSecretEnvironmentValues(t *testing.T) {
	t.Setenv("AUDIT_TEST_API_KEY", "key-value-123")
	t.Setenv("AUDIT_TEST_TOKEN", "token-value-456")
	t.Setenv("AUDIT_TEST_PASSWORD", "pw1")
	t.Setenv("AUDIT_TEST_SAFE", "safe-value")
	res := Run(context.Background(), Spec{Checks: []Check{helperCheck(t, "secrets", nil)}})
	if !res.Passed {
		t.Fatalf("result = %+v", res)
	}
	out := res.Checks[0].Stdout
	for _, secret := range []string{"key-value-123", "token-value-456", "pw1"} {
		if strings.Contains(out, secret) {
			t.Fatalf("output leaked %q: %q", secret, out)
		}
	}
	if !strings.Contains(out, "safe-value") || !strings.Contains(out, "***") {
		t.Fatalf("output = %q", out)
	}
}

func TestRunMasksSecretStderr(t *testing.T) {
	t.Setenv("AUDIT_TEST_TOKEN", "stderr-token-999")
	res := Run(context.Background(), Spec{Checks: []Check{helperCheck(t, "secrets-stderr", nil)}})
	if !res.Passed {
		t.Fatalf("result = %+v", res)
	}
	if strings.Contains(res.Checks[0].Stderr, "stderr-token-999") || !strings.Contains(res.Checks[0].Stderr, "***") {
		t.Fatalf("stderr = %q", res.Checks[0].Stderr)
	}
}

func TestMaskOneCharacterSecret(t *testing.T) {
	secrets := secretValues([]string{"AUDIT_TEST_PASSWORD=1"})
	if got := mask("value=1 12", secrets); got != "value=*** ***2" {
		t.Fatalf("masked = %q", got)
	}
}

func TestRunKeepsLastFiftyLines(t *testing.T) {
	res := Run(context.Background(), Spec{Checks: []Check{helperCheck(t, "lines", nil)}})
	if !res.Passed {
		t.Fatalf("result = %+v", res)
	}
	lines := strings.Split(res.Checks[0].Stdout, "\n")
	if len(lines) != 50 {
		t.Fatalf("lines = %d, want 50: %q", len(lines), res.Checks[0].Stdout)
	}
	if lines[0] != "line-11" || lines[49] != "line-60" {
		t.Fatalf("tail = %q ... %q", lines[0], lines[49])
	}
}

func TestRunUsesCwd(t *testing.T) {
	dir := t.TempDir()
	check := helperCheck(t, "cwd", nil)
	check.Cwd = dir
	res := Run(context.Background(), Spec{Checks: []Check{check}})
	if !res.Passed {
		t.Fatalf("result = %+v", res)
	}
	if strings.TrimSpace(res.Checks[0].Stdout) != dir {
		t.Fatalf("cwd output = %q, want %q", res.Checks[0].Stdout, dir)
	}
}

func TestRunStopsEveryCheckWhenContextCanceled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	res := Run(ctx, Spec{Checks: []Check{
		ShellCheck("one", "echo one"),
		ShellCheck("two", "echo two"),
	}})
	if res.Passed || len(res.Checks) != 2 {
		t.Fatalf("result = %+v", res)
	}
	for _, check := range res.Checks {
		if check.Passed || check.Error == "" {
			t.Fatalf("check = %+v", check)
		}
	}
}

func TestLoadFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "audit.json")
	data, err := json.Marshal(Spec{Goal: "ship", Checks: []Check{{Name: "ok", Command: []string{"go", "version"}}}})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	spec, err := LoadFile(path)
	if err != nil || spec.Goal != "ship" || len(spec.Checks) != 1 || spec.Checks[0].Name != "ok" {
		t.Fatalf("spec = %+v, err = %v", spec, err)
	}
}

func TestParseInline(t *testing.T) {
	spec, err := Parse([]byte(`{"goal":"inline","checks":[{"name":"ok","command":["go","version"]}]}`))
	if err != nil || spec.Goal != "inline" || len(spec.Checks) != 1 || spec.Checks[0].Name != "ok" {
		t.Fatalf("spec = %+v, err = %v", spec, err)
	}
}

func TestLoadFileRejectsInvalidJSON(t *testing.T) {
	path := filepath.Join(t.TempDir(), "audit.json")
	if err := os.WriteFile(path, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadFile(path); err == nil {
		t.Fatal("invalid JSON was accepted")
	}
}

// TestAuditHelperProcess is the child process used by the checks above. It is a
// no-op in a normal test run.
func TestAuditHelperProcess(t *testing.T) {
	mode := os.Getenv("AUDIT_HELPER_MODE")
	if mode == "" {
		return
	}
	switch mode {
	case "sleep":
		time.Sleep(10 * time.Second)
	case "secrets":
		for _, name := range []string{"AUDIT_TEST_API_KEY", "AUDIT_TEST_TOKEN", "AUDIT_TEST_PASSWORD", "AUDIT_TEST_SAFE"} {
			os.Stdout.WriteString(os.Getenv(name) + " ")
		}
	case "secrets-stderr":
		os.Stderr.WriteString(os.Getenv("AUDIT_TEST_TOKEN"))
		os.Stdout.WriteString("ok")
	case "lines":
		for i := 1; i <= 60; i++ {
			os.Stdout.WriteString("line-" + strconv.Itoa(i) + "\n")
		}
	case "cwd":
		dir, _ := os.Getwd()
		os.Stdout.WriteString(dir)
	default:
		os.Exit(90)
	}
	os.Exit(0)
}

func helperCheck(t *testing.T, mode string, extraEnv map[string]string) Check {
	t.Helper()
	t.Setenv("AUDIT_HELPER_MODE", mode)
	for k, v := range extraEnv {
		t.Setenv(k, v)
	}
	return Check{
		Name:       mode,
		Command:    []string{os.Args[0], "-test.run=^TestAuditHelperProcess$"},
		TimeoutSec: 30,
	}
}

func TestSecretValuesLongestFirst(t *testing.T) {
	env := []string{"A_TOKEN=abcd", "B_KEY=abcdefgh"}
	got := secretValues(env)
	if len(got) != 2 || got[0] != "abcdefgh" {
		t.Fatalf("secret values = %#v", got)
	}
}

func TestShellCheckUsesPlatformShell(t *testing.T) {
	check := ShellCheck("x", "exit 0")
	if runtime.GOOS == "windows" && check.Command[0] != "cmd" {
		t.Fatalf("windows shell = %#v", check.Command)
	}
	if runtime.GOOS != "windows" && check.Command[0] != "sh" {
		t.Fatalf("unix shell = %#v", check.Command)
	}
}
