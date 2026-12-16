package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nemuio-o/createcode/internal/provider"
	"github.com/nemuio-o/createcode/internal/session"
)

func TestNormalizeSessionModelAcceptsProviderRefs(t *testing.T) {
	if got, err := normalizeSessionModel("deepseek::deepseek-flash"); err != nil || got != "deepseek::deepseek-flash" {
		t.Fatalf("plain ref = %q, %v", got, err)
	}
	if got, err := normalizeSessionModel("commandcode::V4.1 Flash"); err != nil || got != "commandcode::deepseek/deepseek-v4.1-flash" {
		t.Fatalf("catalog name in ref = %q, %v", got, err)
	}
	if got, err := normalizeSessionModel("custom-a::deepseek-v4.1-flash"); err != nil || got != "custom-a::deepseek-v4.1-flash" {
		t.Fatalf("another provider's own name = %q, %v", got, err)
	}
	for _, bad := range []string{"DeepSeek::m", "bad_id::m", "a::", "a::b::c", "a::" + strings.Repeat("x", 201)} {
		if got, err := normalizeSessionModel(bad); err == nil {
			t.Errorf("normalizeSessionModel(%q) = %q, want error", bad, got)
		}
	}
}

func TestResolveModelChoiceOrder(t *testing.T) {
	cases := []struct {
		name                                       string
		configModel, agentModel, sessionModel      string
		flagModel, envModel, wantModel, wantSource string
	}{
		{"config", "config/model", "", "", "", "", "config/model", "config"},
		{"agent", "config/model", "agent/model", "", "", "", "agent/model", "agent"},
		{"session", "config/model", "agent/model", "session/model", "", "", "session/model", "session"},
		{"flag", "config/model", "agent/model", "session/model", "flag/model", "", "flag/model", "flag"},
		{"env", "config/model", "agent/model", "session/model", "flag/model", "env/model", "env/model", "env"},
		{"empty session falls back", "config/model", "agent/model", "  ", "", "", "agent/model", "agent"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := resolveModelChoice(tc.configModel, tc.agentModel, tc.sessionModel, tc.flagModel, tc.envModel)
			if got.Model != tc.wantModel || got.Source != tc.wantSource {
				t.Fatalf("resolution = %+v, want model=%q source=%q", got, tc.wantModel, tc.wantSource)
			}
		})
	}
}

func TestRunSessionModelSelectionAndFlagScope(t *testing.T) {
	dir := t.TempDir()
	fp := startFakeProvider(t, func(int, provider.ChatRequest) provider.ChatResponse { return chatText("ok") })
	db := setRunEnv(t, fp.baseURL, dir)
	t.Setenv("CREATECODE_MODEL", "")
	t.Setenv("CREATECODE_PROFILE", "")
	t.Setenv("CREATECODE_USER_CONFIG", filepath.Join(dir, "missing-config"))
	t.Setenv("CREATECODE_RETRIES", "0")
	t.Setenv("CREATECODE_COMPACT", "0")

	st, err := session.Open(db)
	if err != nil {
		t.Fatal(err)
	}
	sessionID, err := st.CreateProjectSession(context.Background(), "model test", dir, "session/model")
	if err != nil {
		st.Close()
		t.Fatal(err)
	}
	st.Close()

	if err := runCmd([]string{"--cwd", dir, "--session", sessionID, "first"}); err != nil {
		t.Fatal(err)
	}
	if got := fp.last().Model; got != "session/model" {
		t.Fatalf("session run model = %q, want session/model", got)
	}

	if err := runCmd([]string{"--cwd", dir, "--session", sessionID, "--model", "flag/model", "second"}); err != nil {
		t.Fatal(err)
	}
	if got := fp.last().Model; got != "flag/model" {
		t.Fatalf("flag run model = %q, want flag/model", got)
	}

	st, err = session.Open(db)
	if err != nil {
		t.Fatal(err)
	}
	stored, err := st.GetSession(context.Background(), sessionID)
	st.Close()
	if err != nil {
		t.Fatal(err)
	}
	if stored.Model != "session/model" {
		t.Fatalf("stored model = %q after a flag-scoped run, want session/model", stored.Model)
	}
}

