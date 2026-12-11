package server

import (
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestFSEndpoint(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	dir := t.TempDir()
	ts := httptest.NewServer(s.handler())
	defer ts.Close()
	base := ts.URL + "/api/v1/fs?cwd=" + dir + "&path=a.txt"

	do := func(method, body, ifMatch string) *http.Response {
		req, _ := http.NewRequest(method, base, strings.NewReader(body))
		if ifMatch != "" {
			req.Header.Set("If-Match", ifMatch)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp
	}

	if r := do(http.MethodGet, "", ""); r.StatusCode != http.StatusNotFound {
		t.Fatalf("get missing = %d, want 404", r.StatusCode)
	}
	if r := do(http.MethodPut, "hello", ""); r.StatusCode != http.StatusPreconditionRequired {
		t.Fatalf("put without If-Match = %d, want 428", r.StatusCode)
	}
	if r := do(http.MethodPut, "hello", `"x"`); r.StatusCode != http.StatusPreconditionFailed {
		t.Fatalf("create with non-* If-Match = %d, want 412", r.StatusCode)
	}
	if r := do(http.MethodPut, "hello", "*"); r.StatusCode != http.StatusOK {
		t.Fatalf("create = %d, want 200", r.StatusCode)
	}

	// GET returns the content and a stable ETag.
	req, _ := http.NewRequest(http.MethodGet, base, nil)
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(resp.Body)
	resp.Body.Close()
	etag := resp.Header.Get("ETag")
	if string(body) != "hello" || etag == "" {
		t.Fatalf("get = %q etag=%q", body, etag)
	}
	if r := do(http.MethodPut, "world", `"stale"`); r.StatusCode != http.StatusPreconditionFailed {
		t.Fatalf("stale write = %d, want 412", r.StatusCode)
	}
	if r := do(http.MethodPut, "world", etag); r.StatusCode != http.StatusOK {
		t.Fatalf("conditional write = %d, want 200", r.StatusCode)
	}
	got, _ := os.ReadFile(filepath.Join(dir, "a.txt"))
	if string(got) != "world" {
		t.Fatalf("file = %q", got)
	}

	// Traversal is rejected.
	req, _ = http.NewRequest(http.MethodGet, ts.URL+"/api/v1/fs?cwd="+dir+"&path=../escape", nil)
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("traversal = %d, want 400", resp.StatusCode)
	}
}

func TestFilesAliasSupportsConditionalReadAndWrite(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	dir := t.TempDir()
	path := filepath.Join(dir, "alias.txt")
	if err := os.WriteFile(path, []byte("before"), 0o644); err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(s.handler())
	defer ts.Close()
	endpoint := ts.URL + "/api/v1/files?cwd=" + url.QueryEscape(dir) + "&path=alias.txt"

	get, err := http.Get(endpoint)
	if err != nil {
		t.Fatal(err)
	}
	body, err := io.ReadAll(get.Body)
	get.Body.Close()
	if err != nil {
		t.Fatal(err)
	}
	etag := get.Header.Get("ETag")
	if get.StatusCode != http.StatusOK || string(body) != "before" || etag == "" {
		t.Fatalf("files alias GET status=%d body=%q etag=%q", get.StatusCode, body, etag)
	}

	put, err := http.NewRequest(http.MethodPut, endpoint, strings.NewReader("after"))
	if err != nil {
		t.Fatal(err)
	}
	put.Header.Set("If-Match", etag)
	updated, err := http.DefaultClient.Do(put)
	if err != nil {
		t.Fatal(err)
	}
	updated.Body.Close()
	if updated.StatusCode != http.StatusOK {
		t.Fatalf("files alias PUT status=%d, want 200", updated.StatusCode)
	}
	stored, err := os.ReadFile(path)
	if err != nil || string(stored) != "after" {
		t.Fatalf("file after alias PUT=%q err=%v", stored, err)
	}
}
