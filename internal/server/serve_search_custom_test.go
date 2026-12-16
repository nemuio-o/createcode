package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/nemuio-o/createcode/internal/config"
)

func customSearchCall(t *testing.T, s *server, method, id, body, scopes, remote string) *httptest.ResponseRecorder {
	t.Helper()
	path := "/api/v1/search/custom"
	if id != "" {
		path += "/" + id
	}
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	if id != "" {
		req.SetPathValue("service", id)
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	req = providerAdminCtx(req, scopes, remote)
	rec := httptest.NewRecorder()
	if id == "" {
		s.handleSearchCustomCreate(rec, req)
	} else {
		s.handleSearchCustomItem(rec, req)
	}
	return rec
}

type customSetupBody struct {
	ID       string `json:"id"`
	Provider string `json:"provider"`
	Selected string `json:"selected"`
	Services []struct {
		ID        string `json:"id"`
		Name      string `json:"name"`
		KeyURL    string `json:"keyURL"`
		KeySource string `json:"keySource"`
		Custom    struct {
			URL          string `json:"url"`
			Format       string `json:"format"`
			Method       string `json:"method"`
			QueryParam   string `json:"queryParam"`
			KeyIn        string `json:"keyIn"`
			KeyName      string `json:"keyName"`
			ResultsPath  string `json:"resultsPath"`
			TitleField   string `json:"titleField"`
			URLField     string `json:"urlField"`
			SnippetField string `json:"snippetField"`
		} `json:"custom"`
	} `json:"services"`
}

func decodeCustomSetup(t *testing.T, rec *httptest.ResponseRecorder) customSetupBody {
	t.Helper()
	var out customSetupBody
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("decode setup: %v (%s)", err, rec.Body.String())
	}
	return out
}

func TestCustomSearchCreateSelectsAndSavesKey(t *testing.T) {
	isolateSearchServiceConfig(t)
	s := newTestServer(t, 2, time.Second)
	body := `{"name":"My Search","url":"http://127.0.0.1:8899/search","format":"json","apiKey":"custom-secret"}`
	rec := customSearchCall(t, s, http.MethodPost, "", body, "read write admin", "127.0.0.1:12345")
	if rec.Code != http.StatusCreated {
		t.Fatalf("POST = %d %s", rec.Code, rec.Body.String())
	}
	if strings.Contains(rec.Body.String(), "custom-secret") {
		t.Fatal("response leaked the API key")
	}
	out := decodeCustomSetup(t, rec)
	if out.ID != "custom-my-search" || out.Selected != out.ID || out.Provider != out.ID {
		t.Fatalf("setup = %+v, want id selected as provider", out)
	}
	if len(out.Services) != 5 {
		t.Fatalf("services = %+v, want the four built-ins and the custom one", out.Services)
	}
	if out.Services[0].Name == "" || out.Services[0].KeyURL == "" {
		t.Fatalf("built-in entry = %+v, want a name and key URL", out.Services[0])
	}
	custom := out.Services[4]
	if custom.ID != out.ID || custom.Name != "My Search" || custom.KeyURL != "" || custom.KeySource != "saved" {
		t.Fatalf("custom entry = %+v", custom)
	}
	if custom.Custom.URL != "http://127.0.0.1:8899/search" || custom.Custom.Format != "json" ||
		custom.Custom.Method != "GET" || custom.Custom.QueryParam != "q" || custom.Custom.KeyIn != "header" ||
		custom.Custom.KeyName != "Authorization" || custom.Custom.ResultsPath != "results" {
		t.Fatalf("custom fields = %+v", custom.Custom)
	}
	if keys, err := config.KeyPool("search-" + out.ID); err != nil || len(keys) != 1 || keys[0] != "custom-secret" {
		t.Fatalf("stored keys = %v, err=%v", keys, err)
	}
	settings, _, err := config.ReadEditableUserSettings()
	if err != nil {
		t.Fatal(err)
	}
	if settings[searchProviderSetting] != out.ID || !strings.Contains(settings["search.custom"], out.ID) {
		t.Fatalf("settings = %#v", settings)
	}
}

func TestCustomSearchCreateDuplicateConflicts(t *testing.T) {
	isolateSearchServiceConfig(t)
	s := newTestServer(t, 2, time.Second)
	first := `{"name":"First","url":"https://search.example/api","format":"json"}`
	if rec := customSearchCall(t, s, http.MethodPost, "", first, "read write admin", "127.0.0.1:1"); rec.Code != http.StatusCreated {
		t.Fatalf("first = %d %s", rec.Code, rec.Body.String())
	}
	second := `{"name":"Second","url":"https://search.example/api","format":"json"}`
	if rec := customSearchCall(t, s, http.MethodPost, "", second, "read write admin", "127.0.0.1:1"); rec.Code != http.StatusConflict {
		t.Fatalf("duplicate = %d %s, want 409", rec.Code, rec.Body.String())
	}
}

