package server

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nemuio-o/createcode/internal/keymap"
)

func TestKeymapAPI(t *testing.T) {
	userPath := filepath.Join(t.TempDir(), "keymap.json")
	t.Setenv("CREATECODE_KEYMAP", userPath)
	s := newTestServer(t, 2, time.Second)
	ts := httptest.NewServer(s.handler())
	defer ts.Close()
	root := t.TempDir()
	endpoint := ts.URL + "/api/v1/keymap?cwd=" + url.QueryEscape(root)

	resp, err := http.Get(endpoint)
	if err != nil {
		t.Fatal(err)
	}
	var initial struct {
		Version  int              `json:"version"`
		Bindings []keymap.Binding `json:"bindings"`
		Defaults []keymap.Binding `json:"defaults"`
		Paths    keymap.Paths     `json:"paths"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&initial); err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET status = %d", resp.StatusCode)
	}
	if initial.Version != 1 || len(initial.Bindings) != 10 || len(initial.Defaults) != 10 {
		t.Fatalf("GET body = %+v", initial)
	}
	if initial.Paths.User != userPath {
		t.Fatalf("user path = %q, want %q", initial.Paths.User, userPath)
	}

	cfg := keymap.DefaultConfig()
	for i := range cfg.Bindings {
		if cfg.Bindings[i].ID == "palette.open" {
			cfg.Bindings[i].Key = "Alt+P"
		}
	}
	put := func(body any) (*http.Response, map[string]any) {
		t.Helper()
		raw, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		req, err := http.NewRequest(http.MethodPut, endpoint, bytes.NewReader(raw))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/json")
		r, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer r.Body.Close()
		problem := map[string]any{}
		if r.StatusCode >= 400 {
			if err := json.NewDecoder(r.Body).Decode(&problem); err != nil {
				t.Fatal(err)
			}
		}
		return r, problem
	}

	r, _ := put(cfg)
	r.Body.Close()
	if r.StatusCode != http.StatusOK {
		t.Fatalf("PUT status = %d", r.StatusCode)
	}
	saved, err := keymap.Load(userPath)
	if err != nil {
		t.Fatal(err)
	}
	if len(saved.Bindings) != len(cfg.Bindings) || saved.Bindings[0].Key != "alt+p" {
		t.Fatalf("saved keymap = %+v", saved)
	}

	r, problem := put(map[string]any{
		"version": 1,
		"bindings": []map[string]any{
			{"id": "bad", "key": "ctrl+y", "command": "nope"},
		},
	})
	if r.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("unknown command status = %d", r.StatusCode)
	}
	if problem["title"] != "invalid keymap" {
		t.Fatalf("unknown command problem = %+v", problem)
	}

	r, problem = put(map[string]any{
		"version": 1,
		"bindings": []map[string]any{
			{"id": "a", "key": "ctrl+y", "command": "settings.open"},
			{"id": "b", "key": "Ctrl+Y", "command": "session.new"},
		},
	})
	if r.StatusCode != http.StatusConflict {
		t.Fatalf("duplicate status = %d", r.StatusCode)
	}
	if problem["status"] != float64(http.StatusConflict) {
		t.Fatalf("duplicate problem = %+v", problem)
	}

	r, _ = put(map[string]any{"version": 1, "bindings": "nope"})
	if r.StatusCode != http.StatusBadRequest {
		t.Fatalf("malformed status = %d", r.StatusCode)
	}
}

func TestCommandsEndpointIncludesCatalog(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	ts := httptest.NewServer(s.handler())
	defer ts.Close()
	root := t.TempDir()

	resp, err := http.Get(ts.URL + "/api/v1/commands?cwd=" + url.QueryEscape(root))
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var body struct {
		Items   []map[string]any `json:"items"`
		Catalog []struct {
			ID       string `json:"id"`
			Title    string `json:"title"`
			Category string `json:"category"`
		} `json:"catalog"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatal(err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d", resp.StatusCode)
	}
	if len(body.Catalog) != len(keymap.Catalog()) {
		t.Fatalf("catalog = %d, want %d", len(body.Catalog), len(keymap.Catalog()))
	}
	found := false
	for _, command := range body.Catalog {
		if command.ID == "palette.open" && command.Title != "" && command.Category == "palette" {
			found = true
		}
	}
	if !found {
		t.Fatalf("palette.open missing from catalog: %+v", body.Catalog)
	}
	if body.Items == nil {
		t.Fatal("slash command items should still be present")
	}
}

func TestKeymapAPISavesAtomically(t *testing.T) {
	dir := t.TempDir()
	userPath := filepath.Join(dir, "nested", "keymap.json")
	t.Setenv("CREATECODE_KEYMAP", userPath)
	s := newTestServer(t, 2, time.Second)
	rec := httptest.NewRecorder()
	cfg := keymap.DefaultConfig()
	cfg.Bindings[0].Key = "ctrl+shift+k"
	raw, _ := json.Marshal(cfg)
	req := httptest.NewRequest(http.MethodPut, "/api/v1/keymap?cwd="+url.QueryEscape(t.TempDir()), bytes.NewReader(raw))
	s.handleKeymap(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d body=%s", rec.Code, rec.Body.String())
	}
	if _, err := os.Stat(userPath); err != nil {
		t.Fatal(err)
	}
	leftovers, err := filepath.Glob(filepath.Join(filepath.Dir(userPath), ".keymap-*.tmp"))
	if err != nil {
		t.Fatal(err)
	}
	if len(leftovers) != 0 {
		t.Fatalf("temp files left behind: %v", leftovers)
	}
	if strings.Contains(rec.Body.String(), "\r\n") {
		t.Fatal("response contains CRLF")
	}
}
