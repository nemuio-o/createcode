package model

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func isolateModelEnv(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	configPath := filepath.Join(dir, "config")
	t.Setenv("CREATECODE_USER_CONFIG", configPath)
	t.Setenv("CREATECODE_SECRETS", filepath.Join(dir, "secrets.json"))
	return configPath
}

func TestFetchModelsParsesOpenAIStyleLeniently(t *testing.T) {
	isolateModelEnv(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/models" {
			t.Errorf("path = %q", r.URL.Path)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{
			"data": []any{
				map[string]any{
					"id": "m1", "name": "Model One", "context_length": "bogus", "context_window": 32000,
					"architecture": map[string]any{"input_modalities": []string{"text", "image"}},
					"pricing":      map[string]any{"prompt": "0", "completion": "0"},
				},
				map[string]any{
					"id": "m2:free", "modalities": map[string]any{"input": []string{"text"}},
					"capabilities": map[string]any{"vision": false},
					"metadata":     map[string]any{"context_length": 64000, "tags": []string{"chat"}},
				},
				map[string]any{
					"id": "m3", "metadata": map[string]any{"tags": []string{"vlm"}},
					"architecture": "not-an-object",
				},
				map[string]any{"id": "embed", "type": "embedding"},
				map[string]any{"id": "vision-by-tags", "tags": []string{"Vision"}},
			},
		})
	}))
	defer srv.Close()
	models, err := FetchModels(context.Background(), srv.URL, "k", "")
	if err != nil {
		t.Fatal(err)
	}
	if len(models) != 4 {
		t.Fatalf("models = %+v, want 4", models)
	}
	byID := map[string]Listed{}
	for _, m := range models {
		byID[m.ID] = m
	}
	m1 := byID["m1"]
	if m1.Name != "Model One" || m1.ContextWindow != 32000 || !m1.Vision || !m1.VisionKnown || !m1.Free {
		t.Fatalf("m1 = %+v", m1)
	}
	m2 := byID["m2:free"]
	if m2.ContextWindow != 64000 || m2.Vision || !m2.VisionKnown || !m2.Free || m2.Name != "m2:free" {
		t.Fatalf("m2 = %+v", m2)
	}
	m3 := byID["m3"]
	if !m3.Vision || !m3.VisionKnown {
		t.Fatalf("m3 = %+v", m3)
	}
	if _, ok := byID["embed"]; ok {
		t.Fatal("non-chat model type was not skipped")
	}
	if !byID["vision-by-tags"].Vision || !byID["vision-by-tags"].VisionKnown {
		t.Fatalf("vision-by-tags = %+v", byID["vision-by-tags"])
	}
}

func TestFetchModelsAcceptsTopLevelArrayAndMetadataContext(t *testing.T) {
	isolateModelEnv(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`[{"id":"a","max_model_len":8192},{"id":"b","max_context_length":4096}]`))
	}))
	defer srv.Close()
	models, err := FetchModels(context.Background(), srv.URL, "k", "")
	if err != nil {
		t.Fatal(err)
	}
	if len(models) != 2 || models[0].ContextWindow != 8192 || models[1].ContextWindow != 4096 {
		t.Fatalf("models = %+v", models)
	}
}

func TestFetchModelsAnthropicFacts(t *testing.T) {
	isolateModelEnv(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/models" || r.Header.Get("x-api-key") != "k" || r.Header.Get("anthropic-version") == "" {
			t.Errorf("unexpected request path=%q headers=%v", r.URL.Path, r.Header)
		}
		_, _ = w.Write([]byte(`{"data":[{"id":"claude-x","display_name":"Claude X","max_input_tokens":200000}]}`))
	}))
	defer srv.Close()
	models, err := FetchModels(context.Background(), srv.URL, "k", "claude-x")
	if err != nil {
		t.Fatal(err)
	}
	if len(models) != 1 {
		t.Fatalf("models = %+v", models)
	}
	got := models[0]
	if got.ID != "claude-x" || got.Name != "Claude X" || got.ContextWindow != 200000 || !got.Vision || !got.VisionKnown {
		t.Fatalf("model = %+v", got)
	}
}

