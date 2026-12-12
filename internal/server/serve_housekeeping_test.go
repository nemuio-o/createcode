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

func TestHousekeepingEndpoint(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	s.token = "root-token"
	s.retentionBase = filepath.Join(t.TempDir(), ".createcode")
	if err := s.st.SeedAPIToken(context.Background(), "reader", "read", hashToken("read-token")); err != nil {
		t.Fatal(err)
	}
	if err := s.st.SeedAPIToken(context.Background(), "writer", "read write", hashToken("write-token")); err != nil {
		t.Fatal(err)
	}
	share := filepath.Join(s.retentionBase, "shares", "expired.json")
	writeHousekeepJSON(t, share, map[string]any{
		"expires_at": time.Now().Add(-time.Hour).UnixMilli(),
	})
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	request := func(method, path, token string, body string) *http.Response {
		var reader *strings.Reader
		if body == "" {
			reader = strings.NewReader("")
		} else {
			reader = strings.NewReader(body)
		}
		req, err := http.NewRequest(method, ts.URL+path, reader)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer "+token)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		return resp
	}

	resp := request(http.MethodPost, "/api/v1/housekeeping", "read-token", "")
	if resp.StatusCode != http.StatusForbidden {
		t.Fatalf("read token POST = %d, want 403", resp.StatusCode)
	}
	resp.Body.Close()

	resp = request(http.MethodPost, "/api/v1/housekeeping?dryRun=1", "write-token", "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("dry-run POST = %d", resp.StatusCode)
	}
	var dry struct {
		DryRun  bool `json:"dryRun"`
		Reports []struct {
			Target  string `json:"target"`
			Entries []struct {
				Path    string `json:"path"`
				Removed bool   `json:"removed"`
			} `json:"entries"`
			Deleted int `json:"deleted"`
		} `json:"reports"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&dry); err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if !dry.DryRun {
		t.Fatal("dryRun = false")
	}
	if _, err := os.Stat(share); err != nil {
		t.Fatalf("dry-run deleted the share: %v", err)
	}

	resp = request(http.MethodPost, "/api/v1/housekeeping", "write-token", `{"dryRun":false}`)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("POST = %d", resp.StatusCode)
	}
	var out struct {
		Deleted int `json:"deleted"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if out.Deleted != 1 {
		t.Fatalf("deleted = %d, want 1", out.Deleted)
	}
	if _, err := os.Stat(share); !os.IsNotExist(err) {
		t.Fatalf("share should be deleted, stat err = %v", err)
	}

	resp = request(http.MethodGet, "/api/v1/housekeeping", "write-token", "")
	if resp.StatusCode != http.StatusMethodNotAllowed {
		t.Fatalf("GET = %d, want 405", resp.StatusCode)
	}
	resp.Body.Close()
}
