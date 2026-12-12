package main

import (
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

const fakeFlakyPackage = "example.com/createcode/internal/flaky"

func TestRetrySuccessMarksFlaky(t *testing.T) {
	st, calls := fakeGoState(t, "fail-once", true)
	jr, flaky := runJob(fakeGoJob(), st, false)

	if jr.Status != statusPassed {
		t.Fatalf("job status = %q, want %q", jr.Status, statusPassed)
	}
	if !jr.Flaky {
		t.Fatal("job should be marked flaky")
	}
	if len(jr.Steps) != 1 || !jr.Steps[0].Flaky || jr.Steps[0].ExitCode != 0 {
		t.Fatalf("step report = %+v, want flaky exit=0", jr.Steps)
	}
	if len(flaky) != 1 {
		t.Fatalf("flaky packages = %d, want 1", len(flaky))
	}
	if flaky[0].Package != fakeFlakyPackage {
		t.Fatalf("package = %q, want %q", flaky[0].Package, fakeFlakyPackage)
	}
	if len(flaky[0].Tests) != 1 || flaky[0].Tests[0] != "TestFlaky" {
		t.Fatalf("tests = %v, want [TestFlaky]", flaky[0].Tests)
	}
	if !strings.Contains(flaky[0].FirstError, "first run failed") {
		t.Fatalf("firstError = %q, want first-run failure", flaky[0].FirstError)
	}

	got := readCalls(t, calls)
	if len(got) != 2 {
		t.Fatalf("go calls = %v, want 2 calls", got)
	}
	if got[0] != "test -count=1 ./..." {
		t.Fatalf("first call = %q", got[0])
	}
	if got[1] != "test "+fakeFlakyPackage+" -count=1" {
		t.Fatalf("retry call = %q, want failed package only", got[1])
	}
}

func TestRetryFailureStaysFailed(t *testing.T) {
	st, calls := fakeGoState(t, "fail-always", true)
	jr, flaky := runJob(fakeGoJob(), st, false)

	if jr.Status != statusFailed {
		t.Fatalf("job status = %q, want %q", jr.Status, statusFailed)
	}
	if jr.Flaky {
		t.Fatal("job must not be marked flaky after a failed retry")
	}
	if len(flaky) != 0 {
		t.Fatalf("flaky packages = %v, want none", flaky)
	}
	if jr.Steps[0].ExitCode == 0 || jr.Steps[0].Flaky {
		t.Fatalf("step report = %+v, want failed non-flaky", jr.Steps[0])
	}
	if !strings.Contains(jr.Steps[0].Note, "retry failed") {
		t.Fatalf("step note = %q, want retry failure", jr.Steps[0].Note)
	}
	if got := readCalls(t, calls); len(got) != 2 {
		t.Fatalf("go calls = %v, want exactly one retry", got)
	}
}

func TestNoRetryDisablesRetry(t *testing.T) {
	st, calls := fakeGoState(t, "fail-once", false)
	jr, flaky := runJob(fakeGoJob(), st, false)

	if jr.Status != statusFailed {
		t.Fatalf("job status = %q, want %q", jr.Status, statusFailed)
	}
	if len(flaky) != 0 || jr.Flaky || jr.Steps[0].Flaky {
		t.Fatalf("no-retry run recorded flaky data: job=%+v flaky=%v", jr, flaky)
	}
	if got := readCalls(t, calls); len(got) != 1 {
		t.Fatalf("go calls = %v, want no retry", got)
	}
}

func TestNoRetryFlagEndToEnd(t *testing.T) {
	realGo, err := exec.LookPath("go")
	if err != nil {
		t.Fatalf("find real go: %v", err)
	}
	st, calls := fakeGoState(t, "fail-once", true)

	binary := filepath.Join(st.root, "ci-test")
	if runtime.GOOS == "windows" {
		binary += ".exe"
	}
	build := exec.Command(realGo, "build", "-o", binary, ".")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("build cmd/ci: %v\n%s", err, out)
	}

	cmd := exec.Command(binary, "-jobs", "go", "-no-retry", "-report", "report.json", "-logs", "logs", "-timeout", "10s")
	cmd.Dir = st.root
	out, err := cmd.CombinedOutput()
	t.Logf("cmd/ci output:\n%s", out)
	if err == nil {
		t.Fatalf("cmd/ci exited 0 with --no-retry, want failure\n%s", out)
	}
	var exitErr *exec.ExitError
	if !errors.As(err, &exitErr) || exitErr.ExitCode() != 1 {
		t.Fatalf("cmd/ci error = %v, want exit 1\n%s", err, out)
	}

	data, err := os.ReadFile(filepath.Join(st.root, "report.json"))
	if err != nil {
		t.Fatalf("read report: %v", err)
	}
	var rep struct {
		Result        string            `json:"result"`
		FlakyPackages []json.RawMessage `json:"flakyPackages"`
	}
	if err := json.Unmarshal(data, &rep); err != nil {
		t.Fatalf("unmarshal report: %v", err)
	}
	if rep.Result != statusFailed {
		t.Fatalf("report result = %q, want %q", rep.Result, statusFailed)
	}
	if rep.FlakyPackages == nil || len(rep.FlakyPackages) != 0 {
		t.Fatalf("report flakyPackages = %v, want empty array", rep.FlakyPackages)
	}

	testCalls := 0
	for _, call := range readCalls(t, calls) {
		if strings.HasPrefix(call, "test ") {
			testCalls++
		}
	}
	if testCalls != 1 {
		t.Fatalf("test calls = %d, want 1 without retry; calls=%v", testCalls, readCalls(t, calls))
	}
}

