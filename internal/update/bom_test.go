package update

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestCheckManifestWithBOM(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(append([]byte{0xef, 0xbb, 0xbf}, []byte(`{"version":"0.1.0"}`)...))
	}))
	defer ts.Close()
	res, err := Check(context.Background(), Options{
		CurrentVersion: "0.0.3",
		URL:            ts.URL,
		CachePath:      filepath.Join(t.TempDir(), "cache.json"),
		NoCache:        true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if !res.UpdateAvailable || res.Latest != "0.1.0" {
		t.Fatalf("result = %+v", res)
	}
}

func TestCheckManifestBOMFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "manifest.json")
	if err := os.WriteFile(path, append([]byte{0xef, 0xbb, 0xbf}, []byte(`{"version":"0.1.0"}`)...), 0o644); err != nil {
		t.Fatal(err)
	}
	ts := serveFile(t, path)
	res, err := Check(context.Background(), Options{
		CurrentVersion: "0.0.3",
		URL:            ts.URL,
		CachePath:      filepath.Join(t.TempDir(), "cache.json"),
		NoCache:        true,
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.Latest != "0.1.0" {
		t.Fatalf("result = %+v", res)
	}
}
