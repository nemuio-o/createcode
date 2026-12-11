package tool

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestVoiceTool(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"text":"hello voice"}`))
	}))
	defer srv.Close()
	t.Setenv("CREATECODE_BASE_URL", srv.URL)
	t.Setenv("CREATECODE_API_KEY", "test-key")

	dir := t.TempDir()
	writeFile(t, dir, "a.wav", "RIFFfake")
	ws, err := NewWorkspace(dir)
	if err != nil {
		t.Fatal(err)
	}
	res, err := (VoiceTool{WS: ws}).Run(context.Background(), json.RawMessage(`{"path":"a.wav"}`))
	if err != nil {
		t.Fatalf("voice: %v", err)
	}
	if res.Output != "hello voice" {
		t.Fatalf("output = %q", res.Output)
	}
	if !(VoiceTool{WS: ws}).RequiresApproval() {
		t.Fatalf("voice must require approval (sends audio externally)")
	}

	if _, err := (VoiceTool{WS: ws}).Run(context.Background(), json.RawMessage(`{"path":"missing.wav"}`)); err == nil {
		t.Fatalf("missing file: err = nil, want error")
	}
	if _, err := (VoiceTool{WS: ws}).Run(context.Background(), json.RawMessage(`{"path":"../escape.wav"}`)); err == nil {
		t.Fatalf("escaping path: err = nil, want error")
	}
}
