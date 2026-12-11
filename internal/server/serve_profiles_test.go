package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestProfilesEndpoint(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	dir := t.TempDir()
	cc := filepath.Join(dir, ".createcode")
	if err := os.MkdirAll(cc, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(cc, "config"), []byte("profile.work.model = gpt\nprofile.home.model = gpt\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	resp, err := http.Get(ts.URL + "/api/v1/profiles?cwd=" + dir)
	if err != nil {
		t.Fatal(err)
	}
	var page struct {
		Items []string `json:"items"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&page); err != nil || len(page.Items) != 2 || page.Items[0] != "home" || page.Items[1] != "work" {
		t.Fatalf("profiles = %+v, err = %v", page.Items, err)
	}
	resp.Body.Close()
}