func TestCustomSearchUpdateKeepsKeyAndDropsItOnHostChange(t *testing.T) {
	isolateSearchServiceConfig(t)
	s := newTestServer(t, 2, time.Second)
	create := `{"name":"Edit","url":"http://127.0.0.1:8899/search","format":"json","apiKey":"edit-key"}`
	rec := customSearchCall(t, s, http.MethodPost, "", create, "read write admin", "127.0.0.1:1")
	if rec.Code != http.StatusCreated {
		t.Fatalf("create = %d %s", rec.Code, rec.Body.String())
	}
	id := decodeCustomSetup(t, rec).ID

	renamed := `{"name":"Renamed","url":"http://127.0.0.1:8899/search","format":"json"}`
	if rec := customSearchCall(t, s, http.MethodPut, id, renamed, "read write admin", "127.0.0.1:1"); rec.Code != http.StatusOK {
		t.Fatalf("rename = %d %s", rec.Code, rec.Body.String())
	}
	if keys, _ := config.KeyPool("search-" + id); len(keys) != 1 || keys[0] != "edit-key" {
		t.Fatalf("keys after rename = %v, want the saved key", keys)
	}

	moved := `{"name":"Renamed","url":"http://127.0.0.1:9999/search","format":"json"}`
	if rec := customSearchCall(t, s, http.MethodPut, id, moved, "read write admin", "127.0.0.1:1"); rec.Code != http.StatusOK {
		t.Fatalf("move = %d %s", rec.Code, rec.Body.String())
	}
	if keys, _ := config.KeyPool("search-" + id); len(keys) != 0 {
		t.Fatalf("keys after host change = %v, want none", keys)
	}
	settings, _, _ := config.ReadEditableUserSettings()
	if !strings.Contains(settings["search.custom"], "127.0.0.1:9999") {
		t.Fatalf("new URL was not stored: %#v", settings)
	}
}

func TestCustomSearchDeleteClearsChoice(t *testing.T) {
	isolateSearchServiceConfig(t)
	s := newTestServer(t, 2, time.Second)
	create := `{"name":"Gone","url":"https://gone.example/search","format":"json","apiKey":"gone-key"}`
	rec := customSearchCall(t, s, http.MethodPost, "", create, "read write admin", "127.0.0.1:1")
	if rec.Code != http.StatusCreated {
		t.Fatalf("create = %d %s", rec.Code, rec.Body.String())
	}
	id := decodeCustomSetup(t, rec).ID
	rec = customSearchCall(t, s, http.MethodDelete, id, "", "read write admin", "127.0.0.1:1")
	if rec.Code != http.StatusOK {
		t.Fatalf("delete = %d %s", rec.Code, rec.Body.String())
	}
	out := decodeCustomSetup(t, rec)
	if out.Selected != "" || out.Provider != "" {
		t.Fatalf("setup = %+v, want no selection", out)
	}
	settings, _, _ := config.ReadEditableUserSettings()
	if settings[searchProviderSetting] != "" || strings.Contains(settings["search.custom"], id) {
		t.Fatalf("settings = %#v", settings)
	}
	if keys, _ := config.KeyPool("search-" + id); len(keys) != 0 {
		t.Fatalf("key still stored: %v", keys)
	}
}

func TestCustomSearchCanBeChosenWithoutKey(t *testing.T) {
	isolateSearchServiceConfig(t)
	s := newTestServer(t, 2, time.Second)
	first := `{"name":"Keyless A","url":"https://a.example/search","format":"json"}`
	A := decodeCustomSetup(t, customSearchCall(t, s, http.MethodPost, "", first, "read write admin", "127.0.0.1:1")).ID
	second := `{"name":"Keyless B","url":"https://b.example/search","format":"json"}`
	B := decodeCustomSetup(t, customSearchCall(t, s, http.MethodPost, "", second, "read write admin", "127.0.0.1:1")).ID

	rec := searchServiceRequest(t, s, http.MethodPut, A, `{}`, "read write admin", "127.0.0.1:1")
	if rec.Code != http.StatusOK {
		t.Fatalf("choose without key = %d %s", rec.Code, rec.Body.String())
	}
	out := decodeCustomSetup(t, rec)
	if out.Selected != A || out.Provider != A {
		t.Fatalf("setup = %+v, want %s selected (was %s)", out, A, B)
	}
}

