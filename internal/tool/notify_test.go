package tool

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

func TestNotifyTool(t *testing.T) {
	var got string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var p map[string]string
		_ = json.NewDecoder(r.Body).Decode(&p)
		got = p["text"]
		_, _ = w.Write([]byte("ok"))
	}))
	defer srv.Close()

	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, ".createcode"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".createcode", "notify.json"), []byte(`{"webhook":"`+srv.URL+`"}`), 0o644); err != nil {
		t.Fatal(err)
	}
	ws, err := NewWorkspace(dir)
	if err != nil {
		t.Fatal(err)
	}
	res, err := (NotifyTool{WS: ws}).Run(context.Background(), json.RawMessage(`{"text":"build finished"}`))
	if err != nil {
		t.Fatalf("notify: %v", err)
	}
	if res.Output != "sent" || got != "build finished" {
		t.Fatalf("output = %q got = %q", res.Output, got)
	}

	// Explicit URL overrides the config.
	if _, err := (NotifyTool{WS: ws}).Run(context.Background(), json.RawMessage(`{"text":"direct","url":"`+srv.URL+`"}`)); err != nil {
		t.Fatalf("notify url: %v", err)
	}
	if got != "direct" {
		t.Fatalf("got = %q, want direct", got)
	}

	ws2, err := NewWorkspace(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := (NotifyTool{WS: ws2}).Run(context.Background(), json.RawMessage(`{"text":"x"}`)); err == nil {
		t.Fatalf("no webhook: err = nil, want error")
	}
}
