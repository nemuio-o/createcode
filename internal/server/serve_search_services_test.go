package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nemuio-o/createcode/internal/config"
	"github.com/nemuio-o/createcode/internal/search"
	"github.com/nemuio-o/createcode/internal/searxng"
)

func isolateSearchServiceConfig(t *testing.T) {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("CREATECODE_USER_CONFIG", filepath.Join(dir, "config"))
	t.Setenv("CREATECODE_SECRETS", filepath.Join(dir, "secrets.json"))
	for _, name := range []string{
		"CREATECODE_SEARCH_PROVIDER", "EXA_API_KEY", "TAVILY_API_KEY", "BRAVE_API_KEY", "SERPER_API_KEY", "SEARXNG_URL",
	} {
		t.Setenv(name, "")
	}
}

func searchServiceRequest(t *testing.T, s *server, method, service, body, scopes, remote string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(method, "/api/v1/search/services/"+service, strings.NewReader(body))
	req.SetPathValue("service", service)
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	req = providerAdminCtx(req, scopes, remote)
	rec := httptest.NewRecorder()
	s.handleSearchService(rec, req)
	return rec
}

type searchSetupBody struct {
	Provider string `json:"provider"`
	Problem  string `json:"problem"`
	Selected string `json:"selected"`
	FixedBy  string `json:"fixedBy"`
	Services []struct {
		ID        string `json:"id"`
		KeyURL    string `json:"keyURL"`
		KeySource string `json:"keySource"`
	} `json:"services"`
}

func TestSearchServicePutSavesKeyAndSelects(t *testing.T) {
	isolateSearchServiceConfig(t)
	s := newTestServer(t, 2, time.Second)
	rec := searchServiceRequest(t, s, http.MethodPut, "brave", `{"apiKey":"brave-secret-key"}`, "read write admin", "127.0.0.1:12345")
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT = %d %s", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), "brave-secret-key") {
		t.Fatal("response leaked the API key")
	}
	var out searchSetupBody
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if out.Selected != "brave" || out.Provider != "brave" {
		t.Fatalf("setup = %+v, want selected and provider brave", out)
	}
	if len(out.Services) != 4 || out.Services[0].ID != "brave" || out.Services[0].KeySource != "saved" || out.Services[0].KeyURL == "" {
		t.Fatalf("services = %+v", out.Services)
	}
	if keys, err := config.KeyPool("search-brave"); err != nil || len(keys) != 1 || keys[0] != "brave-secret-key" {
		t.Fatalf("stored keys = %v, err=%v", keys, err)
	}
	settings, _, err := config.ReadEditableUserSettings()
	if err != nil {
		t.Fatal(err)
	}
	if settings["search.provider"] != "brave" {
		t.Fatalf("saved choice = %q", settings["search.provider"])
	}
}

func TestSearchServicePutWithoutKeyConflicts(t *testing.T) {
	isolateSearchServiceConfig(t)
	s := newTestServer(t, 2, time.Second)
	rec := searchServiceRequest(t, s, http.MethodPut, "tavily", `{}`, "read write admin", "127.0.0.1:12345")
	if rec.Code != http.StatusConflict {
		t.Fatalf("PUT without key = %d %s, want 409", rec.Code, rec.Body.String())
	}
	if settings, _, _ := config.ReadEditableUserSettings(); settings["search.provider"] != "" {
		t.Fatalf("choice saved without a key: %q", settings["search.provider"])
	}
}

func TestSearchServicePutSearxngNeedsAddress(t *testing.T) {
	isolateSearchServiceConfig(t)
	s := newTestServer(t, 2, time.Second)
	rec := searchServiceRequest(t, s, http.MethodPut, "searxng", `{}`, "read write admin", "127.0.0.1:12345")
	if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "set up SearXNG first") {
		t.Fatalf("PUT searxng without address = %d %s", rec.Code, rec.Body.String())
	}
	if err := config.SetUserConfig("searxng.url", "http://127.0.0.1:8899"); err != nil {
		t.Fatal(err)
	}
	rec = searchServiceRequest(t, s, http.MethodPut, "searxng", `{}`, "read write admin", "127.0.0.1:12345")
	if rec.Code != http.StatusOK {
		t.Fatalf("PUT searxng with address = %d %s", rec.Code, rec.Body.String())
	}
	var out searchSetupBody
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	if out.Selected != "searxng" {
		t.Fatalf("selected = %q, want searxng", out.Selected)
	}
}

