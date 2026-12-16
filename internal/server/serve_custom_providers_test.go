package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/nemuio-o/createcode/internal/config"
	"github.com/nemuio-o/createcode/internal/model"
)

func providerAdminCtx(req *http.Request, scopes string, remote string) *http.Request {
	req.RemoteAddr = remote
	return req.WithContext(context.WithValue(req.Context(), authCtxKey{}, authInfo{subject: "provider-test", scopes: scopeSet(scopes)}))
}

func callProviderRoot(t *testing.T, s *server, method, body, scopes, remote string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, "/api/v1/providers", strings.NewReader(body))
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	req = providerAdminCtx(req, scopes, remote)
	rec := httptest.NewRecorder()
	s.handleProviderPresets(rec, req)
	return rec
}

func callProviderItem(t *testing.T, s *server, method, id, body, scopes, remote string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, "/api/v1/providers/"+id, strings.NewReader(body))
	req.SetPathValue("provider", id)
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	req = providerAdminCtx(req, scopes, remote)
	rec := httptest.NewRecorder()
	s.handleProviderItem(rec, req)
	return rec
}

func providerListItems(t *testing.T, s *server) []map[string]any {
	t.Helper()
	rec := callProviderRoot(t, s, http.MethodGet, "", "read", "127.0.0.1:1")
	if rec.Code != http.StatusOK {
		t.Fatalf("GET providers = %d %s", rec.Code, rec.Body.String())
	}
	var out struct {
		Items []map[string]any `json:"items"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	return out.Items
}

func modelItems(t *testing.T, s *server) []map[string]any {
	t.Helper()
	rec := httptest.NewRecorder()
	s.handleModels(rec, httptest.NewRequest(http.MethodGet, "/api/v1/models", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET models = %d %s", rec.Code, rec.Body.String())
	}
	var out struct {
		Items []map[string]any `json:"items"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	return out.Items
}

func TestCustomProviderLifecycle(t *testing.T) {
	isolateProviderConfig(t)
	s := newTestServer(t, 2, time.Second)
	const admin, loopback = "read write admin", "127.0.0.1:1"

	if rec := callProviderRoot(t, s, http.MethodPost, `{"name":"Not Admin","baseURL":"http://localhost:11434/v1","protocol":"openai"}`, "read write", loopback); rec.Code != http.StatusForbidden {
		t.Fatalf("non-admin create = %d", rec.Code)
	}
	if rec := callProviderRoot(t, s, http.MethodPost, `{"name":"Bad Proto","baseURL":"http://localhost:11434/v1","protocol":"grpc"}`, admin, loopback); rec.Code != http.StatusBadRequest {
		t.Fatalf("bad protocol = %d", rec.Code)
	}
	if rec := callProviderRoot(t, s, http.MethodPost, `{"name":"Extra","baseURL":"http://localhost:11434/v1","protocol":"openai","unknown":1}`, admin, loopback); rec.Code != http.StatusBadRequest {
		t.Fatalf("unknown field = %d", rec.Code)
	}
	if rec := callProviderRoot(t, s, http.MethodPost, `{"name":"Remote","baseURL":"http://example.com/v1","protocol":"openai","apiKey":"secret"}`, admin, loopback); rec.Code != http.StatusBadRequest || !strings.Contains(strings.ToLower(rec.Body.String()), "https") {
		t.Fatalf("plain http non-local with key = %d %s", rec.Code, rec.Body.String())
	}
	rec := callProviderRoot(t, s, http.MethodPost, `{"name":"My Local","baseURL":"http://localhost:11434/v1/chat/completions/","protocol":"openai","apiKey":"local-secret"}`, admin, loopback)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create = %d %s", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), "local-secret") {
		t.Fatal("create response leaked the API key")
	}
	var created map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	if created["id"] != "my-local" || created["baseURL"] != "http://localhost:11434/v1" || created["protocol"] != "openai" || created["custom"] != true || created["connected"] != true || created["keyConfigured"] != true {
		t.Fatalf("created = %#v", created)
	}
	customs := config.CustomProviders()
	if len(customs) != 1 || customs[0].ID != "my-local" {
		t.Fatalf("custom providers = %+v", customs)
	}
	if keys, _ := config.KeyPool("custom-my-local"); len(keys) != 1 || keys[0] != "local-secret" {
		t.Fatalf("custom keys = %v", keys)
	}

	dup := callProviderRoot(t, s, http.MethodPost, `{"name":"Duplicate","baseURL":"HTTP://LOCALHOST:11434/v1/","protocol":"openai"}`, admin, loopback)
	if dup.Code != http.StatusConflict || !strings.Contains(dup.Body.String(), "already listed") || !strings.Contains(dup.Body.String(), "My Local") {
		t.Fatalf("duplicate URL = %d %s", dup.Code, dup.Body.String())
	}
	second := callProviderRoot(t, s, http.MethodPost, `{"name":"My Local","baseURL":"http://localhost:11435/v1","protocol":"openai"}`, admin, loopback)
	if second.Code != http.StatusCreated || !strings.Contains(second.Body.String(), `"id":"my-local-2"`) {
		t.Fatalf("unique id = %d %s", second.Code, second.Body.String())
	}

	items := providerListItems(t, s)
	found := false
	for _, item := range items {
		if item["id"] == "my-local" {
			found = true
			if item["custom"] != true || item["protocol"] != "openai" || item["connected"] != true || item["keyConfigured"] != true || item["modelCount"].(float64) != 0 {
				t.Fatalf("item = %#v", item)
			}
			if _, ok := item["modelsAt"]; ok {
				t.Fatalf("modelsAt present without cache: %#v", item)
			}
		}
	}
	if !found {
		t.Fatal("custom provider missing from list")
	}

	if rec := callProviderItem(t, s, http.MethodPut, "deepseek", `{"name":"X","baseURL":"https://api.deepseek.com","protocol":"openai"}`, admin, loopback); rec.Code != http.StatusConflict {
		t.Fatalf("built-in update = %d", rec.Code)
	}
	updated := callProviderItem(t, s, http.MethodPut, "my-local", `{"name":"My Local Renamed","baseURL":"https://127.0.0.1:9443/v1","protocol":"openai"}`, admin, loopback)
	if updated.Code != http.StatusOK {
		t.Fatalf("update = %d %s", updated.Code, updated.Body.String())
	}
	var updatedItem map[string]any
	_ = json.Unmarshal(updated.Body.Bytes(), &updatedItem)
	if updatedItem["keyConfigured"] != false || updatedItem["name"] != "My Local Renamed" {
		t.Fatalf("updated = %#v", updatedItem)
	}
	if keys, _ := config.KeyPool("custom-my-local"); len(keys) != 0 {
		t.Fatalf("host change kept the stored key: %v", keys)
	}
	if rec := providerRequest(t, s, http.MethodPut, "my-local/key", `{"apiKey":"kept-secret"}`, admin, loopback); rec.Code != http.StatusOK {
		t.Fatalf("save key = %d %s", rec.Code, rec.Body.String())
	}
	pathOnly := callProviderItem(t, s, http.MethodPut, "my-local", `{"name":"My Local Renamed","baseURL":"https://127.0.0.1:9443/v2","protocol":"openai"}`, admin, loopback)
	if pathOnly.Code != http.StatusOK || !strings.Contains(pathOnly.Body.String(), `"keyConfigured":true`) {
		t.Fatalf("path-only update = %d %s", pathOnly.Code, pathOnly.Body.String())
	}

	if rec := callProviderItem(t, s, http.MethodDelete, "deepseek", "", admin, loopback); rec.Code != http.StatusConflict {
		t.Fatalf("built-in delete = %d", rec.Code)
	}
	if rec := callProviderItem(t, s, http.MethodDelete, "my-local-2", "", admin, loopback); rec.Code != http.StatusNoContent {
		t.Fatalf("delete = %d %s", rec.Code, rec.Body.String())
	}
	if got := config.CustomProviders(); len(got) != 1 || got[0].ID != "my-local" {
		t.Fatalf("after delete = %+v", got)
	}
}