func TestFetchModelsGeminiFacts(t *testing.T) {
	isolateModelEnv(t)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1beta/models" || r.Header.Get("x-goog-api-key") != "k" {
			t.Errorf("unexpected request path=%q", r.URL.Path)
		}
		_, _ = w.Write([]byte(`{"models":[{"name":"models/gemini-x","displayName":"Gemini X","inputTokenLimit":1048576,"supportedGenerationMethods":["generateContent"]},{"name":"models/embed","supportedGenerationMethods":["embedContent"]}]}`))
	}))
	defer srv.Close()
	models, err := FetchModels(context.Background(), srv.URL, "k", "gemini-x")
	if err != nil {
		t.Fatal(err)
	}
	if len(models) != 1 {
		t.Fatalf("models = %+v", models)
	}
	got := models[0]
	if got.ID != "gemini-x" || got.Name != "Gemini X" || got.ContextWindow != 1048576 || !got.Vision || !got.VisionKnown {
		t.Fatalf("model = %+v", got)
	}
}

func TestModelListCacheFactsAndCorruption(t *testing.T) {
	configPath := isolateModelEnv(t)
	models := []Listed{{ID: "foo-model", Name: "Foo", ContextWindow: 55555, Vision: true, VisionKnown: true}}
	if err := SaveList("custom-a", models); err != nil {
		t.Fatal(err)
	}
	listPath := filepath.Join(filepath.Dir(configPath), "model-lists.json")
	raw, err := os.ReadFile(listPath)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "http") || strings.Contains(string(raw), "key") {
		t.Fatalf("cache contains forbidden data: %s", raw)
	}
	got, at, ok := List("custom-a")
	if !ok || len(got) != 1 || got[0].ID != "foo-model" || at.IsZero() {
		t.Fatalf("List = %+v, %v, %v", got, at, ok)
	}
	if !SupportsVision("custom-a::foo-model") || SupportsVision("custom-a::foo-model-x") {
		t.Fatal("learned vision lookup failed")
	}
	if ContextWindow("custom-a::foo-model") != 55555 {
		t.Fatalf("learned context = %d", ContextWindow("custom-a::foo-model"))
	}
	if _, ok := Resolve("custom-a::foo-model"); ok {
		t.Fatal("Resolve accepted a provider ref")
	}
	if ResolveID("custom-a::foo-model") != "custom-a::foo-model" {
		t.Fatal("ResolveID changed a provider ref")
	}
	if err := DropList("custom-a"); err != nil {
		t.Fatal(err)
	}
	if _, _, ok := List("custom-a"); ok {
		t.Fatal("List still found dropped provider")
	}
	if SupportsVision("foo-model") {
		t.Fatal("dropped vision fact still applied")
	}
	if ContextWindow("custom-a::foo-model") != DefaultContextWindow {
		t.Fatalf("dropped context did not fall back to guess: %d", ContextWindow("custom-a::foo-model"))
	}
	if err := os.WriteFile(listPath, []byte("{broken"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got, _, ok := List("custom-a"); ok || len(got) != 0 {
		t.Fatalf("corrupt cache returned %+v, %v", got, ok)
	}
	if err := SaveList("custom-b", models); err != nil {
		t.Fatal(err)
	}
	if got, _, ok := List("custom-b"); !ok || len(got) != 1 {
		t.Fatalf("save after corruption = %+v, %v", got, ok)
	}
}

func TestResolveIDKeepsAnotherProvidersOwnNames(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config")
	t.Setenv("CREATECODE_USER_CONFIG", path)
	t.Setenv("CREATECODE_BASE_URL", "")
	entry := catalog[0]
	if got := ResolveID(entry.Name); got != entry.ID {
		t.Fatalf("with the default provider ResolveID(%q) = %q, want %q", entry.Name, got, entry.ID)
	}
	if err := os.WriteFile(path, []byte("base_url = https://api.z.ai/api/paas/v4\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if got := ResolveID(entry.Name); got != entry.Name {
		t.Fatalf("with another provider ResolveID(%q) = %q, want it unchanged", entry.Name, got)
	}
}

func TestImagesAreRefusedOnlyForModelsKnownNotToReadThem(t *testing.T) {
	t.Setenv("CREATECODE_USER_CONFIG", filepath.Join(t.TempDir(), "config"))
	if err := SaveList("mine", []Listed{{ID: "sees", Vision: true, VisionKnown: true}, {ID: "blind", VisionKnown: true}, {ID: "silent"}}); err != nil {
		t.Fatal(err)
	}
	for id, want := range map[string]bool{"mine::sees": false, "mine::blind": true, "mine::silent": false, "never-listed": false} {
		if got := RejectsImages(id); got != want {
			t.Errorf("RejectsImages(%q) = %v, want %v", id, got, want)
		}
	}
}
