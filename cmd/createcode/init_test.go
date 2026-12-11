package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nemuio-o/createcode/internal/config"
)

func isolateInit(t *testing.T) (dir, statePath string) {
	t.Helper()
	dir = t.TempDir()
	statePath = filepath.Join(dir, "onboarding.json")
	t.Setenv("CREATECODE_USER_CONFIG", filepath.Join(dir, "config"))
	t.Setenv("CREATECODE_SECRETS", filepath.Join(dir, "secrets.json"))
	t.Setenv("CREATECODE_ONBOARDING", statePath)
	t.Setenv("CREATECODE_API_KEY", "")
	t.Setenv("COMMANDCODE_API_KEY", "")
	t.Setenv("CREATECODE_API_KEYS", "")
	t.Setenv("CREATECODE_BASE_URL", "")
	t.Setenv("CREATECODE_MODEL", "")
	return dir, statePath
}

func TestInitNonInteractiveAndIdempotent(t *testing.T) {
	dir, statePath := isolateInit(t)
	t.Setenv("CREATECODE_INIT_API_KEY", "dummy-secret-value-1234")
	cwd := t.TempDir()

	out := captureStdout(t, func() {
		if err := initCmd([]string{
			"--yes", "--cwd", cwd,
			"--provider", "commandcode",
			"--api-key-env", "CREATECODE_INIT_API_KEY",
			"--model", "deepseek/deepseek-v4.1-flash",
		}); err != nil {
			t.Fatalf("initCmd: %v", err)
		}
	})
	if strings.Contains(out, "dummy-secret-value-1234") {
		t.Fatalf("stdout leaked the credential: %q", out)
	}
	for _, want := range []string{"next steps:", "run:", "serve:", "doctor:", "environment:", "model: deepseek/deepseek-v4.1-flash"} {
		if !strings.Contains(out, want) {
			t.Fatalf("stdout missing %q: %q", want, out)
		}
	}
	if _, err := os.Stat(filepath.Join(cwd, ".createcode", "config")); err != nil {
		t.Fatalf("scaffold not created: %v", err)
	}
	if value, err := config.GetSecret(config.DefaultSecretName); err != nil || value != "dummy-secret-value-1234" {
		t.Fatalf("stored secret = %q, err = %v", value, err)
	}
	cfg, err := os.ReadFile(filepath.Join(dir, "config"))
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"provider = commandcode", "api_key_env = CREATECODE_INIT_API_KEY", "model = deepseek/deepseek-v4.1-flash"} {
		if !strings.Contains(string(cfg), want) {
			t.Fatalf("config missing %q:\n%s", want, cfg)
		}
	}
	stateBytes, err := os.ReadFile(statePath)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(stateBytes), "dummy-secret-value-1234") {
		t.Fatalf("state file leaked the credential: %s", stateBytes)
	}
	var state onboardingState
	if err := json.Unmarshal(stateBytes, &state); err != nil {
		t.Fatal(err)
	}
	if state.SchemaVersion != onboardingSchemaVersion || state.CompletedAt == "" {
		t.Fatalf("state = %+v", state)
	}
	if state.APIKeyEnv != "CREATECODE_INIT_API_KEY" || state.Model != "deepseek/deepseek-v4.1-flash" {
		t.Fatalf("state = %+v", state)
	}

	out = captureStdout(t, func() {
		if err := initCmd([]string{"--yes", "--cwd", cwd}); err != nil {
			t.Fatalf("second initCmd: %v", err)
		}
	})
	if !strings.Contains(out, "already set up") {
		t.Fatalf("second run output = %q", out)
	}
	after, err := os.ReadFile(statePath)
	if err != nil {
		t.Fatal(err)
	}
	if string(after) != string(stateBytes) {
		t.Fatalf("completion record changed on re-run:\nbefore=%s\nafter=%s", stateBytes, after)
	}
}