func TestSearchServiceDeleteClearsSelectedChoice(t *testing.T) {
	isolateSearchServiceConfig(t)
	s := newTestServer(t, 2, time.Second)
	if rec := searchServiceRequest(t, s, http.MethodPut, "modern", `{}`, "read write admin", "127.0.0.1:1"); rec.Code != http.StatusNotFound {
		t.Fatalf("unknown service = %d, want 404", rec.Code)
	}
	if rec := searchServiceRequest(t, s, http.MethodPut, "brave", `{"apiKey":"brave-key"}`, "read write admin", "127.0.0.1:1"); rec.Code != http.StatusOK {
		t.Fatalf("select = %d %s", rec.Code, rec.Body.String())
	}
	rec := searchServiceRequest(t, s, http.MethodDelete, "brave", "", "read write admin", "127.0.0.1:1")
	if rec.Code != http.StatusOK {
		t.Fatalf("DELETE = %d %s", rec.Code, rec.Body.String())
	}
	if keys, _ := config.KeyPool("search-brave"); len(keys) != 0 {
		t.Fatalf("key still stored: %v", keys)
	}
	if settings, _, _ := config.ReadEditableUserSettings(); settings["search.provider"] != "" {
		t.Fatalf("choice was not cleared: %q", settings["search.provider"])
	}
	var out searchSetupBody
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	if out.Selected != "" {
		t.Fatalf("selected = %q, want empty", out.Selected)
	}
}

func TestSearchServiceDeleteUnselectedKeepsChoice(t *testing.T) {
	isolateSearchServiceConfig(t)
	s := newTestServer(t, 2, time.Second)
	if rec := searchServiceRequest(t, s, http.MethodPut, "brave", `{"apiKey":"brave-key"}`, "read write admin", "127.0.0.1:1"); rec.Code != http.StatusOK {
		t.Fatalf("select = %d %s", rec.Code, rec.Body.String())
	}
	if _, err := config.ReplaceSecretKey("search-exa", "exa-key"); err != nil {
		t.Fatal(err)
	}
	rec := searchServiceRequest(t, s, http.MethodDelete, "exa", "", "read write admin", "127.0.0.1:1")
	if rec.Code != http.StatusOK {
		t.Fatalf("DELETE = %d %s", rec.Code, rec.Body.String())
	}
	if settings, _, _ := config.ReadEditableUserSettings(); settings["search.provider"] != "brave" {
		t.Fatalf("choice = %q, want brave kept", settings["search.provider"])
	}
	if keys, _ := config.KeyPool("search-exa"); len(keys) != 0 {
		t.Fatalf("exa key still stored: %v", keys)
	}
}

func TestSearchCheckServiceMapsStatuses(t *testing.T) {
	isolateSearchServiceConfig(t)
	old := search.ServiceBaseURLs["brave"]
	t.Cleanup(func() { search.ServiceBaseURLs["brave"] = old })
	if _, err := config.ReplaceSecretKey("search-brave", "brave-check-key"); err != nil {
		t.Fatal(err)
	}
	// The search providers use httpClient, so a loopback test server is reachable.
	status := http.StatusOK
	body := `{"web":{"results":[{"title":"CreateCode","url":"https://example.com","description":"snippet"}]}}`
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Query().Get("q") != "createcode" || r.URL.Query().Get("count") != "3" {
			t.Errorf("query = %q", r.URL.RawQuery)
		}
		if r.Header.Get("X-Subscription-Token") != "brave-check-key" {
			t.Errorf("token header missing")
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = w.Write([]byte(body))
	}))
	defer fake.Close()
	search.ServiceBaseURLs["brave"] = fake.URL

	s := newTestServer(t, 1, time.Second)
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	out := postSearchCheck(t, ts, `{"service":"brave"}`)
	if !out.OK || out.Status != http.StatusOK || out.Results != 1 || out.URL != "" {
		t.Fatalf("ok result = %+v", out)
	}

	status, body = http.StatusUnauthorized, `{"error":"bad key"}`
	out = postSearchCheck(t, ts, `{"service":"brave"}`)
	if out.OK || out.Status != http.StatusUnauthorized || out.Message != "The service rejected the API key." {
		t.Fatalf("401 result = %+v", out)
	}

	status, body = http.StatusUnprocessableEntity, `{"error":{"code":"SUBSCRIPTION_TOKEN_INVALID"}}`
	out = postSearchCheck(t, ts, `{"service":"brave"}`)
	if out.OK || out.Status != http.StatusUnauthorized || out.Message != "The service rejected the API key." {
		t.Fatalf("422 result = %+v", out)
	}

	status, body = http.StatusTooManyRequests, `{"error":"limit"}`
	out = postSearchCheck(t, ts, `{"service":"brave"}`)
	if out.OK || out.Status != http.StatusTooManyRequests || out.Message != "The service says its limit is reached. Try again later or check your plan." {
		t.Fatalf("429 result = %+v", out)
	}

	resp, err := postIdem(t, ts.URL+"/api/v1/search/check", `{"service":"brave","url":"http://127.0.0.1:1"}`)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("service+url status = %d, want 400", resp.StatusCode)
	}
}

