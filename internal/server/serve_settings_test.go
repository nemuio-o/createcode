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
)

func TestModelsAndSettingsEndpoints(t *testing.T) {
	t.Setenv("CREATECODE_USER_CONFIG", filepath.Join(t.TempDir(), "config"))
	t.Setenv("CREATECODE_API_KEY", "supersecret-key")
	t.Setenv("CREATECODE_SERVE_TOKEN", "supersecret-token")
	t.Setenv("CREATECODE_BASE_URL", "https://url-secret@provider.example/v1?key=query-secret")
	t.Setenv("CREATECODE_MODEL", "model-from-environment")
	t.Setenv("CREATECODE_DEV_COMMAND", "COMMAND_SECRET=hidden npm run dev")
	s := newTestServer(t, 2, time.Second)
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	resp, err := http.Get(ts.URL + "/api/v1/models")
	if err != nil {
		t.Fatal(err)
	}
	var models struct {
		Items []map[string]any `json:"items"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&models); err != nil || len(models.Items) == 0 {
		t.Fatalf("models = %d, err = %v", len(models.Items), err)
	}
	resp.Body.Close()

	resp, err = http.Get(ts.URL + "/api/v1/settings")
	if err != nil {
		t.Fatal(err)
	}
	settings := readAll(t, resp).(map[string]any)
	raw, _ := json.Marshal(settings)
	resp.Body.Close()
	if !strings.Contains(string(raw), `"apiKeySet":true`) {
		t.Fatalf("settings = %s", raw)
	}
	if strings.Contains(string(raw), "supersecret") || strings.Contains(string(raw), "url-secret") || strings.Contains(string(raw), "query-secret") || strings.Contains(string(raw), "COMMAND_SECRET") {
		t.Fatalf("settings leaked a secret: %s", raw)
	}
	if settings["devCommand"] != "(set)" {
		t.Fatalf("settings devCommand was not redacted: %v", settings["devCommand"])
	}
	if settings["baseURL"] != "https://redacted@provider.example/v1?redacted" {
		t.Fatalf("settings baseURL was not sanitized: %v", settings["baseURL"])
	}
	sources, ok := settings["configSources"].(map[string]any)
	if !ok || sources["baseURL"] != "environment" || sources["model"] != "environment" {
		t.Fatalf("settings configSources = %v", settings["configSources"])
	}
}

func TestUserSettingsEndpointUsesAdminETagAndRedactsStoredEndpoint(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config")
	t.Setenv("CREATECODE_USER_CONFIG", path)
	t.Setenv("CREATECODE_BASE_URL", "https://env-provider.example/v1")
	t.Setenv("CREATECODE_MODEL", "model-from-environment")
	t.Setenv("CREATECODE_BUDGET", "9000")
	if err := os.WriteFile(path, []byte("# keep this\nmodel = user-model\nbase_url = https://user:secret@provider.example/v1?key=query-secret\napi_key_env = CREATECODE_API_KEY\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	s := newTestServer(t, 2, time.Second)
	get := httptest.NewRecorder()
	s.handleSettings(get, httptest.NewRequest(http.MethodGet, "/api/v1/settings", nil))
	if get.Code != http.StatusOK {
		t.Fatalf("GET settings = %d %s", get.Code, get.Body.String())
	}
	var before map[string]any
	if err := json.Unmarshal(get.Body.Bytes(), &before); err != nil {
		t.Fatal(err)
	}
	if get.Header().Get("ETag") == "" {
		t.Fatal("GET settings did not return user config ETag")
	}
	userValues, ok := before["userConfig"].(map[string]any)
	if !ok || userValues["model"] != "user-model" || !strings.Contains(userValues["baseURL"].(string), "redacted") {
		t.Fatalf("sanitized user settings = %#v", before["userConfig"])
	}
	sources := before["configSources"].(map[string]any)
	if sources["model"] != "environment" || before["model"] != "model-from-environment" {
		t.Fatalf("resolved setting did not retain environment precedence: %#v", before)
	}
	if raw := get.Body.String(); strings.Contains(raw, "secret") || strings.Contains(raw, "query-secret") || strings.Contains(raw, "CREATECODE_API_KEY") {
		t.Fatalf("GET leaked config secrets: %s", raw)
	}

	put := func(body string, etag string, scopes map[string]bool) *httptest.ResponseRecorder {
		req := httptest.NewRequest(http.MethodPut, "/api/v1/settings", strings.NewReader(body))
		if etag != "" {
			req.Header.Set("If-Match", etag)
		}
		if scopes != nil {
			req = req.WithContext(context.WithValue(req.Context(), authCtxKey{}, authInfo{subject: "settings-test", scopes: scopes}))
		}
		rec := httptest.NewRecorder()
		s.handleSettings(rec, req)
		return rec
	}
	if rec := put(`{"model":"next-model"}`, get.Header().Get("ETag"), map[string]bool{"write": true}); rec.Code != http.StatusForbidden {
		t.Fatalf("non-admin PUT = %d, want 403: %s", rec.Code, rec.Body.String())
	}
	if rec := put(`{"model":"next-model"}`, "", nil); rec.Code != http.StatusPreconditionRequired {
		t.Fatalf("missing If-Match PUT = %d, want 428", rec.Code)
	}
	admin := map[string]bool{"read": true, "write": true, "admin": true}
	if rec := put(`{"apiKeyEnv":"CREATECODE_API_KEY"}`, get.Header().Get("ETag"), admin); rec.Code != http.StatusBadRequest {
		t.Fatalf("unknown/secret field PUT = %d, want 400: %s", rec.Code, rec.Body.String())
	}
	if rec := put(`{"baseURL":"https://user:secret@provider.example/v1?key=secret"}`, get.Header().Get("ETag"), admin); rec.Code != http.StatusBadRequest {
		t.Fatalf("credential-bearing endpoint PUT = %d, want 400: %s", rec.Code, rec.Body.String())
	}
	updated := put(`{"model":"next-model","budgetTokens":5000,"budgetSteps":0,"maxConcurrency":4}`, get.Header().Get("ETag"), admin)
	if updated.Code != http.StatusOK {
		t.Fatalf("valid PUT = %d %s", updated.Code, updated.Body.String())
	}
	if updated.Header().Get("ETag") == get.Header().Get("ETag") {
		t.Fatal("PUT did not advance ETag")
	}
	var after map[string]any
	if err := json.Unmarshal(updated.Body.Bytes(), &after); err != nil {
		t.Fatal(err)
	}
	if after["model"] != "model-from-environment" || after["budgetTokens"].(float64) != 9000 {
		t.Fatalf("user values unexpectedly overrode environment: %#v", after)
	}
	if rec := put(`{"model":"retry"}`, get.Header().Get("ETag"), admin); rec.Code != http.StatusPreconditionFailed {
		t.Fatalf("stale ETag PUT = %d, want 412: %s", rec.Code, rec.Body.String())
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"# keep this", "model = next-model", "budget.tokens = 5000", "budget.steps = 0", "serve.max_concurrency = 4", "api_key_env = CREATECODE_API_KEY"} {
		if !strings.Contains(string(data), want) {
			t.Fatalf("updated user config missing %q: %s", want, data)
		}
	}
	if !strings.Contains(string(data), "base_url = https://user:secret@provider.example/v1?key=query-secret\n") || strings.Contains(string(data), "?key=secret\n") {
		t.Fatalf("rejected endpoint changed the existing user value: %s", data)
	}
}

func readAll(t *testing.T, resp *http.Response) any {
	t.Helper()
	var v any
	if err := json.NewDecoder(resp.Body).Decode(&v); err != nil {
		t.Fatal(err)
	}
	return v
}