func TestRunSessionModelFallsBackToConfig(t *testing.T) {
	dir := t.TempDir()
	fp := startFakeProvider(t, func(int, provider.ChatRequest) provider.ChatResponse { return chatText("ok") })
	db := setRunEnv(t, fp.baseURL, dir)
	configPath := filepath.Join(dir, "config")
	if err := os.WriteFile(configPath, []byte("model = config/model\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CREATECODE_MODEL", "")
	t.Setenv("CREATECODE_PROFILE", "")
	t.Setenv("CREATECODE_USER_CONFIG", configPath)
	t.Setenv("CREATECODE_RETRIES", "0")
	t.Setenv("CREATECODE_COMPACT", "0")

	st, err := session.Open(db)
	if err != nil {
		t.Fatal(err)
	}
	sessionID, err := st.CreateProjectSession(context.Background(), "empty model", dir, "")
	if err != nil {
		st.Close()
		t.Fatal(err)
	}
	st.Close()

	if err := runCmd([]string{"--cwd", dir, "--session", sessionID, "fallback"}); err != nil {
		t.Fatal(err)
	}
	if got := fp.last().Model; got != "config/model" {
		t.Fatalf("fallback run model = %q, want config/model", got)
	}
}

func TestModelCmdDisplaysResolutionAndSaves(t *testing.T) {
	home := isolateHomeDir(t)
	dir := t.TempDir()
	db := filepath.Join(home, "cc.db")

	configPath := filepath.Join(home, "createcode-config")
	if err := os.WriteFile(configPath, []byte("model = config/model\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CREATECODE_DB", db)
	t.Setenv("CREATECODE_USER_CONFIG", configPath)
	t.Setenv("CREATECODE_PROFILE", "")
	t.Setenv("CREATECODE_MODEL", "")

	out := captureStdout(t, func() {
		if err := modelCmd(nil); err != nil {
			t.Fatal(err)
		}
	})
	if !strings.Contains(out, "config/model") || !strings.Contains(out, "source: config") {
		t.Fatalf("display = %q", out)
	}

	jsonOut := captureStdout(t, func() {
		if err := modelCmd([]string{"--json"}); err != nil {
			t.Fatal(err)
		}
	})
	var report struct {
		Model  string `json:"model"`
		Source string `json:"source"`
	}
	if err := json.Unmarshal([]byte(strings.TrimSpace(jsonOut)), &report); err != nil {
		t.Fatal(err)
	}
	if report.Model != "config/model" || report.Source != "config" {
		t.Fatalf("json = %+v", report)
	}

	st, err := session.Open(db)
	if err != nil {
		t.Fatal(err)
	}
	sessionID, err := st.CreateProjectSession(context.Background(), "cli", dir, "")
	if err != nil {
		st.Close()
		t.Fatal(err)
	}
	st.Close()

	out = captureStdout(t, func() {
		if err := modelCmd([]string{sessionID}); err != nil {
			t.Fatal(err)
		}
	})
	if !strings.Contains(out, "config/model") || !strings.Contains(out, "source: config") {
		t.Fatalf("empty session display = %q", out)
	}

	captureStdout(t, func() {
		if err := modelCmd([]string{sessionID, "session/model"}); err != nil {
			t.Fatal(err)
		}
	})
	out = captureStdout(t, func() {
		if err := modelCmd([]string{sessionID}); err != nil {
			t.Fatal(err)
		}
	})
	if !strings.Contains(out, "session/model") || !strings.Contains(out, "source: session") {
		t.Fatalf("saved session display = %q", out)
	}

	t.Setenv("CREATECODE_MODEL", "env/model")
	out = captureStdout(t, func() {
		if err := modelCmd([]string{sessionID}); err != nil {
			t.Fatal(err)
		}
	})
	if !strings.Contains(out, "env/model") || !strings.Contains(out, "source: env") {
		t.Fatalf("env display = %q", out)
	}

	if err := modelCmd([]string{sessionID, "bad model"}); err == nil {
		t.Fatal("malformed saved model was accepted")
	}
	st, err = session.Open(db)
	if err != nil {
		t.Fatal(err)
	}
	stored, err := st.GetSession(context.Background(), sessionID)
	st.Close()
	if err != nil {
		t.Fatal(err)
	}
	if stored.Model != "session/model" {
		t.Fatalf("stored model = %q after a rejected update", stored.Model)
	}
}
