package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func postSearchCheck(t *testing.T, ts *httptest.Server, body string) searchCheckResult {
	t.Helper()
	resp, err := postIdem(t, ts.URL+"/api/v1/search/check", body)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	var out searchCheckResult
	if err := json.NewDecoder(resp.Body).Decode(&out); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestSearchCheckSuccess(t *testing.T) {
	sx := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/search" {
			t.Errorf("path = %q, want /search", r.URL.Path)
		}
		if r.URL.Query().Get("q") != "createcode" || r.URL.Query().Get("format") != "json" {
			t.Errorf("query = %q", r.URL.RawQuery)
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"results":[{"title":"A","url":"https://a.example/"},{"title":"B","url":"https://b.example/"}]}`))
	}))
	defer sx.Close()

	s := newTestServer(t, 1, time.Second)
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	out := postSearchCheck(t, ts, `{"url":"`+sx.URL+`"}`)
	if !out.OK || out.Status != http.StatusOK || out.Results != 2 {
		t.Fatalf("result = %+v, want ok with 2 results", out)
	}
	if out.URL != sx.URL {
		t.Fatalf("url = %q, want %q", out.URL, sx.URL)
	}
}

func TestSearchCheckRejectsJSONWithoutResultsArray(t *testing.T) {
	for _, body := range []string{
		`{"data":[]}`,
		`{"results":"none"}`,
		`{"results":null}`,
		`{"results":{}}`,
		`[]`,
		`"connected"`,
	} {
		t.Run(body, func(t *testing.T) {
			sx := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				_, _ = w.Write([]byte(body))
			}))
			defer sx.Close()

			s := newTestServer(t, 1, time.Second)
			ts := httptest.NewServer(s.handler())
			defer ts.Close()

			out := postSearchCheck(t, ts, `{"url":"`+sx.URL+`"}`)
			if out.OK {
				t.Fatalf("ok = true, want false for %s", body)
			}
			if out.Status != http.StatusOK {
				t.Fatalf("status = %d, want 200", out.Status)
			}
			if out.Message != "The server answered, but it does not look like SearXNG JSON output." {
				t.Fatalf("message = %q", out.Message)
			}
		})
	}
}

func TestSearchCheckAcceptsEmptyResultsArray(t *testing.T) {
	sx := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"results":[]}`))
	}))
	defer sx.Close()

	s := newTestServer(t, 1, time.Second)
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	out := postSearchCheck(t, ts, `{"url":"`+sx.URL+`"}`)
	if !out.OK || out.Results != 0 {
		t.Fatalf("result = %+v, want ok with 0 results", out)
	}
}

func TestSearchCheckForbiddenJSON(t *testing.T) {
	sx := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "no json", http.StatusForbidden)
	}))
	defer sx.Close()

	s := newTestServer(t, 1, time.Second)
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	out := postSearchCheck(t, ts, `{"url":"`+sx.URL+`"}`)
	if out.OK {
		t.Fatalf("ok = true, want false")
	}
	if out.Status != http.StatusForbidden {
		t.Fatalf("status = %d, want 403", out.Status)
	}
	if !strings.Contains(out.Message, "json") {
		t.Fatalf("message = %q, want a JSON-format hint", out.Message)
	}
}

func TestSearchCheckHTMLResponse(t *testing.T) {
	sx := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte("<html><body>results</body></html>"))
	}))
	defer sx.Close()

	s := newTestServer(t, 1, time.Second)
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	out := postSearchCheck(t, ts, `{"url":"`+sx.URL+`"}`)
	if out.OK {
		t.Fatalf("ok = true, want false for HTML")
	}
	if out.Status != http.StatusOK {
		t.Fatalf("status = %d, want 200", out.Status)
	}
	if !strings.Contains(out.Message, "non-JSON") {
		t.Fatalf("message = %q, want a non-JSON hint", out.Message)
	}
}

func TestSearchCheckUnreachable(t *testing.T) {
	s := newTestServer(t, 1, time.Second)
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	out := postSearchCheck(t, ts, `{"url":"http://127.0.0.1:1"}`)
	if out.OK {
		t.Fatalf("ok = true, want false")
	}
	if !strings.Contains(out.Message, "Could not reach") {
		t.Fatalf("message = %q", out.Message)
	}
}

func TestSearchCheckRejectsNonHTTP(t *testing.T) {
	s := newTestServer(t, 1, time.Second)
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	for _, raw := range []string{"file:///etc/passwd", "ftp://example.com", "not a url"} {
		out := postSearchCheck(t, ts, `{"url":"`+raw+`"}`)
		if out.OK {
			t.Fatalf("%q ok = true, want false", raw)
		}
		if out.Status != 0 {
			t.Fatalf("%q status = %d, want 0", raw, out.Status)
		}
		if !strings.Contains(out.Message, "http://") {
			t.Fatalf("%q message = %q, want an http hint", raw, out.Message)
		}
	}
}

func TestSearchCheckUsesEffectiveSetting(t *testing.T) {
	sx := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"results":[]}`))
	}))
	defer sx.Close()

	configPath := filepath.Join(t.TempDir(), "config")
	if err := os.WriteFile(configPath, []byte("searxng.url = "+sx.URL+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CREATECODE_USER_CONFIG", configPath)
	t.Setenv("SEARXNG_URL", "")

	s := newTestServer(t, 1, time.Second)
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	out := postSearchCheck(t, ts, `{}`)
	if !out.OK || out.URL != sx.URL {
		t.Fatalf("result = %+v, want the settings instance", out)
	}
	if out.Message == "" {
		t.Fatalf("message should explain that no results were returned")
	}
}

func TestSearchCheckWithoutConfiguredURL(t *testing.T) {
	t.Setenv("CREATECODE_USER_CONFIG", filepath.Join(t.TempDir(), "config"))
	t.Setenv("SEARXNG_URL", "")
	s := newTestServer(t, 1, time.Second)
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	out := postSearchCheck(t, ts, `{}`)
	if out.OK {
		t.Fatalf("ok = true, want false")
	}
	if !strings.Contains(out.Message, "SearXNG") {
		t.Fatalf("message = %q", out.Message)
	}
}