func TestSearchServiceAccessRules(t *testing.T) {
	isolateSearchServiceConfig(t)
	s := newTestServer(t, 2, time.Second)
	if rec := searchServiceRequest(t, s, http.MethodPut, "brave", `{"apiKey":"k"}`, "read write", "127.0.0.1:1"); rec.Code != http.StatusForbidden {
		t.Fatalf("non-admin = %d, want 403", rec.Code)
	}
	if rec := searchServiceRequest(t, s, http.MethodDelete, "brave", "", "read write", "127.0.0.1:1"); rec.Code != http.StatusForbidden {
		t.Fatalf("non-admin delete = %d, want 403", rec.Code)
	}
	if rec := searchServiceRequest(t, s, http.MethodPut, "brave", `{"apiKey":"remote-key"}`, "read write admin", "192.0.2.5:12345"); rec.Code != http.StatusBadRequest {
		t.Fatalf("plain-http remote = %d %s, want 400", rec.Code, rec.Body.String())
	}
	if keys, _ := config.KeyPool("search-brave"); len(keys) != 0 {
		t.Fatal("remote request stored a key")
	}
	if rec := searchServiceRequest(t, s, http.MethodDelete, "searxng", "", "read write admin", "127.0.0.1:1"); rec.Code != http.StatusNotFound {
		t.Fatalf("delete searxng = %d, want 404", rec.Code)
	}
}

func TestSearxngSetupClearsChoiceButRestartKeepsIt(t *testing.T) {
	isolateSearchServiceConfig(t)
	s := newTestServer(t, 2, time.Second)
	s.searxng = searxng.NewForPlatform(filepath.Join(t.TempDir(), "searxng"), "unsupported/none")
	if err := config.SetUserConfig("search.provider", "brave"); err != nil {
		t.Fatal(err)
	}
	if err := saveSearxngChoice("http://127.0.0.1:8899"); err != nil {
		t.Fatal(err)
	}
	settings, _, err := config.ReadEditableUserSettings()
	if err != nil {
		t.Fatal(err)
	}
	if settings["searxng.url"] != "http://127.0.0.1:8899" || settings["search.provider"] != "" {
		t.Fatalf("after setup = %#v", settings)
	}

	if err := config.SetUserConfig("search.provider", "brave"); err != nil {
		t.Fatal(err)
	}
	base := "http://127.0.0.1:8900"
	if err := saveSearxngURL(&base, ""); err != nil {
		t.Fatal(err)
	}
	settings, _, err = config.ReadEditableUserSettings()
	if err != nil {
		t.Fatal(err)
	}
	if settings["search.provider"] != "brave" {
		t.Fatalf("restart changed the choice: %#v", settings)
	}
}

func TestSearchSetupNamesAnAddressFromTheEnvironment(t *testing.T) {
	t.Setenv("CREATECODE_USER_CONFIG", filepath.Join(t.TempDir(), "config"))
	t.Setenv("CREATECODE_SECRETS", filepath.Join(t.TempDir(), "secrets.json"))
	t.Setenv("CREATECODE_SEARCH_PROVIDER", "")
	t.Setenv("SEARXNG_URL", "http://127.0.0.1:8899")
	s := newTestServer(t, 2, time.Second)
	rec := httptest.NewRecorder()
	s.writeSearchSetup(rec, httptest.NewRequest(http.MethodGet, "/api/v1/search/setup", nil), http.StatusOK)
	if !strings.Contains(rec.Body.String(), `"selected":"searxng"`) {
		t.Fatalf("setup = %s, want searxng selected", rec.Body.String())
	}
}
