package diagnostics

import (
	"context"
	"encoding/json"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nemuio-o/createcode/internal/config"
	"github.com/nemuio-o/createcode/internal/testenv"
)

func isolateHome(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("APPDATA", filepath.Join(home, "appdata"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, "config"))
	testenv.DisableGoTelemetry(t)
	return home
}

func TestDefaultProbesCoverExpectedIDs(t *testing.T) {
	probes := DefaultProbes(Options{CWD: t.TempDir()})
	want := []string{"config", "credentials", "workspace", "git", "go", "node", "provider", "disk", "logs", "port"}
	if len(probes) != len(want) {
		t.Fatalf("probes = %d, want %d", len(probes), len(want))
	}
	for i, id := range want {
		if probes[i].ID != id {
			t.Fatalf("probe[%d] = %q, want %q", i, probes[i].ID, id)
		}
		if probes[i].Name == "" || probes[i].Run == nil {
			t.Fatalf("probe %q is incomplete", id)
		}
	}
}

func TestCollectReportShapeAndSecretMasking(t *testing.T) {
	isolateHome(t)
	cwd := t.TempDir()
	dummy := "sk-diagnostic-dummy-secret-1234"
	secretPath := filepath.Join(t.TempDir(), "secrets.json")
	t.Setenv("CREATECODE_SECRETS", secretPath)
	t.Setenv("CREATECODE_API_KEY", dummy)
	if err := os.WriteFile(secretPath, []byte(`{"api_key":"`+dummy+`"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(cwd, ".createcode"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cwd, ".createcode", "config"), []byte("model = test-model\n"), 0o600); err != nil {
		t.Fatal(err)
	}

	report := Collect(context.Background(), Options{CWD: cwd, Version: Version{Version: "1.2.3", Commit: "abc", Date: "2026-10-24"}})
	if report.GeneratedAt.IsZero() {
		t.Fatal("generatedAt is zero")
	}
	if report.Version.Version != "1.2.3" || report.Version.Commit != "abc" || report.Version.Date != "2026-10-24" {
		t.Fatalf("version = %+v", report.Version)
	}
	if len(report.Checks) != 10 {
		t.Fatalf("checks = %d, want 10", len(report.Checks))
	}
	for _, c := range report.Checks {
		switch c.Status {
		case StatusOK, StatusWarn, StatusFail:
		default:
			t.Fatalf("check %q has invalid status %q", c.ID, c.Status)
		}
		if c.ID == "" || c.Name == "" {
			t.Fatalf("check missing id/name: %+v", c)
		}
	}

	raw, err := json.Marshal(report)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), dummy) {
		t.Fatalf("report leaked the API key: %s", raw)
	}
	if strings.Contains(string(raw), config.MaskSecret(dummy)) == false {
		t.Fatalf("report did not include the masked provider key: %s", raw)
	}

	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"generatedAt", "version", "checks"} {
		if _, ok := doc[key]; !ok {
			t.Fatalf("report is missing %q", key)
		}
	}
	version, ok := doc["version"].(map[string]any)
	if !ok {
		t.Fatalf("version is not an object: %T", doc["version"])
	}
	for _, key := range []string{"version", "commit", "date"} {
		if _, ok := version[key]; !ok {
			t.Fatalf("version is missing %q", key)
		}
	}
	checks, ok := doc["checks"].([]any)
	if !ok {
		t.Fatalf("checks is not an array: %T", doc["checks"])
	}
	for _, item := range checks {
		check, ok := item.(map[string]any)
		if !ok {
			t.Fatalf("check is not an object: %T", item)
		}
		for _, key := range []string{"id", "name", "status", "detail", "remedy"} {
			if _, ok := check[key]; !ok {
				t.Fatalf("check is missing %q: %+v", key, check)
			}
		}
	}

	var provider Check
	for _, c := range report.Checks {
		if c.ID == "provider" {
			provider = c
		}
	}
	if provider.Status != StatusOK {
		t.Fatalf("provider status = %q, want ok", provider.Status)
	}
	var credentials Check
	for _, c := range report.Checks {
		if c.ID == "credentials" {
			credentials = c
		}
	}
	if credentials.Status != StatusOK || !strings.Contains(credentials.Detail, "1 credential") {
		t.Fatalf("credentials = %+v", credentials)
	}
}

func TestConfigCheckReportsMissingAsWarn(t *testing.T) {
	isolateHome(t)
	res := configCheck(t.TempDir())
	if res.Status != StatusWarn {
		t.Fatalf("missing config status = %q, want warn", res.Status)
	}
	if res.Remedy == "" {
		t.Fatal("missing config has no remedy")
	}
}

func TestConfigCheckReportsReadableAsOK(t *testing.T) {
	home := isolateHome(t)
	user := filepath.Join(home, ".createcode", "config")
	if err := os.MkdirAll(filepath.Dir(user), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(user, []byte("model = m\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	res := configCheck(t.TempDir())
	if res.Status != StatusOK {
		t.Fatalf("readable config status = %q (%s), want ok", res.Status, res.Detail)
	}
}

func TestCredentialsCheckCountsWithoutValues(t *testing.T) {
	isolateHome(t)
	path := filepath.Join(t.TempDir(), "secrets.json")
	t.Setenv("CREATECODE_SECRETS", path)
	if err := os.WriteFile(path, []byte(`{"api_key":"super-secret-value-9999"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	res := credentialsCheck()
	if res.Status != StatusOK {
		t.Fatalf("credentials status = %q (%s), want ok", res.Status, res.Detail)
	}
	if strings.Contains(res.Detail, "super-secret-value-9999") || strings.Contains(res.Detail, "9999") {
		t.Fatalf("credentials detail leaked a value: %s", res.Detail)
	}
	if !strings.Contains(res.Detail, "1 credential") {
		t.Fatalf("credentials detail = %q", res.Detail)
	}
}

func TestCredentialsCheckMissingIsWarn(t *testing.T) {
	isolateHome(t)
	t.Setenv("CREATECODE_SECRETS", filepath.Join(t.TempDir(), "missing.json"))
	res := credentialsCheck()
	if res.Status != StatusWarn {
		t.Fatalf("missing credentials status = %q, want warn", res.Status)
	}
}

func TestProviderCheckMasksKey(t *testing.T) {
	isolateHome(t)
	dummy := "sk-provider-dummy-5678"
	t.Setenv("CREATECODE_API_KEY", dummy)
	res := providerCheck(t.TempDir())
	if res.Status != StatusOK {
		t.Fatalf("provider status = %q (%s), want ok", res.Status, res.Detail)
	}
	if strings.Contains(res.Detail, dummy) {
		t.Fatalf("provider detail leaked the key: %s", res.Detail)
	}
	if !strings.Contains(res.Detail, "****5678") {
		t.Fatalf("provider detail is not masked: %s", res.Detail)
	}
}

func TestProviderCheckMissingIsWarn(t *testing.T) {
	isolateHome(t)
	t.Setenv("CREATECODE_API_KEY", "")
	t.Setenv("COMMANDCODE_API_KEY", "")
	t.Setenv("CREATECODE_SECRETS", filepath.Join(t.TempDir(), "none.json"))
	res := providerCheck(t.TempDir())
	if res.Status != StatusWarn {
		t.Fatalf("missing provider status = %q, want warn", res.Status)
	}
}

func TestWorkspaceCheckWritableIsOK(t *testing.T) {
	res := workspaceCheck(t.TempDir())
	if res.Status != StatusOK {
		t.Fatalf("workspace status = %q (%s), want ok", res.Status, res.Detail)
	}
}

func TestToolVersionMissingIsWarn(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	res := toolVersion(context.Background(), "createcode-definitely-missing-tool", "--version")
	if res.Status != StatusWarn {
		t.Fatalf("missing tool status = %q, want warn", res.Status)
	}
}

func TestDiskCheckReportsSpace(t *testing.T) {
	res := diskCheck(t.TempDir())
	if res.Status != StatusOK && res.Status != StatusWarn {
		t.Fatalf("disk status = %q", res.Status)
	}
	if res.Detail == "" {
		t.Fatal("disk detail is empty")
	}
}

func TestLogCheckReportsSmallFile(t *testing.T) {
	cwd := t.TempDir()
	if err := os.WriteFile(filepath.Join(cwd, ".createcode-devserver.log"), []byte("line\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	res := logCheck(cwd)
	if res.Status != StatusOK {
		t.Fatalf("log status = %q (%s), want ok", res.Status, res.Detail)
	}
	if !strings.Contains(res.Detail, "1 log file") {
		t.Fatalf("log detail = %q", res.Detail)
	}
}

func TestPortCheckOccupiedIsWarn(t *testing.T) {
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()
	port := listener.Addr().(*net.TCPAddr).Port
	res := portCheck([]int{port})
	if res.Status != StatusWarn {
		t.Fatalf("occupied port status = %q (%s), want warn", res.Status, res.Detail)
	}
	if !strings.Contains(res.Detail, "not available") {
		t.Fatalf("port detail = %q", res.Detail)
	}
}

func TestCollectPerCheckTimeout(t *testing.T) {
	block := func(ctx context.Context) Result {
		<-ctx.Done()
		return Result{Status: StatusOK}
	}
	probes := []Probe{
		{ID: "slow", Name: "Slow", Run: block},
		{ID: "fast", Name: "Fast", Run: func(context.Context) Result {
			return Result{Status: StatusOK, Detail: "fast"}
		}},
	}
	start := time.Now()
	report := CollectProbes(context.Background(), Options{
		CWD:          t.TempDir(),
		CheckTimeout: 30 * time.Millisecond,
		TotalTimeout: 2 * time.Second,
	}, probes)
	elapsed := time.Since(start)
	if elapsed > time.Second {
		t.Fatalf("collection took %s with a 30ms check timeout", elapsed)
	}
	if len(report.Checks) != 2 {
		t.Fatalf("checks = %d", len(report.Checks))
	}
	if report.Checks[0].Status != StatusWarn || !strings.Contains(report.Checks[0].Detail, "timed out") {
		t.Fatalf("slow check = %+v", report.Checks[0])
	}
	if report.Checks[1].Status != StatusOK {
		t.Fatalf("fast check = %+v", report.Checks[1])
	}
}

func TestCollectOverallTimeout(t *testing.T) {
	block := func(ctx context.Context) Result {
		<-ctx.Done()
		return Result{Status: StatusOK}
	}
	probes := []Probe{
		{ID: "slow", Name: "Slow", Run: block},
		{ID: "after", Name: "After", Run: func(context.Context) Result {
			return Result{Status: StatusOK, Detail: "should not run"}
		}},
	}
	start := time.Now()
	report := CollectProbes(context.Background(), Options{
		CWD:          t.TempDir(),
		CheckTimeout: time.Second,
		TotalTimeout: 50 * time.Millisecond,
	}, probes)
	elapsed := time.Since(start)
	if elapsed > time.Second {
		t.Fatalf("collection took %s with a 50ms total timeout", elapsed)
	}
	if len(report.Checks) != 2 {
		t.Fatalf("checks = %d", len(report.Checks))
	}
	for _, c := range report.Checks {
		if c.Status != StatusWarn {
			t.Fatalf("check %q status = %q, want warn", c.ID, c.Status)
		}
		if !strings.Contains(c.Detail, "overall") {
			t.Fatalf("check %q detail = %q", c.ID, c.Detail)
		}
	}
}

func TestCollectCancelledContext(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	report := CollectProbes(ctx, Options{CWD: t.TempDir()}, []Probe{
		{ID: "one", Name: "One", Run: func(context.Context) Result {
			return Result{Status: StatusOK}
		}},
	})
	if len(report.Checks) != 1 || report.Checks[0].Status != StatusWarn {
		t.Fatalf("cancelled report = %+v", report.Checks)
	}
	if !strings.Contains(report.Checks[0].Detail, "not collected") {
		t.Fatalf("cancelled detail = %q", report.Checks[0].Detail)
	}
}

func TestFormatText(t *testing.T) {
	report := Report{
		GeneratedAt: time.Date(2026, 10, 24, 12, 0, 0, 0, time.UTC),
		Version:     Version{Version: "1.2.3", Commit: "abc"},
		Checks: []Check{
			{ID: "git", Name: "Git", Status: StatusOK, Detail: "git version 2"},
			{ID: "credentials", Name: "Credential store", Status: StatusWarn, Detail: "none", Remedy: "set a key"},
		},
	}
	text := FormatText(report)
	for _, want := range []string{"createcode diagnostics", "generated: 2026-10-24T12:00:00Z", "version: 1.2.3 (abc)", "[ok] Git (git)", "[warn] Credential store", "remedy: set a key"} {
		if !strings.Contains(text, want) {
			t.Fatalf("FormatText missing %q:\n%s", want, text)
		}
	}
}
