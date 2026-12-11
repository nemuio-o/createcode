package update

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func manifestServer(t *testing.T, body string, delay time.Duration) (*httptest.Server, *int32) {
	t.Helper()
	var hits int32
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&hits, 1)
		if delay > 0 {
			time.Sleep(delay)
		}
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, body)
	}))
	t.Cleanup(ts.Close)
	return ts, &hits
}

func TestCheckNewer(t *testing.T) {
	ts, _ := manifestServer(t, `{"version":"0.1.0","url":"https://example.test/v0.1.0.zip","notes":"fixes","publishedAt":"2026-10-24T00:00:00Z","sha256":"abc"}`, 0)
	res, err := Check(context.Background(), Options{
		CurrentVersion: "0.0.3",
		URL:            ts.URL,
		CachePath:      filepath.Join(t.TempDir(), "cache.json"),
	})
	if err != nil {
		t.Fatal(err)
	}
	if !res.Configured || !res.UpdateAvailable || res.Cached || res.Incomparable {
		t.Fatalf("result = %+v", res)
	}
	if res.Latest != "0.1.0" || res.Manifest == nil || res.Manifest.Sha256 != "abc" {
		t.Fatalf("result = %+v", res)
	}
}

func TestCheckSameAndOlder(t *testing.T) {
	for _, version := range []string{"0.0.3", "0.0.2"} {
		t.Run(version, func(t *testing.T) {
			ts, _ := manifestServer(t, `{"version":"`+version+`"}`, 0)
			res, err := Check(context.Background(), Options{
				CurrentVersion: "0.0.3",
				URL:            ts.URL,
				CachePath:      filepath.Join(t.TempDir(), "cache.json"),
			})
			if err != nil {
				t.Fatal(err)
			}
			if res.UpdateAvailable {
				t.Fatalf("version %s reported as available: %+v", version, res)
			}
		})
	}
}

func TestCheckInvalidJSON(t *testing.T) {
	ts, _ := manifestServer(t, `not json`, 0)
	_, err := Check(context.Background(), Options{
		CurrentVersion: "0.0.3",
		URL:            ts.URL,
		CachePath:      filepath.Join(t.TempDir(), "cache.json"),
	})
	if err == nil {
		t.Fatal("expected an error")
	}
}

func TestCheckNon200(t *testing.T) {
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "boom", http.StatusInternalServerError)
	}))
	defer ts.Close()
	_, err := Check(context.Background(), Options{
		CurrentVersion: "0.0.3",
		URL:            ts.URL,
		CachePath:      filepath.Join(t.TempDir(), "cache.json"),
	})
	if err == nil {
		t.Fatal("expected an error")
	}
}

func TestCheckEmptyVersion(t *testing.T) {
	ts, _ := manifestServer(t, `{"version":"  "}`, 0)
	_, err := Check(context.Background(), Options{
		CurrentVersion: "0.0.3",
		URL:            ts.URL,
		CachePath:      filepath.Join(t.TempDir(), "cache.json"),
	})
	if err == nil {
		t.Fatal("expected an error")
	}
}

