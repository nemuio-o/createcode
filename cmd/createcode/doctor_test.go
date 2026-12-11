package main

import (
	"encoding/json"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestDoctorJSONReport(t *testing.T) {
	isolateHomeDir(t)
	t.Chdir(t.TempDir())
	dummy := "sk-doctor-dummy-secret-8765"
	t.Setenv("CREATECODE_API_KEY", dummy)

	out := captureStdout(t, func() {
		if err := doctorCmd([]string{"--json"}); err != nil {
			t.Fatal(err)
		}
	})
	if strings.Contains(out, dummy) {
		t.Fatalf("doctor --json leaked the API key: %s", out)
	}
	var report struct {
		GeneratedAt string `json:"generatedAt"`
		Version     struct {
			Version string `json:"version"`
			Commit  string `json:"commit"`
			Date    string `json:"date"`
		} `json:"version"`
		Checks []struct {
			ID     string `json:"id"`
			Status string `json:"status"`
		} `json:"checks"`
	}
	if err := json.Unmarshal([]byte(out), &report); err != nil {
		t.Fatalf("doctor --json is not valid JSON: %v\n%s", err, out)
	}
	if report.GeneratedAt == "" || report.Version.Version == "" || len(report.Checks) == 0 {
		t.Fatalf("incomplete report: %+v", report)
	}
	if !strings.Contains(out, "****8765") {
		t.Fatalf("provider key is not masked: %s", out)
	}
}

func TestDoctorHumanOutputUnchanged(t *testing.T) {
	isolateHomeDir(t)
	// doctorCmd initializes a workspace, which shells out to `go env`. The Go
	// command may start a telemetry sidecar that writes under this isolated
	// XDG_CONFIG_HOME after `go env` exits, racing TempDir cleanup. Disable it
	// only in this test's temporary HOME before starting that subprocess.
	if output, err := exec.Command("go", "telemetry", "off").CombinedOutput(); err != nil {
		t.Fatalf("disable Go telemetry in isolated HOME: %v\n%s", err, output)
	}
	dbPath := filepath.Join(t.TempDir(), "doctor.db")
	t.Setenv("CREATECODE_DB", dbPath)
	t.Setenv("CREATECODE_SECRETS", filepath.Join(t.TempDir(), "secrets.json"))
	t.Setenv("CREATECODE_API_KEY", "")
	t.Setenv("COMMANDCODE_API_KEY", "")

	out := captureStdout(t, func() {
		if err := doctorCmd([]string{"--cwd", "."}); err != nil {
			t.Fatal(err)
		}
	})
	for _, want := range []string{"config:   FAIL -", "database: ok (" + dbPath, "provider: skipped (no API key)", "verify:  "} {
		if !strings.Contains(out, want) {
			t.Fatalf("doctor output missing %q:\n%s", want, out)
		}
	}
}

func TestDoctorRejectsUnknownFlag(t *testing.T) {
	if err := doctorCmd([]string{"--nope"}); err == nil {
		t.Fatal("doctor accepted an unknown flag")
	}
}
