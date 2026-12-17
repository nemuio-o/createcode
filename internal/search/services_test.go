package search

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nemuio-o/createcode/internal/config"
)

func isolateSearchSecrets(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	configPath := filepath.Join(dir, "config")
	t.Setenv("CREATECODE_USER_CONFIG", configPath)
	t.Setenv("CREATECODE_SECRETS", filepath.Join(dir, "secrets.json"))
	for _, name := range []string{
		"CREATECODE_SEARCH_PROVIDER", "EXA_API_KEY", "TAVILY_API_KEY", "BRAVE_API_KEY", "SERPER_API_KEY", "SEARXNG_URL",
	} {
		t.Setenv(name, "")
	}
	return configPath
}

func TestServicesOrderAndNames(t *testing.T) {
	got := Services()
	want := []Service{
		{ID: "brave", KeyURL: "https://api-dashboard.search.brave.com/app/keys"},
		{ID: "tavily", KeyURL: "https://app.tavily.com/home"},
		{ID: "exa", KeyURL: "https://dashboard.exa.ai/api-keys"},
		{ID: "serper", KeyURL: "https://serper.dev/api-key"},
	}
	if len(got) != len(want) {
		t.Fatalf("Services() = %+v, want %d entries", got, len(want))
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("Services()[%d] = %+v, want %+v", i, got[i], want[i])
		}
		if got[i].KeyName() != "search-"+want[i].ID {
			t.Fatalf("KeyName() = %q", got[i].KeyName())
		}
	}
	if svc, ok := FindService(" BRAVE "); !ok || svc.ID != "brave" {
		t.Fatalf("FindService = %+v, %v", svc, ok)
	}
	if _, ok := FindService("searxng"); ok {
		t.Fatal("searxng must not be a keyed service")
	}
}

func TestFromEnvUsesSavedChoiceAndSavedKey(t *testing.T) {
	isolateSearchSecrets(t)
	if err := config.SetUserConfig("search.provider", "brave"); err != nil {
		t.Fatal(err)
	}
	if _, err := config.ReplaceSecretKey("search-brave", "saved-brave-key"); err != nil {
		t.Fatal(err)
	}
	p, err := FromEnv()
	if err != nil {
		t.Fatalf("FromEnv: %v", err)
	}
	brave, ok := p.(*braveProvider)
	if !ok || brave.apiKey != "saved-brave-key" || p.Name() != "brave" {
		t.Fatalf("FromEnv = %#v, want brave with saved key", p)
	}
	if got := ServiceKeySource("brave"); got != "saved" {
		t.Fatalf("ServiceKeySource = %q, want saved", got)
	}
}

func TestFromEnvEnvWinsOverSavedChoice(t *testing.T) {
	isolateSearchSecrets(t)
	if err := config.SetUserConfig("search.provider", "brave"); err != nil {
		t.Fatal(err)
	}
	if _, err := config.ReplaceSecretKey("search-brave", "saved-brave-key"); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CREATECODE_SEARCH_PROVIDER", "exa")
	t.Setenv("EXA_API_KEY", "env-exa-key")
	p, err := FromEnv()
	if err != nil {
		t.Fatalf("FromEnv: %v", err)
	}
	if p == nil || p.Name() != "exa" {
		t.Fatalf("FromEnv = %v, want exa from the environment", p)
	}
}

func TestFromEnvEnvKeyWinsOverSavedKey(t *testing.T) {
	isolateSearchSecrets(t)
	if err := config.SetUserConfig("search.provider", "serper"); err != nil {
		t.Fatal(err)
	}
	if _, err := config.ReplaceSecretKey("search-serper", "saved-key"); err != nil {
		t.Fatal(err)
	}
	t.Setenv("SERPER_API_KEY", "env-key")
	p, err := FromEnv()
	if err != nil {
		t.Fatalf("FromEnv: %v", err)
	}
	serper, ok := p.(*serperProvider)
	if !ok || serper.apiKey != "env-key" {
		t.Fatalf("FromEnv = %#v, want serper with env key", p)
	}
	if got := ServiceKeySource("serper"); got != "environment" {
		t.Fatalf("ServiceKeySource = %q, want environment", got)
	}
}