func TestCheckRedirect(t *testing.T) {
	target, _ := manifestServer(t, `{"version":"0.1.0"}`, 0)
	redirect := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, target.URL, http.StatusFound)
	}))
	defer redirect.Close()
	res, err := Check(context.Background(), Options{
		CurrentVersion: "0.0.3",
		URL:            redirect.URL,
		CachePath:      filepath.Join(t.TempDir(), "cache.json"),
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.Latest != "0.1.0" {
		t.Fatalf("result = %+v", res)
	}
}

func TestCheckMalformedCache(t *testing.T) {
	ts, _ := manifestServer(t, `{"version":"0.1.0"}`, 0)
	cachePath := filepath.Join(t.TempDir(), "cache.json")
	if err := os.WriteFile(cachePath, []byte("{not json"), 0o600); err != nil {
		t.Fatal(err)
	}
	res, err := Check(context.Background(), Options{
		CurrentVersion: "0.0.3",
		URL:            ts.URL,
		CachePath:      cachePath,
	})
	if err != nil {
		t.Fatal(err)
	}
	if res.Cached || res.Latest != "0.1.0" {
		t.Fatalf("result = %+v", res)
	}
}

func TestCheckTimeout(t *testing.T) {
	ts, _ := manifestServer(t, `{"version":"0.1.0"}`, 200*time.Millisecond)
	_, err := Check(context.Background(), Options{
		CurrentVersion: "0.0.3",
		URL:            ts.URL,
		CachePath:      filepath.Join(t.TempDir(), "cache.json"),
		Timeout:        20 * time.Millisecond,
	})
	if err == nil {
		t.Fatal("expected a timeout error")
	}
}

func TestCheckUnconfigured(t *testing.T) {
	t.Setenv(envURL, "")
	res, err := Check(context.Background(), Options{CurrentVersion: "0.0.3"})
	if err != nil {
		t.Fatal(err)
	}
	if res.Configured {
		t.Fatalf("result = %+v", res)
	}
	if res.Current != "0.0.3" {
		t.Fatalf("current = %q", res.Current)
	}
}

func TestCheckCacheHit(t *testing.T) {
	ts, hits := manifestServer(t, `{"version":"0.1.0"}`, 0)
	opts := Options{
		CurrentVersion: "0.0.3",
		URL:            ts.URL,
		CachePath:      filepath.Join(t.TempDir(), "cache.json"),
	}
	if _, err := Check(context.Background(), opts); err != nil {
		t.Fatal(err)
	}
	ts.Close()
	res, err := Check(context.Background(), opts)
	if err != nil {
		t.Fatal(err)
	}
	if !res.Cached || !res.UpdateAvailable || res.Latest != "0.1.0" {
		t.Fatalf("result = %+v", res)
	}
	if got := atomic.LoadInt32(hits); got != 1 {
		t.Fatalf("hits = %d, want 1", got)
	}
}

func TestCheckCacheKeyedByURL(t *testing.T) {
	first, _ := manifestServer(t, `{"version":"0.1.0"}`, 0)
	cachePath := filepath.Join(t.TempDir(), "cache.json")
	if _, err := Check(context.Background(), Options{CurrentVersion: "0.0.3", URL: first.URL, CachePath: cachePath}); err != nil {
		t.Fatal(err)
	}
	second, _ := manifestServer(t, `{"version":"0.2.0"}`, 0)
	res, err := Check(context.Background(), Options{CurrentVersion: "0.0.3", URL: second.URL, CachePath: cachePath})
	if err != nil {
		t.Fatal(err)
	}
	if res.Cached || res.Latest != "0.2.0" {
		t.Fatalf("result = %+v", res)
	}
}

func TestCheckStaleCacheOffline(t *testing.T) {
	ts, _ := manifestServer(t, `{"version":"0.1.0"}`, 0)
	cachePath := filepath.Join(t.TempDir(), "cache.json")
	base := time.Date(2026, 10, 24, 0, 0, 0, 0, time.UTC)
	opts := Options{
		CurrentVersion: "0.0.3",
		URL:            ts.URL,
		CachePath:      cachePath,
		TTL:            time.Hour,
		Now:            func() time.Time { return base },
	}
	if _, err := Check(context.Background(), opts); err != nil {
		t.Fatal(err)
	}
	ts.Close()
	opts.Now = func() time.Time { return base.Add(2 * time.Hour) }
	res, err := Check(context.Background(), opts)
	if err != nil {
		t.Fatal(err)
	}
	if !res.Cached || res.Latest != "0.1.0" {
		t.Fatalf("result = %+v", res)
	}
}

func TestCheckCachePathDefault(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	ts, _ := manifestServer(t, `{"version":"0.1.0"}`, 0)
	if _, err := Check(context.Background(), Options{CurrentVersion: "0.0.3", URL: ts.URL}); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(home, ".createcode", "update-cache.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), `"version":"0.1.0"`) {
		t.Fatalf("cache = %s", data)
	}
}

func TestCheckManifestTooLarge(t *testing.T) {
	ts, _ := manifestServer(t, strings.Repeat("x", maxManifestBytes+1), 0)
	_, err := Check(context.Background(), Options{
		CurrentVersion: "0.0.3",
		URL:            ts.URL,
		CachePath:      filepath.Join(t.TempDir(), "cache.json"),
	})
	if err == nil {
		t.Fatal("expected an error")
	}
}

func TestCompare(t *testing.T) {
	cases := []struct {
		a, b string
		want int
		ok   bool
	}{
		{"1.2.3", "1.2.3", 0, true},
		{"v1.2.3", "1.2.3", 0, true},
		{"1.2.4", "1.2.3", 1, true},
		{"1.2.3", "1.3.0", -1, true},
		{"2.0.0", "1.99.99", 1, true},
		{"1.2.3", "1.2.3-rc1", 1, true},
		{"1.2.3-rc1", "1.2.3-rc2", -1, true},
		{"1.2.3-rc2", "1.2.3-beta", 1, true},
		{"1.2.3-alpha.1", "1.2.3-alpha", 1, true},
		{"1.2.3+build", "1.2.3", 0, true},
		{"dev", "1.2.3", 0, false},
		{"0.0.0-test", "0.0.0-test", 0, false},
		{"1.2", "1.2.0", 0, false},
		{"1.2.x", "1.2.3", 0, false},
	}
	for _, c := range cases {
		got, err := Compare(c.a, c.b)
		if c.ok {
			if err != nil || got != c.want {
				t.Fatalf("Compare(%q, %q) = %d, %v; want %d", c.a, c.b, got, err, c.want)
			}
			continue
		}
		if !errors.Is(err, ErrIncomparable) {
			t.Fatalf("Compare(%q, %q) error = %v; want ErrIncomparable", c.a, c.b, err)
		}
	}
}

func TestIsNewer(t *testing.T) {
	for _, c := range []struct {
		current, candidate string
		want               bool
	}{
		{"0.0.3", "0.1.0", true},
		{"0.0.3", "0.0.3", false},
		{"0.0.3", "0.0.2", false},
		{"0.1.0-rc1", "0.1.0", true},
	} {
		got, err := IsNewer(c.current, c.candidate)
		if err != nil || got != c.want {
			t.Fatalf("IsNewer(%q, %q) = %t, %v; want %t", c.current, c.candidate, got, err, c.want)
		}
	}
	if _, err := IsNewer("dev", "1.0.0"); !errors.Is(err, ErrIncomparable) {
		t.Fatalf("dev comparison error = %v", err)
	}
}
