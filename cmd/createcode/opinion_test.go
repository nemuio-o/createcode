package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
)

func TestOpinionCmd(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Model string `json:"model"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"id": "x", "model": body.Model,
			"choices": []map[string]any{{"index": 0, "message": map[string]string{"role": "assistant", "content": "ok " + body.Model}, "finish_reason": "stop"}},
		})
	}))
	defer srv.Close()
	t.Setenv("CREATECODE_BASE_URL", srv.URL)
	t.Setenv("CREATECODE_API_KEY", "k")
	t.Setenv("CREATECODE_USER_CONFIG", filepath.Join(t.TempDir(), "none"))

	out := captureStdout(t, func() {
		if err := opinionCmd([]string{"--model", "m1", "--model", "m2", "hello"}); err != nil {
			t.Fatalf("opinionCmd: %v", err)
		}
	})
	if !strings.Contains(out, "ok m1") || !strings.Contains(out, "ok m2") {
		t.Fatalf("out=%q", out)
	}

	out = captureStdout(t, func() {
		if err := opinionCmd([]string{"--model", "m1", "--model", "m2", "--json", "hi"}); err != nil {
			t.Fatalf("opinionCmd --json: %v", err)
		}
	})
	var arr []map[string]any
	if err := json.Unmarshal([]byte(out), &arr); err != nil || len(arr) != 2 {
		t.Fatalf("json=%q err=%v", out, err)
	}
}

func TestOpinionCmdErrors(t *testing.T) {
	if err := opinionCmd([]string{"--model", "m1", "hi"}); err == nil {
		t.Fatal("single model = nil error")
	}
	if err := opinionCmd([]string{"--model", "a", "--model", "b"}); err == nil {
		t.Fatal("no prompt = nil error")
	}
	if err := opinionCmd([]string{"--nope", "hi"}); err == nil {
		t.Fatal("unknown flag = nil error")
	}
	if err := opinionCmd([]string{"--model=", "--model", "b", "hi"}); err == nil {
		t.Fatal("empty --model = nil error")
	}

	// With no API key configured, the command fails before any request.
	t.Setenv("CREATECODE_API_KEY", "")
	t.Setenv("COMMANDCODE_API_KEY", "")
	t.Setenv("CREATECODE_USER_CONFIG", filepath.Join(t.TempDir(), "none"))
	err := opinionCmd([]string{"--model", "a", "--model", "b", "hi"})
	if err == nil || !strings.Contains(err.Error(), "API key") {
		t.Fatalf("no API key: err = %v, want mention of API key", err)
	}
}
