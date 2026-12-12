package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestSettingsExposeAndUpdateBehaviour(t *testing.T) {
	configPath := filepath.Join(t.TempDir(), "config")
	writeServeFile(t, configPath, "keep_awake = true\n")
	t.Setenv("CREATECODE_USER_CONFIG", configPath)
	s := newTestServer(t, 2, time.Second)
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	get := func() (map[string]any, string) {
		t.Helper()
		resp, err := http.Get(ts.URL + "/api/v1/settings")
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("GET status = %d", resp.StatusCode)
		}
		var out map[string]any
		if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
			t.Fatal(err)
		}
		return out, resp.Header.Get("ETag")
	}
	initial, etag := get()
	if initial["keepAwake"] != true {
		t.Fatalf("keepAwake = %v, want true", initial["keepAwake"])
	}
	if initial["editorCommand"] != "" {
		t.Fatalf("editorCommand = %v, want empty", initial["editorCommand"])
	}

	put := func(body, match string) (*http.Response, map[string]any) {
		t.Helper()
		req, _ := http.NewRequest(http.MethodPut, ts.URL+"/api/v1/settings", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("If-Match", match)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var out map[string]any
		_ = json.NewDecoder(resp.Body).Decode(&out)
		return resp, out
	}
	body := `{"keepAwake":false,"desktopControl":true,"desktopAllowedApps":["notepad"],"editorCommand":"code -g","handoverFiles":["HANDOFF.md","docs/NOTES.md"],"folderModes":{"/work/a":"build"},"searxngURL":"http://127.0.0.1:8080"}`
	resp, updated := put(body, etag)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("PUT status = %d", resp.StatusCode)
	}
	if updated["keepAwake"] != false || updated["editorCommand"] != "code -g" || updated["desktopControl"] != true {
		t.Fatalf("updated response = %+v", updated)
	}
	persisted, _ := get()
	if persisted["searxngURL"] != "http://127.0.0.1:8080" {
		t.Fatalf("persisted searxngURL = %v", persisted["searxngURL"])
	}
	files, _ := persisted["handoverFiles"].([]any)
	if len(files) != 2 {
		t.Fatalf("persisted handoverFiles = %v", persisted["handoverFiles"])
	}
}

func TestSettingsRejectInvalidBehaviour(t *testing.T) {
	configPath := filepath.Join(t.TempDir(), "config")
	writeServeFile(t, configPath, "")
	t.Setenv("CREATECODE_USER_CONFIG", configPath)
	s := newTestServer(t, 2, time.Second)
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	resp, err := http.Get(ts.URL + "/api/v1/settings")
	if err != nil {
		t.Fatal(err)
	}
	etag := resp.Header.Get("ETag")
	resp.Body.Close()

	put := func(body string) (int, string) {
		t.Helper()
		req, _ := http.NewRequest(http.MethodPut, ts.URL+"/api/v1/settings", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("If-Match", etag)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var problem map[string]any
		_ = json.NewDecoder(resp.Body).Decode(&problem)
		detail, _ := problem["detail"].(string)
		return resp.StatusCode, detail
	}
	if code, detail := put(`{"folderModes":{"/x":"nuke"}}`); code != http.StatusBadRequest || !strings.Contains(detail, "folderModes") {
		t.Fatalf("bad mode = %d %q, want 400 naming folderModes", code, detail)
	}
	if code, _ := put(`{"editorCommand":"code && rm -rf /"}`); code != http.StatusBadRequest {
		t.Fatalf("bad editor command = %d, want 400", code)
	}
	if code, _ := put(`{"handoverFiles":["../escape.md"]}`); code != http.StatusBadRequest {
		t.Fatalf("handover escape = %d, want 400", code)
	}
	if code, _ := put(`{"searxngURL":"ftp://example.com"}`); code != http.StatusBadRequest {
		t.Fatalf("bad searxng url = %d, want 400", code)
	}
}