func TestCustomProviderDeleteInUseRules(t *testing.T) {
	isolateProviderConfig(t)
	s := newTestServer(t, 2, time.Second)
	const admin, loopback = "read write admin", "127.0.0.1:1"
	for _, body := range []string{
		`{"name":"One","baseURL":"http://localhost:11434/v1","protocol":"openai"}`,
		`{"name":"Two","baseURL":"http://localhost:11435/v1","protocol":"openai"}`,
	} {
		if rec := callProviderRoot(t, s, http.MethodPost, body, admin, loopback); rec.Code != http.StatusCreated {
			t.Fatalf("create = %d %s", rec.Code, rec.Body.String())
		}
	}
	if err := config.SetUserConfig("base_url", "http://localhost:11434/v1"); err != nil {
		t.Fatal(err)
	}
	if err := config.SetUserConfig("model", "some-model"); err != nil {
		t.Fatal(err)
	}
	if rec := callProviderItem(t, s, http.MethodDelete, "one", "", admin, loopback); rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "provider in use") {
		t.Fatalf("delete in use with another connected = %d %s", rec.Code, rec.Body.String())
	}
	if rec := callProviderItem(t, s, http.MethodDelete, "two", "", admin, loopback); rec.Code != http.StatusNoContent {
		t.Fatalf("delete unused custom = %d %s", rec.Code, rec.Body.String())
	}
	if rec := callProviderItem(t, s, http.MethodDelete, "one", "", admin, loopback); rec.Code != http.StatusNoContent {
		t.Fatalf("delete in use alone = %d %s", rec.Code, rec.Body.String())
	}
	stored, _, err := config.ReadEditableUserSettings()
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := stored["base_url"]; ok {
		t.Fatalf("base_url was not cleared: %#v", stored)
	}
	if _, ok := stored["model"]; ok {
		t.Fatalf("model was not cleared: %#v", stored)
	}
}