func TestProjectConfigCannotChooseSearchProvider(t *testing.T) {
	isolateSearchSecrets(t)
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, ".createcode"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".createcode", "config"), []byte("search.provider = brave\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Chdir(dir)
	if got := config.UserSearchProvider(); got != "" {
		t.Fatalf("UserSearchProvider = %q, want empty", got)
	}
	p, err := FromEnv()
	if err != nil || p != nil {
		t.Fatalf("FromEnv = %v, %v, want nil, nil", p, err)
	}
}

func TestFromEnvSavedChoiceMissingKey(t *testing.T) {
	isolateSearchSecrets(t)
	if err := config.SetUserConfig("search.provider", "tavily"); err != nil {
		t.Fatal(err)
	}
	_, err := FromEnv()
	if err == nil {
		t.Fatal("FromEnv = nil error, want missing key error")
	}
	if !strings.Contains(err.Error(), "Settings > Web search") || !strings.Contains(err.Error(), "tavily") {
		t.Fatalf("error = %q, want service and Settings > Web search", err)
	}
}

func TestFromEnvUnknownSavedChoice(t *testing.T) {
	isolateSearchSecrets(t)
	if err := config.SetUserConfig("search.provider", "duckduckgo"); err != nil {
		t.Fatal(err)
	}
	if _, err := FromEnv(); err == nil || !strings.Contains(err.Error(), "search.provider") {
		t.Fatalf("FromEnv error = %v, want search.provider named", err)
	}
}

func TestProviderStatusErrorIsTyped(t *testing.T) {
	isolateSearchSecrets(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
		_, _ = w.Write([]byte(`{"error":"limited"}`))
	}))
	defer srv.Close()

	p := &braveProvider{baseURL: srv.URL, apiKey: "SECRET-KEY"}
	_, err := p.Search(context.Background(), "q", 3)
	if err == nil {
		t.Fatal("Search = nil error, want HTTP 429")
	}
	var statusErr *HTTPError
	if !errors.As(err, &statusErr) || statusErr.Status != http.StatusTooManyRequests {
		t.Fatalf("error = %#v, want typed HTTPError 429", err)
	}
	if err.Error() != "brave search returned HTTP 429" {
		t.Fatalf("error text = %q", err.Error())
	}
	if strings.Contains(err.Error(), "SECRET-KEY") {
		t.Fatalf("error leaks key: %q", err)
	}
}

func TestServiceErrorsNeverContainKeys(t *testing.T) {
	isolateSearchSecrets(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte("body-marker"))
	}))
	defer srv.Close()

	for _, svc := range Services() {
		old := ServiceBaseURLs[svc.ID]
		ServiceBaseURLs[svc.ID] = srv.URL
		t.Cleanup(func() { ServiceBaseURLs[svc.ID] = old })
	}

	for _, svc := range Services() {
		const key = "SECRET-SERVICE-KEY"
		p, err := NewService(svc.ID, key)
		if err != nil {
			t.Fatalf("NewService(%s): %v", svc.ID, err)
		}
		_, err = p.Search(context.Background(), "q", 3)
		if err == nil {
			t.Fatalf("%s: Search = nil error", svc.ID)
		}
		if strings.Contains(err.Error(), key) || strings.Contains(err.Error(), "body-marker") {
			t.Fatalf("%s: error leaks key or body: %q", svc.ID, err)
		}
	}
	if _, err := NewService("brave", ""); err == nil || strings.Contains(err.Error(), "SECRET") {
		if err == nil {
			t.Fatal("NewService with empty key = nil error")
		}
	}
}
