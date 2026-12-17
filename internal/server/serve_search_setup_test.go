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
	"github.com/nemuio-o/createcode/internal/searxng"
)

func TestSearchSetupReportsTheServiceInUse(t *testing.T) {
	t.Setenv("CREATECODE_USER_CONFIG", filepath.Join(t.TempDir(), "config"))
	t.Setenv("CREATECODE_SEARCH_PROVIDER", "")
	t.Setenv("SEARXNG_URL", "")
	t.Setenv("PATH", t.TempDir())
	s := newTestServer(t, 2, time.Second)
	s.searxng = searxng.NewForPlatform(filepath.Join(filepath.Dir(config.UserConfigPath()), "searxng"), "unsupported/none")
	ts := httptest.NewServer(s.handler())
	defer ts.Close()
	get := func() (string, bool) {
		t.Helper()
		resp, err := http.Get(ts.URL + "/api/v1/search/setup")
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var out struct {
			Provider string
			Searxng  struct{ RuntimeReady bool }
		}
		if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
			t.Fatal(err)
		}
		return out.Provider, out.Searxng.RuntimeReady
	}
	if name, ready := get(); name != "" || ready {
		t.Fatalf("before setup: provider %q, runtime ready %v", name, ready)
	}
	resp, err := postIdem(t, ts.URL+"/api/v1/search/setup", "")
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("setup without Docker = %d, want 409", resp.StatusCode)
	}
	base := "http://127.0.0.1:8899"
	if err := saveSearxngURL(&base, ""); err != nil {
		t.Fatal(err)
	}
	if name, _ := get(); name != "searxng" {
		t.Fatalf("with a saved address: provider %q, want searxng", name)
	}
}

func TestClearingTheManagedAddressKeepsAnotherServer(t *testing.T) {
	t.Setenv("CREATECODE_USER_CONFIG", filepath.Join(t.TempDir(), "config"))
	own := "http://search.example"
	if err := saveSearxngURL(&own, ""); err != nil {
		t.Fatal(err)
	}
	if err := saveSearxngURL(nil, "http://127.0.0.1:8899"); err != nil {
		t.Fatal(err)
	}
	if stored, _, _ := config.ReadEditableUserSettings(); stored[searxngSetting] != own {
		t.Fatalf("saved address = %q, want it kept", stored[searxngSetting])
	}
	if err := saveSearxngURL(nil, own); err != nil {
		t.Fatal(err)
	}
	if stored, _, _ := config.ReadEditableUserSettings(); stored[searxngSetting] != "" {
		t.Fatalf("saved address = %q, want it cleared", stored[searxngSetting])
	}
}

func TestProviderWithAPublicModelListChecksTheKeyItself(t *testing.T) {
	t.Setenv("CREATECODE_USER_CONFIG", filepath.Join(t.TempDir(), "config"))
	t.Setenv("CREATECODE_SECRETS", filepath.Join(t.TempDir(), "secrets.json"))
	var asked string
	saved := http.DefaultClient
	t.Cleanup(func() { http.DefaultClient = saved })
	http.DefaultClient = &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		asked = r.URL.String()
		rec := httptest.NewRecorder()
		rec.WriteHeader(http.StatusUnauthorized)
		return rec.Result(), nil
	})}
	if _, err := config.ReplaceSecretKey("openrouter", "openrouter-test-key"); err != nil {
		t.Fatal(err)
	}
	s := newTestServer(t, 2, time.Second)
	rec := providerRequest(t, s, http.MethodPost, "openrouter/check", "", "read write", "127.0.0.1:1")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"providerStatus":401`) || asked != "https://openrouter.ai/api/v1/key" {
		t.Fatalf("check = %d %s (asked %q)", rec.Code, rec.Body.String(), asked)
	}
}

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }
