package server

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"
)

func filesURL(dir, route string, values url.Values) string {
	query := url.Values{"cwd": []string{dir}}
	for key, value := range values {
		query[key] = value
	}
	return "/api/v1/files" + route + "?" + query.Encode()
}

func doFilesRequest(t *testing.T, handler http.Handler, method, target string, body []byte, headers map[string]string) (*http.Response, []byte) {
	t.Helper()
	req := httptest.NewRequest(method, target, strings.NewReader(string(body)))
	for key, value := range headers {
		req.Header.Set(key, value)
	}
	w := httptest.NewRecorder()
	handler.ServeHTTP(w, req)
	response := w.Result()
	defer response.Body.Close()
	raw, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatal(err)
	}
	return response, raw
}

func putInlineContent(t *testing.T, handler http.Handler, target, content, baseETag string, headers map[string]string) (*http.Response, []byte) {
	t.Helper()
	body, err := json.Marshal(map[string]string{"content": content, "base_etag": baseETag})
	if err != nil {
		t.Fatal(err)
	}
	return doFilesRequest(t, handler, http.MethodPut, target, body, headers)
}

func TestFilesTreeDepthExclusionsAndMetadata(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"src/nested/deep", ".git/objects", "node_modules/pkg", ".createcode/cache"} {
		if err := os.MkdirAll(filepath.Join(dir, filepath.FromSlash(name)), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	writeServeFile(t, filepath.Join(dir, "a.txt"), "hello")
	writeServeFile(t, filepath.Join(dir, "src", "b.go"), "package b\n")
	writeServeFile(t, filepath.Join(dir, "src", "nested", "c.txt"), "c")
	writeServeFile(t, filepath.Join(dir, "src", "nested", "deep", "d.txt"), "deep")
	writeServeFile(t, filepath.Join(dir, ".git", "objects", "ignored"), "ignored")
	writeServeFile(t, filepath.Join(dir, "node_modules", "pkg", "ignored.js"), "ignored")
	writeServeFile(t, filepath.Join(dir, ".createcode", "cache", "ignored"), "ignored")
	writeServeFile(t, filepath.Join(dir, "src", "node_modules", "nested-ignored.js"), "ignored")

	s := newTestServer(t, 2, time.Second)
	handler := s.handler()

	decode := func(target string) filesTreeResponse {
		t.Helper()
		response, raw := doFilesRequest(t, handler, http.MethodGet, target, nil, nil)
		if response.StatusCode != http.StatusOK {
			t.Fatalf("%s = %d %s", target, response.StatusCode, raw)
		}
		var tree filesTreeResponse
		if err := json.Unmarshal(raw, &tree); err != nil {
			t.Fatalf("decode tree: %v (%s)", err, raw)
		}
		return tree
	}
	byPath := func(tree filesTreeResponse) map[string]filesTreeEntry {
		out := map[string]filesTreeEntry{}
		for _, item := range tree.Items {
			out[item.Path] = item
		}
		return out
	}

	shallow := decode(filesURL(dir, "/tree", url.Values{"path": []string{"."}, "depth": []string{"1"}}))
	if len(shallow.Items) != 2 {
		t.Fatalf("depth 1 items = %+v", shallow.Items)
	}
	if shallow.Truncated {
		t.Fatal("depth 1 reported truncation")
	}
	items := byPath(shallow)
	if items["src"].Type != "dir" || items["a.txt"].Type != "file" || items["a.txt"].Size != 5 {
		t.Fatalf("depth 1 metadata = %+v", shallow.Items)
	}
	if _, err := time.Parse(time.RFC3339Nano, items["a.txt"].Mtime); err != nil {
		t.Fatalf("mtime = %q: %v", items["a.txt"].Mtime, err)
	}

	depthTwo := decode(filesURL(dir, "/tree", url.Values{"path": []string{"."}, "depth": []string{"2"}}))
	items = byPath(depthTwo)
	if items["src/nested"].Type != "dir" || items["src/b.go"].Type != "file" {
		t.Fatalf("depth 2 items = %+v", depthTwo.Items)
	}
	if _, ok := items["src/nested/c.txt"]; ok {
		t.Fatal("depth 2 included level 3")
	}

	deep := decode(filesURL(dir, "/tree", url.Values{"path": []string{"."}, "depth": []string{"9"}}))
	items = byPath(deep)
	if _, ok := items["src/nested/deep/d.txt"]; !ok {
		t.Fatalf("clamped depth did not include deep file: %+v", deep.Items)
	}
	for path := range items {
		if strings.Contains(path, ".git") || strings.Contains(path, "node_modules") || strings.Contains(path, ".createcode") {
			t.Fatalf("excluded path leaked: %q", path)
		}
	}

	response, _ := doFilesRequest(t, handler, http.MethodGet, filesURL(dir, "/tree", url.Values{"path": []string{".."}}), nil, nil)
	if response.StatusCode != http.StatusBadRequest {
		t.Fatalf("traversal tree = %d, want 400", response.StatusCode)
	}
	response, _ = doFilesRequest(t, handler, http.MethodGet, filesURL(dir, "/tree", url.Values{"path": []string{"missing"}}), nil, nil)
	if response.StatusCode != http.StatusNotFound {
		t.Fatalf("missing tree = %d, want 404", response.StatusCode)
	}
}

func TestFilesTreeEntryLimit(t *testing.T) {
	dir := t.TempDir()
	many := filepath.Join(dir, "many")
	if err := os.Mkdir(many, 0o755); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < filesTreeMaxEntries+1; i++ {
		writeServeFile(t, filepath.Join(many, fmt.Sprintf("f%04d.txt", i)), "x")
	}
	s := newTestServer(t, 2, time.Second)
	response, raw := doFilesRequest(t, s.handler(), http.MethodGet, filesURL(dir, "/tree", url.Values{"depth": []string{"2"}}), nil, nil)
	if response.StatusCode != http.StatusOK {
		t.Fatalf("tree = %d %s", response.StatusCode, raw)
	}
	var tree filesTreeResponse
	if err := json.Unmarshal(raw, &tree); err != nil {
		t.Fatal(err)
	}
	if len(tree.Items) != filesTreeMaxEntries || !tree.Truncated {
		t.Fatalf("items=%d truncated=%v, want %d/true", len(tree.Items), tree.Truncated, filesTreeMaxEntries)
	}
}

func TestFilesInlineEditConflictsAndPrecedence(t *testing.T) {
	dir := t.TempDir()
	writeServeFile(t, filepath.Join(dir, "a.txt"), "one")
	s := newTestServer(t, 2, time.Second)
	handler := s.handler()

	response, raw := doFilesRequest(t, handler, http.MethodGet, filesURL(dir, "/content", url.Values{"path": []string{"a.txt"}}), nil, nil)
	if response.StatusCode != http.StatusOK {
		t.Fatalf("read = %d %s", response.StatusCode, raw)
	}
	var read filesContentResponse
	if err := json.Unmarshal(raw, &read); err != nil {
		t.Fatal(err)
	}
	if read.Content != "one" || read.ETag == "" || read.ContentHash != hashToken("one") {
		t.Fatalf("read = %+v", read)
	}
	if response.Header.Get("ETag") != read.ETag {
		t.Fatalf("ETag header = %q body = %q", response.Header.Get("ETag"), read.ETag)
	}

	response, raw = putInlineContent(t, handler, filesURL(dir, "/content", url.Values{"path": []string{"a.txt"}}), "two", read.ETag, nil)
	if response.StatusCode != http.StatusOK {
		t.Fatalf("edit = %d %s", response.StatusCode, raw)
	}
	var edited filesInlineEditResponse
	if err := json.Unmarshal(raw, &edited); err != nil {
		t.Fatal(err)
	}
	if edited.ETag == "" || edited.ETag == read.ETag || edited.ContentHash != hashToken("two") {
		t.Fatalf("edit response = %+v", edited)
	}
	if response.Header.Get("ETag") != edited.ETag {
		t.Fatalf("edit ETag header = %q body = %q", response.Header.Get("ETag"), edited.ETag)
	}
	if got, _ := os.ReadFile(filepath.Join(dir, "a.txt")); string(got) != "two" {
		t.Fatalf("file = %q, want two", got)
	}

	response, raw = putInlineContent(t, handler, filesURL(dir, "/content", url.Values{"path": []string{"a.txt"}}), "stale", read.ETag, nil)
	if response.StatusCode != http.StatusConflict {
		t.Fatalf("stale edit = %d, want 409: %s", response.StatusCode, raw)
	}
	var conflict struct {
		CurrentETag        string `json:"current_etag"`
		CurrentContentHash string `json:"current_content_hash"`
	}
	if err := json.Unmarshal(raw, &conflict); err != nil {
		t.Fatal(err)
	}
	if conflict.CurrentETag != edited.ETag || conflict.CurrentContentHash != hashToken("two") {
		t.Fatalf("conflict = %+v (%s)", conflict, raw)
	}
	if got, _ := os.ReadFile(filepath.Join(dir, "a.txt")); string(got) != "two" {
		t.Fatalf("conflict changed file: %q", got)
	}

	// If-Match wins over a stale base_etag in the JSON body.
	response, raw = putInlineContent(t, handler, filesURL(dir, "/content", url.Values{"path": []string{"a.txt"}}), "three", "stale", map[string]string{"If-Match": edited.ETag})
	if response.StatusCode != http.StatusOK {
		t.Fatalf("If-Match edit = %d %s", response.StatusCode, raw)
	}
	var third filesInlineEditResponse
	if err := json.Unmarshal(raw, &third); err != nil {
		t.Fatal(err)
	}

	// A stale If-Match wins over a matching body base_etag.
	response, raw = putInlineContent(t, handler, filesURL(dir, "/content", url.Values{"path": []string{"a.txt"}}), "four", third.ETag, map[string]string{"If-Match": `"stale"`})
	if response.StatusCode != http.StatusConflict {
		t.Fatalf("stale If-Match = %d, want 409: %s", response.StatusCode, raw)
	}
	if got, _ := os.ReadFile(filepath.Join(dir, "a.txt")); string(got) != "three" {
		t.Fatalf("stale If-Match changed file: %q", got)
	}

	response, raw = putInlineContent(t, handler, filesURL(dir, "/content", url.Values{"path": []string{"a.txt"}}), "four", "", nil)
	if response.StatusCode != http.StatusPreconditionRequired {
		t.Fatalf("missing precondition = %d, want 428: %s", response.StatusCode, raw)
	}

	// Two clients that read the same version: exactly one edit wins.
	response, raw = doFilesRequest(t, handler, http.MethodGet, filesURL(dir, "/content", url.Values{"path": []string{"a.txt"}}), nil, nil)
	if err := json.Unmarshal(raw, &read); err != nil || response.StatusCode != http.StatusOK {
		t.Fatalf("re-read = %d %s", response.StatusCode, raw)
	}
	ts := httptest.NewServer(handler)
	defer ts.Close()
	start := make(chan struct{})
	statuses := make(chan int, 2)
	var wait sync.WaitGroup
	for i := 0; i < 2; i++ {
		wait.Add(1)
		go func(index int) {
			defer wait.Done()
			body, _ := json.Marshal(map[string]string{"content": fmt.Sprintf("client-%d", index), "base_etag": read.ETag})
			req, _ := http.NewRequest(http.MethodPut, ts.URL+filesURL(dir, "/content", url.Values{"path": []string{"a.txt"}}), strings.NewReader(string(body)))
			<-start
			resp, err := http.DefaultClient.Do(req)
			if err != nil {
				statuses <- 0
				return
			}
			resp.Body.Close()
			statuses <- resp.StatusCode
		}(i)
	}
	close(start)
	wait.Wait()
	close(statuses)
	var got []int
	for status := range statuses {
		got = append(got, status)
	}
	sort.Ints(got)
	if len(got) != 2 || got[0] != http.StatusOK || got[1] != http.StatusConflict {
		t.Fatalf("concurrent statuses = %v, want [200 409]", got)
	}
}

func TestFilesInlineEditLimitsBinaryAndTraversal(t *testing.T) {
	dir := t.TempDir()
	writeServeFile(t, filepath.Join(dir, "a.txt"), "keep")
	s := newTestServer(t, 2, time.Second)
	handler := s.handler()

	response, _ := doFilesRequest(t, handler, http.MethodGet, filesURL(dir, "/content", url.Values{"path": []string{"a.txt"}}), nil, nil)
	if response.StatusCode != http.StatusOK {
		t.Fatalf("read = %d", response.StatusCode)
	}
	response, raw := doFilesRequest(t, handler, http.MethodPut, filesURL(dir, "/content", url.Values{"path": []string{"a.txt"}}), nil, nil)
	if response.StatusCode != http.StatusBadRequest {
		t.Fatalf("missing body = %d, want 400: %s", response.StatusCode, raw)
	}

	tooLarge, err := json.Marshal(map[string]string{"content": strings.Repeat("x", filesInlineMaxBytes+1), "base_etag": "*"})
	if err != nil {
		t.Fatal(err)
	}
	response, raw = doFilesRequest(t, handler, http.MethodPut, filesURL(dir, "/content", url.Values{"path": []string{"a.txt"}}), tooLarge, nil)
	if response.StatusCode != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversize = %d, want 413: %s", response.StatusCode, raw)
	}
	if got, _ := os.ReadFile(filepath.Join(dir, "a.txt")); string(got) != "keep" {
		t.Fatalf("oversize changed file: %q", got)
	}

	response, raw = putInlineContent(t, handler, filesURL(dir, "/content", url.Values{"path": []string{"a.txt"}}), "a\x00b", "*", nil)
	if response.StatusCode != http.StatusBadRequest {
		t.Fatalf("NUL content = %d, want 400: %s", response.StatusCode, raw)
	}
	if got, _ := os.ReadFile(filepath.Join(dir, "a.txt")); string(got) != "keep" {
		t.Fatalf("NUL content changed file: %q", got)
	}

	response, raw = putInlineContent(t, handler, filesURL(dir, "/content", url.Values{"path": []string{"../escape.txt"}}), "escaped", "*", nil)
	if response.StatusCode != http.StatusBadRequest {
		t.Fatalf("traversal = %d, want 400: %s", response.StatusCode, raw)
	}
	if _, err := os.Stat(filepath.Join(filepath.Dir(dir), "escape.txt")); err == nil {
		t.Fatal("traversal created a file outside the workspace")
	}

	// Exactly 2 MiB is allowed.
	limit := strings.Repeat("y", filesInlineMaxBytes)
	response, raw = putInlineContent(t, handler, filesURL(dir, "/content", url.Values{"path": []string{"a.txt"}}), limit, "*", nil)
	if response.StatusCode != http.StatusOK {
		t.Fatalf("limit = %d, want 200: %s", response.StatusCode, raw)
	}
	if got, _ := os.ReadFile(filepath.Join(dir, "a.txt")); len(got) != filesInlineMaxBytes {
		t.Fatalf("limit file size = %d, want %d", len(got), filesInlineMaxBytes)
	}
}

func TestWriteWorkspaceFileFailureKeepsOriginal(t *testing.T) {
	dir := t.TempDir()
	original := filepath.Join(dir, "keep", "marker.txt")
	writeServeFile(t, original, "original")
	workspace, err := os.OpenRoot(dir)
	if err != nil {
		t.Fatal(err)
	}
	defer workspace.Close()
	if err := writeWorkspaceFile(workspace, "keep", []byte("replace the directory")); err == nil {
		t.Fatal("write over a directory succeeded")
	}
	if got, _ := os.ReadFile(original); string(got) != "original" {
		t.Fatalf("original changed: %q", got)
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	for _, entry := range entries {
		if strings.HasPrefix(entry.Name(), ".cc-save-") {
			t.Fatalf("temporary file left behind: %s", entry.Name())
		}
	}
}