func TestCustomSearchCheckOKAndFormatProblem(t *testing.T) {
	isolateSearchServiceConfig(t)
	var response atomic.Value
	response.Store(`{"results":[{"title":"T","url":"https://x.example","snippet":"S"}]}`)
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(response.Load().(string)))
	}))
	defer fake.Close()

	s := newTestServer(t, 2, time.Second)
	create := `{"name":"Checked","url":"` + fake.URL + `/search","format":"json"}`
	rec := customSearchCall(t, s, http.MethodPost, "", create, "read write admin", "127.0.0.1:1")
	if rec.Code != http.StatusCreated {
		t.Fatalf("create = %d %s", rec.Code, rec.Body.String())
	}
	id := decodeCustomSetup(t, rec).ID

	ts := httptest.NewServer(s.handler())
	defer ts.Close()
	out := postSearchCheck(t, ts, `{"service":"`+id+`"}`)
	if !out.OK || out.Status != http.StatusOK || out.Results != 1 {
		t.Fatalf("ok result = %+v", out)
	}
	if out.Message == "Save an API key for this service first." {
		t.Fatal("a keyless custom service asked for a key")
	}

	response.Store(`{"items":[]}`)
	out = postSearchCheck(t, ts, `{"service":"`+id+`"}`)
	if out.OK || out.Status != http.StatusOK || out.Message != "The answer does not have the expected format." {
		t.Fatalf("format result = %+v", out)
	}
}

func TestCustomSearchBraveCheckMaps422(t *testing.T) {
	isolateSearchServiceConfig(t)
	fake := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnprocessableEntity)
	}))
	defer fake.Close()

	s := newTestServer(t, 2, time.Second)
	create := `{"name":"Brave Way","url":"` + fake.URL + `","format":"brave"}`
	rec := customSearchCall(t, s, http.MethodPost, "", create, "read write admin", "127.0.0.1:1")
	if rec.Code != http.StatusCreated {
		t.Fatalf("create = %d %s", rec.Code, rec.Body.String())
	}
	id := decodeCustomSetup(t, rec).ID

	ts := httptest.NewServer(s.handler())
	defer ts.Close()
	out := postSearchCheck(t, ts, `{"service":"`+id+`"}`)
	if out.OK || out.Status != http.StatusUnauthorized || out.Message != "The service rejected the API key." {
		t.Fatalf("422 result = %+v", out)
	}
}

func TestCustomSearchAccessRules(t *testing.T) {
	isolateSearchServiceConfig(t)
	s := newTestServer(t, 2, time.Second)
	body := `{"name":"Locked","url":"https://locked.example/search","format":"json"}`
	if rec := customSearchCall(t, s, http.MethodPost, "", body, "read write", "127.0.0.1:1"); rec.Code != http.StatusForbidden {
		t.Fatalf("non-admin create = %d, want 403", rec.Code)
	}
	if rec := customSearchCall(t, s, http.MethodPut, "custom-locked", body, "read write", "127.0.0.1:1"); rec.Code != http.StatusForbidden {
		t.Fatalf("non-admin update = %d, want 403", rec.Code)
	}
	if rec := customSearchCall(t, s, http.MethodDelete, "custom-locked", "", "read write", "127.0.0.1:1"); rec.Code != http.StatusForbidden {
		t.Fatalf("non-admin delete = %d, want 403", rec.Code)
	}
}

func TestCustomSearchPlainHTTPRemoteKeyRejected(t *testing.T) {
	isolateSearchServiceConfig(t)
	s := newTestServer(t, 2, time.Second)
	body := `{"name":"Remote","url":"http://192.0.2.5/search","format":"json","apiKey":"remote-key"}`
	rec := customSearchCall(t, s, http.MethodPost, "", body, "read write admin", "127.0.0.1:1")
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "https") {
		t.Fatalf("POST = %d %s, want 400 for a remote plain-http key", rec.Code, rec.Body.String())
	}
	if got := config.CustomSearches(); len(got) != 0 {
		t.Fatalf("custom list = %+v, want nothing saved", got)
	}
	if keys, _ := config.KeyPool("search-custom-remote"); len(keys) != 0 {
		t.Fatalf("key was saved: %v", keys)
	}
}

func TestCustomSearchServiceDeleteKeepsChoice(t *testing.T) {
	isolateSearchServiceConfig(t)
	s := newTestServer(t, 2, time.Second)
	create := `{"name":"Keep","url":"https://keep.example/search","format":"json","apiKey":"keep-key"}`
	rec := customSearchCall(t, s, http.MethodPost, "", create, "read write admin", "127.0.0.1:1")
	if rec.Code != http.StatusCreated {
		t.Fatalf("create = %d %s", rec.Code, rec.Body.String())
	}
	id := decodeCustomSetup(t, rec).ID
	if rec := searchServiceRequest(t, s, http.MethodDelete, id, "", "read write admin", "127.0.0.1:1"); rec.Code != http.StatusOK {
		t.Fatalf("service delete = %d %s", rec.Code, rec.Body.String())
	}
	if keys, _ := config.KeyPool("search-" + id); len(keys) != 0 {
		t.Fatalf("key still stored: %v", keys)
	}
	settings, _, _ := config.ReadEditableUserSettings()
	if settings[searchProviderSetting] != id || !strings.Contains(settings["search.custom"], id) {
		t.Fatalf("settings = %#v, want the choice and service kept", settings)
	}
}
