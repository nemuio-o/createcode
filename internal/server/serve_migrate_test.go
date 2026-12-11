package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/nemuio-o/createcode/internal/session"
)

func TestMigrationEndpoints(t *testing.T) {
	t.Setenv("CREATECODE_DB", filepath.Join(t.TempDir(), "db.sqlite"))
	s := newTestServer(t, 2, time.Second)
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	// Applied versions are reported (session steps 1..3 and run steps).
	resp, err := http.Get(ts.URL + "/api/v1/migrations")
	if err != nil {
		t.Fatal(err)
	}
	var out struct {
		Applied []int `json:"applied"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil || len(out.Applied) == 0 {
		t.Fatalf("applied = %v, err = %v", out.Applied, err)
	}
	resp.Body.Close()

	// Apply without confirm is refused.
	resp, err = postIdem(t, ts.URL+"/api/v1/migrate/apply", `{}`)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("no confirm = %d, want 400", resp.StatusCode)
	}

	// With confirm it backs up (verified) and applies.
	resp, err = postIdem(t, ts.URL+"/api/v1/migrate/apply", `{"confirm":true}`)
	if err != nil {
		t.Fatal(err)
	}
	var res struct {
		Applied bool   `json:"applied"`
		Backup  string `json:"backup"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&res); err != nil || !res.Applied || res.Backup == "" {
		t.Fatalf("apply = %+v, err = %v", res, err)
	}
	resp.Body.Close()
	if _, err := os.Stat(res.Backup); err != nil {
		t.Fatalf("backup missing: %v", err)
	}
	if err := session.VerifySQLite(res.Backup); err != nil {
		t.Fatalf("backup invalid: %v", err)
	}
}
