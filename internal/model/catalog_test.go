package model

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestCatalogResolveByIDAndName(t *testing.T) {
	if m, ok := Resolve("deepseek/deepseek-v4.1-flash"); !ok || m.Name != "V4.1 Flash" {
		t.Fatalf("resolve by id failed: %+v %v", m, ok)
	}
	if m, ok := Resolve("V4.1 Flash"); !ok || m.ID != "deepseek/deepseek-v4.1-flash" {
		t.Fatalf("resolve by name failed: %+v %v", m, ok)
	}
	if m, ok := Resolve("glm-5.3"); !ok || m.ID != "zai-org/GLM-5.3" {
		t.Fatalf("resolve case-insensitive failed: %+v %v", m, ok)
	}
	// Vendor-prefixed and loose forms resolve too.
	if m, ok := Resolve("Qwen 3.8 Max"); !ok || m.ID != "Qwen/Qwen3.8-Max" {
		t.Fatalf("resolve 'Qwen 3.8 Max' failed: %+v %v", m, ok)
	}
	if m, ok := Resolve("Kimi K3"); !ok || m.ID != "moonshotai/Kimi-K3" {
		t.Fatalf("resolve 'Kimi K3' failed: %+v %v", m, ok)
	}
	if _, ok := Resolve("nonexistent-model"); ok {
		t.Fatal("unexpected resolve for unknown model")
	}
}

func TestCatalogCoversRequestedModels(t *testing.T) {
	// A representative sample from every requested group.
	want := []string{
		"deepseek/deepseek-v4-flash-vision-exp",
		"Qwen/Qwen3.8-Max-0902",
		"zai-org/GLM-5",
		"gpt-6-luna",
		"xai/grok-4.5",
		"moonshotai/Kimi-K3",
		"MiniMaxAI/MiniMax-M3",
		"xiaomi/mimo-v2.6-pro",
		"tencent/hy4-preview",
		"stepfun/Step-5-Preview",
		"mistral/mistral-large-4",
		"meituan/LongCat-2.0",
		"nvidia/nemotron-3-ultra-550b-a55b",
		"thinkingmachines/inkling-small",
		"meta/muse-spark-1.3-contributor",
		"stealth/glyph-cluster:free",
		"poolside/laguna-s-2.1-free",
	}
	for _, id := range want {
		if _, ok := Resolve(id); !ok {
			t.Errorf("catalog missing %s", id)
		}
	}
	// Vision flag present where the name implies it.
	if m, _ := Resolve("V4 Flash Vision"); !m.Vision {
		t.Error("V4 Flash Vision should be flagged as vision")
	}
	// Free-tier models are a separate group.
	if m, _ := Resolve("Glyph Cluster"); !m.Free || m.Group != "free" {
		t.Errorf("free model metadata wrong: %+v", m)
	}
}

func TestEntriesStatus(t *testing.T) {
	// No live set => not tested.
	for _, e := range Entries(nil) {
		if e.Status != StatusNotTested {
			t.Fatalf("nil live should be not-tested, got %s", e.Status)
		}
	}
	// Live set present: verified if listed, unavailable otherwise.
	live := map[string]bool{"deepseek/deepseek-v4.1-flash": true}
	for _, e := range Entries(live) {
		if e.ID == "deepseek/deepseek-v4.1-flash" && e.Status != StatusVerified {
			t.Fatalf("expected verified, got %s", e.Status)
		}
		if e.ID == "gpt-6-luna" && e.Status != StatusUnavailable {
			t.Fatalf("expected unavailable, got %s", e.Status)
		}
	}
}

func TestFetchIDs(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/models" {
			t.Errorf("path = %s", r.URL.Path)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"data": []map[string]string{{"id": "a"}, {"id": "b"}},
		})
	}))
	defer srv.Close()
	ids, err := FetchIDs(context.Background(), srv.URL, "k")
	if err != nil || len(ids) != 2 {
		t.Fatalf("ids = %v, err = %v", ids, err)
	}
}

func TestFetchIDsErrorOnNon2xx(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
	}))
	defer srv.Close()
	if _, err := FetchIDs(context.Background(), srv.URL, "k"); err == nil {
		t.Fatal("expected an error for a 401 models response")
	}
}

func TestFetchIDsForAnthropicUsesNativeModelListAuthentication(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/models" || r.Header.Get("x-api-key") != "test-key" || r.Header.Get("anthropic-version") == "" {
			t.Errorf("unexpected Anthropic request: path=%q auth=%q", r.URL.Path, r.Header.Get("x-api-key"))
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"data": []map[string]string{{"id": "claude-sonnet-5"}}})
	}))
	defer srv.Close()
	ids, err := FetchIDsForModel(context.Background(), srv.URL, "test-key", "claude-sonnet-5")
	if err != nil || len(ids) != 1 || ids[0] != "claude-sonnet-5" {
		t.Fatalf("ids=%v err=%v", ids, err)
	}
}

func TestFetchIDsForGeminiUsesNativeModelListAndOnlyGenerationModels(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1beta/models" || r.Header.Get("x-goog-api-key") != "test-key" || r.URL.RawQuery != "" {
			t.Errorf("unexpected Gemini request: path=%q header=%q query=%q", r.URL.Path, r.Header.Get("x-goog-api-key"), r.URL.RawQuery)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"models": []map[string]any{
			{"name": "models/gemini-3.8-flash", "supportedGenerationMethods": []string{"generateContent"}},
			{"name": "models/text-embedding-004", "supportedGenerationMethods": []string{"embedContent"}},
		}})
	}))
	defer srv.Close()
	ids, err := FetchIDsForModel(context.Background(), srv.URL, "test-key", "gemini-3.8-flash")
	if err != nil || len(ids) != 1 || ids[0] != "gemini-3.8-flash" {
		t.Fatalf("ids=%v err=%v", ids, err)
	}
}

func TestEntriesNotesDistinguishAvailabilityFromToolCall(t *testing.T) {
	live := map[string]bool{"deepseek/deepseek-v4.1-flash": true}
	for _, e := range Entries(live) {
		if e.Status == StatusVerified {
			if e.Note == "" || !strings.Contains(e.Note, "availability only") || !strings.Contains(e.Note, "tool-call not verified") {
				t.Fatalf("verified note must state availability-only: %q", e.Note)
			}
		}
	}
	for _, e := range Entries(nil) {
		if e.Status != StatusNotTested || !strings.Contains(e.Note, "tool-call not verified") {
			t.Fatalf("not-tested note must state tool-call not verified: %q", e.Note)
		}
	}
}