func TestReportIncludesFlakyPackages(t *testing.T) {
	st, _ := fakeGoState(t, "fail-once", true)
	jr, flaky := runJob(fakeGoJob(), st, false)

	rep := report{
		SchemaVersion: schemaVersion,
		StartedAtUTC:  "2026-10-26T00:00:00Z",
		FinishedAtUTC: "2026-10-26T00:00:01Z",
		Commit:        "deadbeef",
		Result:        finalResult([]jobReport{jr}),
		Flaky:         len(flaky) > 0,
		FlakyPackages: flaky,
		Jobs:          []jobReport{jr},
	}
	path := filepath.Join(st.root, "report.json")
	if err := writeReport(path, rep); err != nil {
		t.Fatalf("writeReport: %v", err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read report: %v", err)
	}

	var decoded struct {
		Result        string `json:"result"`
		Flaky         bool   `json:"flaky"`
		FlakyPackages []struct {
			Package    string   `json:"package"`
			Tests      []string `json:"tests"`
			FirstError string   `json:"firstError"`
		} `json:"flakyPackages"`
		Jobs []struct {
			Status string `json:"status"`
			Flaky  bool   `json:"flaky"`
			Steps  []struct {
				ExitCode int  `json:"exitCode"`
				Flaky    bool `json:"flaky"`
			} `json:"steps"`
		} `json:"jobs"`
	}
	if err := json.Unmarshal(data, &decoded); err != nil {
		t.Fatalf("unmarshal report: %v", err)
	}
	if decoded.Result != statusPassed || !decoded.Flaky {
		t.Fatalf("report result=%q flaky=%v, want passed flaky", decoded.Result, decoded.Flaky)
	}
	if len(decoded.FlakyPackages) != 1 {
		t.Fatalf("report flakyPackages = %v, want one entry", decoded.FlakyPackages)
	}
	entry := decoded.FlakyPackages[0]
	if entry.Package != fakeFlakyPackage || len(entry.Tests) != 1 || entry.Tests[0] != "TestFlaky" || entry.FirstError == "" {
		t.Fatalf("report flaky entry = %+v", entry)
	}
	if len(decoded.Jobs) != 1 || !decoded.Jobs[0].Flaky || len(decoded.Jobs[0].Steps) != 1 || !decoded.Jobs[0].Steps[0].Flaky || decoded.Jobs[0].Steps[0].ExitCode != 0 {
		t.Fatalf("report job = %+v, want flaky passed step", decoded.Jobs)
	}
}

func fakeGoJob() jobDef {
	return jobDef{
		id:    "go",
		title: "Go",
		steps: []stepDef{
			{
				name:    "test",
				kind:    "test",
				command: "go",
				args:    []string{"test", "-count=1", "./..."},
				dir:     ".",
				retry:   true,
			},
		},
	}
}

func fakeGoState(t *testing.T, mode string, retry bool) (*runState, string) {
	t.Helper()
	root := t.TempDir()
	binDir := filepath.Join(root, "fakebin")
	if err := os.MkdirAll(binDir, 0o755); err != nil {
		t.Fatalf("mkdir fakebin: %v", err)
	}
	calls := filepath.Join(root, "calls.txt")
	marker := filepath.Join(root, "fail-once.marker")

	name := "go"
	if runtime.GOOS == "windows" {
		name = "go.cmd"
	}
	script := unixFakeGoScript()
	if runtime.GOOS == "windows" {
		script = strings.ReplaceAll(windowsFakeGoScript(), "\n", "\r\n")
	}
	if err := os.WriteFile(filepath.Join(binDir, name), []byte(script), 0o755); err != nil {
		t.Fatalf("write fake go: %v", err)
	}

	t.Setenv("PATH", binDir+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("FAKE_GO_CALLS", calls)
	t.Setenv("FAKE_GO_MARKER", marker)
	t.Setenv("FAKE_GO_MODE", mode)
	return &runState{
		root:    root,
		logsDir: filepath.Join(root, ".ci-logs"),
		timeout: 0,
		retry:   retry,
	}, calls
}

func readCalls(t *testing.T, path string) []string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		t.Fatalf("read calls: %v", err)
	}
	lines := strings.Split(strings.ReplaceAll(string(data), "\r\n", "\n"), "\n")
	out := make([]string, 0, len(lines))
	for _, line := range lines {
		if line = strings.TrimSpace(line); line != "" {
			out = append(out, line)
		}
	}
	return out
}