func TestSettingsAndProviderSetupPinPlainSessionModels(t *testing.T) {
	isolateProviderConfig(t)
	s := newTestServer(t, 2, time.Second)
	if _, err := config.ReplaceSecretKey("deepseek", "deep-key"); err != nil {
		t.Fatal(err)
	}
	if err := config.SetUserConfig("base_url", "https://api.deepseek.com"); err != nil {
		t.Fatal(err)
	}
	if err := config.SetUserConfig("model", "deepseek-flash"); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	plainID, err := s.st.CreateSession(ctx, "plain", "", "plain-model")
	if err != nil {
		t.Fatal(err)
	}
	refID, err := s.st.CreateSession(ctx, "ref", "", "openai::existing-model")
	if err != nil {
		t.Fatal(err)
	}
	emptyID, err := s.st.CreateSession(ctx, "empty", "", "")
	if err != nil {
		t.Fatal(err)
	}
	_, etag, err := config.ReadEditableUserSettings()
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPut, "/api/v1/settings", strings.NewReader(`{"baseURL":"https://api.openai.com/v1"}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("If-Match", etag)
	req = providerAdminCtx(req, "read write admin", "127.0.0.1:1")
	rec := httptest.NewRecorder()
	s.handleSettings(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("settings PUT = %d %s", rec.Code, rec.Body.String())
	}
	checkModel := func(id, want string) {
		t.Helper()
		sess, err := s.st.GetSession(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		if sess.Model != want {
			t.Fatalf("session %s model = %q, want %q", id, sess.Model, want)
		}
	}
	checkModel(plainID, "deepseek::plain-model")
	checkModel(refID, "openai::existing-model")
	checkModel(emptyID, "")
}

func TestProviderCheckCachesListAndReportsKeyVerified(t *testing.T) {
	isolateProviderConfig(t)
	s := newTestServer(t, 2, time.Second)
	original := fetchProviderModels
	t.Cleanup(func() { fetchProviderModels = original })
	fetchProviderModels = func(context.Context, string, string, string) ([]model.Listed, error) {
		return []model.Listed{{ID: "m1", Name: "Model 1"}}, nil
	}
	const admin, loopback = "read write admin", "127.0.0.1:1"
	if rec := callProviderRoot(t, s, http.MethodPost, `{"name":"Local","baseURL":"http://localhost:11434/v1","protocol":"openai"}`, admin, loopback); rec.Code != http.StatusCreated {
		t.Fatalf("create = %d %s", rec.Code, rec.Body.String())
	}
	check := func() *httptest.ResponseRecorder {
		return providerRequest(t, s, http.MethodPost, "local/check", "", admin, loopback)
	}
	rec := check()
	if rec.Code != http.StatusOK {
		t.Fatalf("check without key = %d %s", rec.Code, rec.Body.String())
	}
	var out map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if out["ok"] != true || out["keyVerified"] != false || len(out["models"].([]any)) != 1 {
		t.Fatalf("check response = %#v", out)
	}
	if cached, _, ok := model.List("local"); !ok || len(cached) != 1 || cached[0].ID != "m1" {
		t.Fatalf("cached list = %+v, %v", cached, ok)
	}
	if rec := providerRequest(t, s, http.MethodPut, "local/key", `{"apiKey":"local-key"}`, admin, loopback); rec.Code != http.StatusOK {
		t.Fatalf("save key = %d", rec.Code)
	}
	rec = check()
	out = nil
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	if out["keyVerified"] != true {
		t.Fatalf("keyVerified with key = %#v", out)
	}
	if _, err := config.ReplaceSecretKey("xai", "xai-key"); err != nil {
		t.Fatal(err)
	}
	fetchProviderModels = func(context.Context, string, string, string) ([]model.Listed, error) {
		return nil, fmt.Errorf("models endpoint returned 400")
	}
	rec = providerRequest(t, s, http.MethodPost, "xai/check", "", admin, loopback)
	out = nil
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	if out["ok"] != false || out["providerStatus"].(float64) != 401 {
		t.Fatalf("x.ai 400 override = %#v", out)
	}
	if _, err := config.ReplaceSecretKey(config.DefaultSecretName, "cc-key"); err != nil {
		t.Fatal(err)
	}
	fetchProviderModels = func(context.Context, string, string, string) ([]model.Listed, error) {
		return []model.Listed{{ID: "m"}}, nil
	}
	rec = providerRequest(t, s, http.MethodPost, "commandcode/check", "", admin, loopback)
	out = nil
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	if out["keyVerified"] != false {
		t.Fatalf("PublicList keyVerified = %#v", out)
	}
}

func TestModelsEndpointUsesConnectedProvidersAndCache(t *testing.T) {
	isolateProviderConfig(t)
	s := newTestServer(t, 2, time.Second)

	items := modelItems(t, s)
	if len(items) == 0 {
		t.Fatal("static fallback has no items")
	}
	if items[0]["provider"] != "commandcode" {
		t.Fatalf("fallback provider = %v", items[0]["provider"])
	}

	if _, err := config.ReplaceSecretKey("deepseek", "deep-key"); err != nil {
		t.Fatal(err)
	}
	if _, err := config.ReplaceSecretKey(config.DefaultSecretName, "cc-key"); err != nil {
		t.Fatal(err)
	}
	if err := config.SetUserConfig("base_url", "https://api.deepseek.com"); err != nil {
		t.Fatal(err)
	}
	items = modelItems(t, s)
	if len(items) == 0 || items[0]["provider"] != "deepseek" || items[0]["id"] != "deepseek-flash" || items[0]["group"] != "DeepSeek" {
		t.Fatalf("in-use provider first = %#v", items)
	}
	foundPrefixed := false
	foundExcluded := false
	for _, item := range items {
		if item["provider"] == "commandcode" {
			if item["id"] == "commandcode::deepseek/deepseek-v4-flash" {
				foundPrefixed = true
			}
			for _, excluded := range []string{"commandcode::deepseek-flash", "commandcode::gpt-6.1-sol", "commandcode::claude-sonnet-5", "commandcode::gemini-3.8-flash"} {
				if item["id"] == excluded {
					foundExcluded = true
				}
			}
		}
	}
	if !foundPrefixed || foundExcluded {
		t.Fatalf("commandcode static list prefixed=%v excluded=%v", foundPrefixed, foundExcluded)
	}

	if err := model.SaveList("commandcode", []model.Listed{{ID: "deepseek/deepseek-v4-flash", Name: "Raw Name"}}); err != nil {
		t.Fatal(err)
	}
	items = modelItems(t, s)
	foundCatalogName := false
	commandCount := 0
	for _, item := range items {
		if item["provider"] == "commandcode" {
			commandCount++
			if item["id"] == "commandcode::deepseek/deepseek-v4-flash" && item["name"] == "V4 Flash" && item["group"] == "deepseek" {
				foundCatalogName = true
			}
		}
	}
	if !foundCatalogName || commandCount != 1 {
		t.Fatalf("cached commandcode list = %#v", items)
	}

	if err := model.SaveList("deepseek", []model.Listed{{ID: "cached-model", Name: "Cached", ContextWindow: 12345}}); err != nil {
		t.Fatal(err)
	}
	if err := config.SetUserConfig("providers.custom", `[{"id":"customx","name":"Custom X","baseURL":"http://localhost:5555/v1","protocol":"openai"}]`); err != nil {
		t.Fatal(err)
	}
	if err := model.SaveList("customx", []model.Listed{{ID: "cx-model", Name: "CX", ContextWindow: 7777}}); err != nil {
		t.Fatal(err)
	}
	items = modelItems(t, s)
	foundDeepseek := false
	foundCustom := false
	for _, item := range items {
		if item["provider"] == "deepseek" && item["id"] == "cached-model" && item["group"] == "DeepSeek" && item["contextWindow"].(float64) == 12345 {
			foundDeepseek = true
		}
		if item["provider"] == "customx" && item["id"] == "customx::cx-model" && item["providerName"] == "Custom X" && item["contextWindow"].(float64) == 7777 {
			foundCustom = true
		}
	}
	if !foundDeepseek || !foundCustom {
		t.Fatalf("cached models deepseek=%v custom=%v: %#v", foundDeepseek, foundCustom, items)
	}
}

func TestSettingsKeyNeededFalseForCustomProvider(t *testing.T) {
	isolateProviderConfig(t)
	if err := config.SetUserConfig("providers.custom", `[{"id":"local","name":"Local","baseURL":"http://localhost:11434/v1","protocol":"openai"}]`); err != nil {
		t.Fatal(err)
	}
	if err := config.SetUserConfig("base_url", "http://localhost:11434/v1"); err != nil {
		t.Fatal(err)
	}
	s := newTestServer(t, 2, time.Second)
	rec := httptest.NewRecorder()
	s.handleSettings(rec, httptest.NewRequest(http.MethodGet, "/api/v1/settings", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("settings = %d %s", rec.Code, rec.Body.String())
	}
	var out map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	if out["keyNeeded"] != false || out["apiKeySet"] != false {
		t.Fatalf("settings = %#v", out)
	}
}
