package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/nemuio-o/createcode/internal/checkpoint"
)

func TestFilesHistoryEndpoint(t *testing.T) {
	root := t.TempDir()
	t.Chdir(root)
	if err := os.WriteFile(filepath.Join(root, "a.txt"), []byte("v3\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	s := newTestServer(t, 2, time.Second)
	ctx := context.Background()
	cp, err := checkpoint.New(s.st.DB())
	if err != nil {
		t.Fatal(err)
	}
	if err := cp.SaveVersionAtRoot(ctx, "ses_1", root, "a.txt", true, []byte("v1\n"), time.UnixMilli(1000), "run_1", "edit"); err != nil {
		t.Fatal(err)
	}
	if err := cp.SaveVersionAtRoot(ctx, "ses_2", root, "a.txt", true, []byte("v2\n"), time.UnixMilli(2000), "run_2", "write"); err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	get := func(query url.Values) (int, fileHistoryResponse) {
		resp, err := http.Get(ts.URL + "/api/v1/files/history?" + query.Encode())
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var body fileHistoryResponse
		if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
			t.Fatalf("decode: %v", err)
		}
		return resp.StatusCode, body
	}

	status, body := get(url.Values{"path": {"a.txt"}})
	if status != http.StatusOK || len(body.Items) != 2 {
		t.Fatalf("status = %d, items = %+v", status, body.Items)
	}
	if body.Items[0].SessionID != "ses_2" || body.Items[1].SessionID != "ses_1" {
		t.Fatalf("order = %+v", body.Items)
	}
	if body.Items[0].Index != 1 || body.Items[1].Index != 2 {
		t.Fatalf("indexes = %d,%d", body.Items[0].Index, body.Items[1].Index)
	}

	status, body = get(url.Values{"path": {"a.txt"}, "session": {"ses_1"}})
	if status != http.StatusOK || len(body.Items) != 1 || body.Items[0].SessionID != "ses_1" {
		t.Fatalf("filtered status = %d, items = %+v", status, body.Items)
	}

	status, _ = get(url.Values{"path": {"../escape.txt"}})
	if status != http.StatusBadRequest {
		t.Fatalf("escape status = %d, want 400", status)
	}

	status, body = get(url.Values{"path": {"missing.txt"}})
	if status != http.StatusOK || body.Items == nil || len(body.Items) != 0 {
		t.Fatalf("empty status = %d, items = %+v", status, body.Items)
	}
}