func windowsFakeGoScript() string {
	return `@echo off
setlocal EnableDelayedExpansion
set "FAKE_ARGS=%*"
>>"%FAKE_GO_CALLS%" echo(!FAKE_ARGS!
if /i not "%~1"=="test" exit /b 0
if /i "%FAKE_GO_MODE%"=="fail-always" goto fail
if exist "%FAKE_GO_MARKER%" goto pass
:fail
echo === RUN   TestFlaky
echo --- FAIL: TestFlaky (0.01s)
echo     flaky_test.go:12: first run failed
echo FAIL
echo FAIL	example.com/createcode/internal/flaky	0.01s
echo FAIL
if /i "%FAKE_GO_MODE%"=="fail-always" exit /b 1
type nul > "%FAKE_GO_MARKER%"
exit /b 1
:pass
echo ok	example.com/createcode/internal/flaky
exit /b 0
`
}

func unixFakeGoScript() string {
	return `#!/bin/sh
printf '%s\n' "$*" >> "$FAKE_GO_CALLS"
if [ "${1:-}" != "test" ]; then
  exit 0
fi
fail() {
  printf '%s\n' '=== RUN   TestFlaky' '--- FAIL: TestFlaky (0.01s)' '    flaky_test.go:12: first run failed' 'FAIL' 'FAIL	example.com/createcode/internal/flaky	0.01s' 'FAIL'
  exit 1
}
if [ "${FAKE_GO_MODE:-}" = "fail-always" ]; then
  fail
fi
if [ -f "$FAKE_GO_MARKER" ]; then
  printf 'ok\t%s\n' 'example.com/createcode/internal/flaky'
  exit 0
fi
: > "$FAKE_GO_MARKER"
fail
`
}