func TestInitProtectsExistingSettingsAndForce(t *testing.T) {
	dir, statePath := isolateInit(t)
	t.Setenv("CREATECODE_INIT_NEW_API_KEY", "new-secret-value-5678")
	configPath := filepath.Join(dir, "config")
	original := "provider = custom\napi_key_env = KEEP_KEY\nmodel = keep/model\n"
	if err := os.WriteFile(configPath, []byte(original), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := config.SetSecret(config.DefaultSecretName, "existing-secret-9999"); err != nil {
		t.Fatal(err)
	}
	cwd := t.TempDir()

	_ = captureStdout(t, func() {
		if err := initCmd([]string{
			"--yes", "--cwd", cwd,
			"--provider", "openai",
			"--api-key-env", "CREATECODE_INIT_NEW_API_KEY",
			"--model", "other/model",
		}); err != nil {
			t.Fatalf("initCmd: %v", err)
		}
	})
	kept, err := os.ReadFile(configPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(kept) != original {
		t.Fatalf("existing config was overwritten:\n%s", kept)
	}
	if value, _ := config.GetSecret(config.DefaultSecretName); value != "existing-secret-9999" {
		t.Fatalf("existing secret was overwritten: %q", value)
	}
	state, err := loadOnboardingState(statePath)
	if err != nil {
		t.Fatal(err)
	}
	if state == nil || state.Provider != "custom" || state.Model != "keep/model" || state.APIKeyEnv != "KEEP_KEY" {
		t.Fatalf("state = %+v, want the retained settings", state)
	}

	_ = captureStdout(t, func() {
		if err := initCmd([]string{
			"--yes", "--force", "--cwd", cwd,
			"--provider", "openai",
			"--api-key-env", "CREATECODE_INIT_NEW_API_KEY",
			"--model", "other/model",
		}); err != nil {
			t.Fatalf("forced initCmd: %v", err)
		}
	})
	forced, err := os.ReadFile(configPath)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"provider = openai", "api_key_env = CREATECODE_INIT_NEW_API_KEY", "model = other/model"} {
		if !strings.Contains(string(forced), want) {
			t.Fatalf("forced config missing %q:\n%s", want, forced)
		}
	}
	if value, _ := config.GetSecret(config.DefaultSecretName); value != "new-secret-value-5678" {
		t.Fatalf("forced secret = %q", value)
	}
	state, err = loadOnboardingState(statePath)
	if err != nil {
		t.Fatal(err)
	}
	if state == nil || state.Provider != "openai" || state.Model != "other/model" || state.APIKeyEnv != "CREATECODE_INIT_NEW_API_KEY" {
		t.Fatalf("forced state = %+v", state)
	}
}

func TestInitVerifyTimeout(t *testing.T) {
	_, statePath := isolateInit(t)
	old := onboardVerifyTimeout
	onboardVerifyTimeout = 100 * time.Millisecond
	defer func() { onboardVerifyTimeout = old }()

	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		<-r.Context().Done()
	}))
	defer srv.Close()
	t.Setenv("CREATECODE_BASE_URL", srv.URL)
	t.Setenv("CREATECODE_INIT_API_KEY", "dummy-key")

	err := initCmd([]string{
		"--yes", "--verify", "--cwd", t.TempDir(),
		"--provider", "commandcode",
		"--api-key-env", "CREATECODE_INIT_API_KEY",
	})
	if err == nil || !strings.Contains(err.Error(), "verify timed out") {
		t.Fatalf("init --verify = %v, want a timeout error", err)
	}
	if _, statErr := os.Stat(statePath); !os.IsNotExist(statErr) {
		t.Fatalf("completion record was written after a failed verify: %v", statErr)
	}
}

func TestInitVerifySuccess(t *testing.T) {
	_, statePath := isolateInit(t)
	var auth string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		auth = r.Header.Get("Authorization")
		w.WriteHeader(http.StatusOK)
	}))
	defer srv.Close()
	t.Setenv("CREATECODE_BASE_URL", srv.URL)
	t.Setenv("CREATECODE_INIT_API_KEY", "dummy-key")

	if err := initCmd([]string{
		"--yes", "--verify", "--cwd", t.TempDir(),
		"--provider", "commandcode",
		"--api-key-env", "CREATECODE_INIT_API_KEY",
	}); err != nil {
		t.Fatalf("initCmd: %v", err)
	}
	if auth != "Bearer dummy-key" {
		t.Fatalf("verify Authorization = %q", auth)
	}
	state, err := loadOnboardingState(statePath)
	if err != nil || state == nil || !state.Verified {
		t.Fatalf("state = %+v, err = %v", state, err)
	}
}

func TestInitJSONReportHasNoSecret(t *testing.T) {
	isolateInit(t)
	t.Setenv("CREATECODE_INIT_API_KEY", "json-secret-value-4321")
	out := captureStdout(t, func() {
		if err := initCmd([]string{
			"--yes", "--json", "--cwd", t.TempDir(),
			"--provider", "commandcode",
			"--api-key-env", "CREATECODE_INIT_API_KEY",
		}); err != nil {
			t.Fatalf("initCmd: %v", err)
		}
	})
	if strings.Contains(out, "json-secret-value-4321") {
		t.Fatalf("json report leaked the credential: %q", out)
	}
	var report initReport
	if err := json.Unmarshal([]byte(out), &report); err != nil {
		t.Fatalf("json = %q: %v", out, err)
	}
	if report.Settings["provider"] != "commandcode" || report.Settings["model"] == "" {
		t.Fatalf("report settings = %#v", report.Settings)
	}
	if len(report.Environment) == 0 || len(report.Next) != 3 {
		t.Fatalf("report = %+v", report)
	}
}

func TestInitMissingKeyNonInteractive(t *testing.T) {
	isolateInit(t)
	t.Setenv("CREATECODE_INIT_API_KEY", "")
	out := captureStdout(t, func() {
		if err := initCmd([]string{
			"--yes", "--cwd", t.TempDir(),
			"--api-key-env", "CREATECODE_INIT_API_KEY",
		}); err != nil {
			t.Fatalf("initCmd: %v", err)
		}
	})
	if !strings.Contains(out, "api key: missing (set CREATECODE_INIT_API_KEY)") {
		t.Fatalf("output = %q", out)
	}
}

func TestInitArgValidation(t *testing.T) {
	isolateInit(t)
	cases := [][]string{
		{"--nope"},
		{"--cwd="},
		{"--yes", "--api-key-env", "BAD=NAME"},
		{"--yes", "--model="},
	}
	for _, args := range cases {
		if err := initCmd(args); err == nil {
			t.Fatalf("initCmd(%v) = nil, want error", args)
		}
	}
}
