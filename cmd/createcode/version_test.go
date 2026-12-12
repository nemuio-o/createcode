package main

import (
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestVersionOutput(t *testing.T) {
	origVersion, origCommit, origDate := buildVersion, buildCommit, buildDate
	defer func() {
		buildVersion, buildCommit, buildDate = origVersion, origCommit, origDate
	}()

	buildVersion, buildCommit, buildDate = "dev", "", ""
	line, err := versionOutput(nil)
	if err != nil {
		t.Fatalf("versionOutput() error = %v", err)
	}
	if line != "createcode dev" {
		t.Fatalf("versionOutput() = %q, want %q", line, "createcode dev")
	}
	jsonLine, err := versionOutput([]string{"--json"})
	if err != nil {
		t.Fatalf("versionOutput(--json) error = %v", err)
	}
	if jsonLine != `{"version":"dev","commit":"","date":""}` {
		t.Fatalf("versionOutput(--json) = %q", jsonLine)
	}

	buildVersion, buildCommit, buildDate = "1.2.3", "abc1234", "2026-10-24T12:34:56Z"
	line, err = versionOutput(nil)
	if err != nil {
		t.Fatalf("versionOutput() error = %v", err)
	}
	if line != "createcode 1.2.3 (abc1234) 2026-10-24T12:34:56Z" {
		t.Fatalf("versionOutput() = %q", line)
	}
	jsonLine, err = versionOutput([]string{"--json"})
	if err != nil {
		t.Fatalf("versionOutput(--json) error = %v", err)
	}
	if jsonLine != `{"version":"1.2.3","commit":"abc1234","date":"2026-10-24T12:34:56Z"}` {
		t.Fatalf("versionOutput(--json) = %q", jsonLine)
	}
}

func TestVersionOutputCheck(t *testing.T) {
	isolateHomeDir(t)
	origVersion := buildVersion
	defer func() { buildVersion = origVersion }()
	buildVersion = "0.0.3"

	t.Setenv("CREATECODE_UPDATE_URL", "")
	line, err := versionOutput([]string{"--check"})
	if err != nil {
		t.Fatalf("versionOutput(--check) error = %v", err)
	}
	if !strings.Contains(line, "未構成") {
		t.Fatalf("versionOutput(--check) = %q, want 未構成", line)
	}

	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"version":"0.1.0"}`)
	}))
	defer ts.Close()
	t.Setenv("CREATECODE_UPDATE_URL", ts.URL)
	line, err = versionOutput([]string{"--check"})
	if err != nil {
		t.Fatalf("versionOutput(--check) error = %v", err)
	}
	if !strings.Contains(line, "更新あり（0.1.0）") {
		t.Fatalf("versionOutput(--check) = %q, want 更新あり（0.1.0）", line)
	}

	if _, err := versionOutput([]string{"--json", "--check"}); err == nil {
		t.Fatal("versionOutput(--json --check) should fail")
	}
}
