package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nemuio-o/createcode/internal/config"
	"github.com/nemuio-o/createcode/internal/model"
)

func TestProviderSetupSavesPresetAndSecretWithoutReturningKey(t *testing.T) {
	t.Setenv("CREATECODE_USER_CONFIG", filepath.Join(t.TempDir(), "config"))
	t.Setenv("CREATECODE_SECRETS", filepath.Join(t.TempDir(), "secrets.json"))
	t.Setenv("CREATECODE_BASE_URL", "")
	t.Setenv("CREATECODE_MODEL", "")
	s := newTestServer(t, 2, time.Second)

	_, etag, err := config.ReadEditableUserSettings()
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPut, "/api/v1/providers/setup", strings.NewReader(`{"provider":"deepseek","apiKey":"deepseek-secret-for-test"}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("If-Match", etag)
	req.RemoteAddr = "127.0.0.1:12345"
	admin := authInfo{subject: "provider-test", scopes: scopeSet("read write admin")}
	req = req.WithContext(context.WithValue(req.Context(), authCtxKey{}, admin))
	rec := httptest.NewRecorder()
	s.handleProviderSetup(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("provider setup = %d: %s", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), "deepseek-secret-for-test") {
		t.Fatal("provider setup response leaked the API key")
	}
	if rec.Header().Get("ETag") == "" || rec.Header().Get("ETag") == etag {
		t.Fatalf("provider setup did not return a new ETag: %q", rec.Header().Get("ETag"))
	}
	keys, err := config.KeyPool("deepseek")
	if err != nil || len(keys) != 1 || keys[0] != "deepseek-secret-for-test" {
		t.Fatalf("stored key pool = %q, err=%v", keys, err)
	}
	stored, _, err := config.ReadEditableUserSettings()
	if err != nil {
		t.Fatal(err)
	}
	if stored["base_url"] != "https://api.deepseek.com" || stored["model"] != "deepseek-flash" {
		t.Fatalf("provider defaults = %#v", stored)
	}
	if raw := rec.Body.String(); strings.Contains(raw, "deepseek-secret") {
		t.Fatalf("response contains secret marker: %s", raw)
	}
}

func TestProviderSetupRejectsNonAdminAndRemotePlainHTTP(t *testing.T) {
	t.Setenv("CREATECODE_USER_CONFIG", filepath.Join(t.TempDir(), "config"))
	t.Setenv("CREATECODE_SECRETS", filepath.Join(t.TempDir(), "secrets.json"))
	s := newTestServer(t, 2, time.Second)
	_, etag, err := config.ReadEditableUserSettings()
	if err != nil {
		t.Fatal(err)
	}
	newRequest := func(remote string, scopes map[string]bool) *http.Request {
		req := httptest.NewRequest(http.MethodPut, "/api/v1/providers/setup", strings.NewReader(`{"provider":"deepseek","apiKey":"secret"}`))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("If-Match", etag)
		req.RemoteAddr = remote
		return req.WithContext(context.WithValue(req.Context(), authCtxKey{}, authInfo{subject: "provider-test", scopes: scopes}))
	}
	for _, tc := range []struct {
		name   string
		remote string
		scopes map[string]bool
		want   int
	}{
		{name: "write scope only", remote: "127.0.0.1:12345", scopes: scopeSet("read write"), want: http.StatusForbidden},
		{name: "remote HTTP", remote: "192.0.2.5:12345", scopes: scopeSet("read write admin"), want: http.StatusBadRequest},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			s.handleProviderSetup(rec, newRequest(tc.remote, tc.scopes))
			if rec.Code != tc.want {
				t.Fatalf("status=%d body=%s, want %d", rec.Code, rec.Body.String(), tc.want)
			}
			keys, err := config.KeyPool("deepseek")
			if err != nil || len(keys) != 0 {
				t.Fatalf("failed request stored a credential: %q, err=%v", keys, err)
			}
		})
	}
}

func TestProviderSetupRollsBackDefaultsWhenSecretStoreCannotWrite(t *testing.T) {
	configPath := filepath.Join(t.TempDir(), "config")
	secretPath := filepath.Join(t.TempDir(), "secrets-directory")
	if err := os.Mkdir(secretPath, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CREATECODE_USER_CONFIG", configPath)
	t.Setenv("CREATECODE_SECRETS", secretPath)
	before := "base_url = https://api.commandcode.ai/provider/v1\nmodel = deepseek/deepseek-v4.1-flash\n"
	if err := os.WriteFile(configPath, []byte(before), 0o600); err != nil {
		t.Fatal(err)
	}
	s := newTestServer(t, 2, time.Second)
	_, etag, err := config.ReadEditableUserSettings()
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPut, "/api/v1/providers/setup", strings.NewReader(`{"provider":"deepseek","apiKey":"key-for-test"}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("If-Match", etag)
	req.RemoteAddr = "127.0.0.1:12345"
	req = req.WithContext(context.WithValue(req.Context(), authCtxKey{}, authInfo{subject: "provider-test", scopes: scopeSet("read write admin")}))
	rec := httptest.NewRecorder()
	s.handleProviderSetup(rec, req)
	if rec.Code != http.StatusInternalServerError {
		t.Fatalf("provider setup failure = %d %s", rec.Code, rec.Body.String())
	}
	after, err := os.ReadFile(configPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(after) != before {
		t.Fatalf("settings were not rolled back: %s", after)
	}
}

func TestProviderPresetEndpointRedactsCredentialValues(t *testing.T) {
	t.Setenv("CREATECODE_SECRETS", filepath.Join(t.TempDir(), "secrets.json"))
	s := newTestServer(t, 2, time.Second)
	if _, err := config.ReplaceSecretKey("deepseek", "never-return-this-key"); err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	s.handleProviderPresets(rec, httptest.NewRequest(http.MethodGet, "/api/v1/providers", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("providers = %d: %s", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), "never-return-this-key") {
		t.Fatal("provider list leaked a credential")
	}
	var result struct {
		Items []struct {
			ID            string `json:"id"`
			KeyConfigured bool   `json:"keyConfigured"`
			KeyURL        string `json:"keyURL"`
		} `json:"items"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &result); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, item := range result.Items {
		if item.ID == "deepseek" {
			found = true
			if !item.KeyConfigured {
				t.Fatal("provider list did not report configured status")
			}
		}
	}
	if !found {
		t.Fatal("DeepSeek preset missing")
	}
	commandCodeFound := false
	for _, item := range result.Items {
		if item.ID == "commandcode" && item.KeyURL != "https://commandcode.ai/studio/" {
			t.Fatalf("Command Code key URL = %q", item.KeyURL)
		}
		if item.ID == "commandcode" {
			commandCodeFound = true
		}
	}
	if !commandCodeFound {
		t.Fatal("Command Code preset missing")
	}
}

func providerRequest(t *testing.T, s *server, method, path, body, scopes, remote string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, "/api/v1/providers/"+path, strings.NewReader(body))
	id, action, _ := strings.Cut(path, "/")
	req.SetPathValue("provider", id)
	req.Header.Set("Content-Type", "application/json")
	req.RemoteAddr = remote
	req = req.WithContext(context.WithValue(req.Context(), authCtxKey{}, authInfo{subject: "provider-test", scopes: scopeSet(scopes)}))
	rec := httptest.NewRecorder()
	if action == "key" {
		s.handleProviderKey(rec, req)
	} else {
		s.handleProviderCheck(rec, req)
	}
	return rec
}

func isolateProviderConfig(t *testing.T) {
	t.Helper()
	t.Setenv("CREATECODE_USER_CONFIG", filepath.Join(t.TempDir(), "config"))
	t.Setenv("CREATECODE_SECRETS", filepath.Join(t.TempDir(), "secrets.json"))
	for _, name := range []string{"CREATECODE_BASE_URL", "CREATECODE_MODEL", "CREATECODE_API_KEY", "COMMANDCODE_API_KEY", "CREATECODE_API_KEYS"} {
		t.Setenv(name, "")
	}
}

func TestProviderKeySavesWithoutChangingDefaults(t *testing.T) {
	isolateProviderConfig(t)
	s := newTestServer(t, 2, time.Second)
	_, before, err := config.ReadEditableUserSettings()
	if err != nil {
		t.Fatal(err)
	}
	const loopback, admin = "127.0.0.1:12345", "read write admin"
	rec := providerRequest(t, s, http.MethodPut, "openai/key", `{"apiKey":"openai-key-for-test"}`, admin, loopback)
	if rec.Code != http.StatusOK || strings.Contains(rec.Body.String(), "openai-key-for-test") {
		t.Fatalf("save key = %d %s", rec.Code, rec.Body.String())
	}
	if keys, err := config.KeyPool("openai"); err != nil || len(keys) != 1 {
		t.Fatalf("stored keys = %d, err=%v", len(keys), err)
	}
	if _, after, err := config.ReadEditableUserSettings(); err != nil || after != before {
		t.Fatalf("saving a key changed the settings (err=%v)", err)
	}
	for _, tc := range []struct {
		name, method, path, body, scopes, remote string
		want                                     int
	}{
		{"not admin", http.MethodPut, "gemini/key", `{"apiKey":"k"}`, "read write", loopback, http.StatusForbidden},
		{"remove, not admin", http.MethodDelete, "openai/key", "", "read write", loopback, http.StatusForbidden},
		{"remote plain HTTP", http.MethodPut, "gemini/key", `{"apiKey":"k"}`, admin, "192.0.2.5:1", http.StatusBadRequest},
		{"unknown provider", http.MethodPut, "nobody/key", `{"apiKey":"k"}`, admin, loopback, http.StatusNotFound},
		{"two lines", http.MethodPut, "gemini/key", `{"apiKey":"a\nb"}`, admin, loopback, http.StatusBadRequest},
		{"wrong method", http.MethodGet, "gemini/key", "", admin, loopback, http.StatusMethodNotAllowed},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if rec := providerRequest(t, s, tc.method, tc.path, tc.body, tc.scopes, tc.remote); rec.Code != tc.want {
				t.Fatalf("status = %d %s, want %d", rec.Code, rec.Body.String(), tc.want)
			}
		})
	}
	if keys, _ := config.KeyPool("gemini"); len(keys) != 0 {
		t.Fatal("a refused request stored a key")
	}
	if keys, _ := config.KeyPool("openai"); len(keys) != 1 {
		t.Fatal("a refused request removed a key")
	}
}

func TestProviderKeyRemovalNeverStrandsTheProviderInUse(t *testing.T) {
	isolateProviderConfig(t)
	s := newTestServer(t, 2, time.Second)
	for _, name := range []string{config.DefaultSecretName, "deepseek"} {
		if _, err := config.ReplaceSecretKey(name, name+"-for-test"); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("CREATECODE_BASE_URL", "https://api.deepseek.com")
	remove := func(id string) int {
		return providerRequest(t, s, http.MethodDelete, id+"/key", "", "read write admin", "127.0.0.1:1").Code
	}
	if got := remove("deepseek"); got != http.StatusConflict {
		t.Fatalf("removing the key in use = %d, want 409", got)
	}
	if got := remove("commandcode"); got != http.StatusOK {
		t.Fatalf("removing an unused key = %d", got)
	}
	if got := remove("deepseek"); got != http.StatusOK {
		t.Fatalf("removing the only key = %d", got)
	}
	if keys, _ := config.KeyPool("deepseek"); len(keys) != 0 {
		t.Fatal("the key is still stored")
	}
}

func TestProviderCheckUsesThatProvidersKey(t *testing.T) {
	isolateProviderConfig(t)
	s := newTestServer(t, 2, time.Second)
	original := fetchProviderModels
	t.Cleanup(func() { fetchProviderModels = original })
	var gotURL, gotKey string
	fetchProviderModels = func(_ context.Context, baseURL, key, _ string) ([]model.Listed, error) {
		gotURL, gotKey = baseURL, key
		return []model.Listed{{ID: "claude-sonnet-5", Name: "Claude Sonnet 5"}}, nil
	}
	if _, err := config.ReplaceSecretKey(config.DefaultSecretName, "default-for-test"); err != nil {
		t.Fatal(err)
	}
	check := func() *httptest.ResponseRecorder {
		return providerRequest(t, s, http.MethodPost, "anthropic/check", "", "read write", "127.0.0.1:1")
	}
	if rec := check(); rec.Code != http.StatusConflict || gotKey != "" {
		t.Fatalf("check without a key = %d, want 409 and no request", rec.Code)
	}
	if _, err := config.ReplaceSecretKey("anthropic", "anthropic-for-test"); err != nil {
		t.Fatal(err)
	}
	rec := check()
	if rec.Code != http.StatusOK || gotURL != "https://api.anthropic.com" || gotKey != "anthropic-for-test" {
		t.Fatalf("check = %d, url %q", rec.Code, gotURL)
	}
	if strings.Contains(rec.Body.String(), "for-test") {
		t.Fatal("check response leaked a key")
	}
}
