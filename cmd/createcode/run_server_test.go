package main

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// TestRunCmdUsesServerWhenAddressIsSet proves the stage-B path: with a server
// address configured, `createcode run` talks HTTP and never opens the store.
func TestRunCmdUsesServerWhenAddressIsSet(t *testing.T) {
	var paths []string
	var promptBody map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path)
		if got := r.Header.Get("Authorization"); got != "Bearer tok" {
			t.Errorf("%s Authorization = %q", r.URL.Path, got)
		}
		switch r.URL.Path {
		case "/health":
			_ = json.NewEncoder(w).Encode(map[string]string{"status": "ok"})
		case "/api/v1/sessions":
			if r.Header.Get("Idempotency-Key") == "" {
				t.Error("POST /api/v1/sessions without Idempotency-Key")
			}
			_ = json.NewEncoder(w).Encode(map[string]string{"id": "ses_srv", "cwd": `C:\work`})
		case "/api/v1/prompt":
			_ = json.NewDecoder(r.Body).Decode(&promptBody)
			_ = json.NewEncoder(w).Encode(map[string]string{"sessionID": "ses_srv", "reply": "from-server"})
		default:
			t.Errorf("unexpected request to %s", r.URL.Path)
		}
	}))
	defer srv.Close()

	dir := t.TempDir()
	dbPath := filepath.Join(dir, "must-not-exist.db")
	t.Setenv("CREATECODE_SERVER_URL", srv.URL)
	t.Setenv("CREATECODE_TOKEN", "tok")
	t.Setenv("CREATECODE_DB", dbPath)

	if err := runCmd([]string{"--cwd", dir, "hello"}); err != nil {
		t.Fatalf("runCmd: %v", err)
	}
	want := []string{"/health", "/api/v1/sessions", "/api/v1/prompt"}
	if len(paths) != len(want) {
		t.Fatalf("requests = %v, want %v", paths, want)
	}
	for i := range want {
		if paths[i] != want[i] {
			t.Fatalf("requests = %v, want %v", paths, want)
		}
	}
	if promptBody["prompt"] != "hello" {
		t.Fatalf("prompt body = %#v", promptBody)
	}
	if got, _ := promptBody["sessionID"].(string); got != "ses_srv" {
		t.Fatalf("sessionID = %q", got)
	}
	if _, err := os.Stat(dbPath); !os.IsNotExist(err) {
		t.Fatalf("the server path opened a database (%v)", err)
	}
}

// TestRunCmdServerPathRejectsUnsupportedFlags keeps the unsupported surface
// explicit instead of quietly dropping flags the API cannot express.
func TestRunCmdServerPathRejectsUnsupportedFlags(t *testing.T) {
	t.Setenv("CREATECODE_SERVER_URL", "http://127.0.0.1:1") // never contacted
	cases := []struct {
		args []string
		want string
	}{
		{[]string{"--goal", "x", "hi"}, "--goal"},
		{[]string{"--done", "exit 0", "hi"}, "--done"},
		{[]string{"--max-turns", "3", "hi"}, "--max-turns"},
		{[]string{"--system", "s", "hi"}, "--system"},
		{[]string{"--auto-commit", "hi"}, "--auto-commit"},
	}
	for _, tc := range cases {
		err := runCmd(tc.args)
		if err == nil {
			t.Fatalf("%v: expected an error", tc.args)
		}
		if !strings.Contains(err.Error(), tc.want) {
			t.Fatalf("%v: error = %v, want it to name %s", tc.args, err, tc.want)
		}
	}
}

// TestRunCmdServerFlagUnreachable proves an explicit --server with nothing
// listening fails with a clear message instead of falling back silently.
func TestRunCmdServerFlagUnreachable(t *testing.T) {
	t.Setenv("CREATECODE_TOKEN", "tok")
	err := runCmd([]string{"--server", "http://127.0.0.1:1", "--cwd", t.TempDir(), "hi"})
	if err == nil {
		t.Fatal("expected an unreachable-server error")
	}
	if !strings.Contains(err.Error(), "not reachable") {
		t.Fatalf("error = %v", err)
	}
}

// TestChatCmdUsesServerWhenAddressIsSet drives the chat loop over HTTP: the
// local side only reads lines, the turns belong to the server.
func TestChatCmdUsesServerWhenAddressIsSet(t *testing.T) {
	var paths []string
	var prompts []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths = append(paths, r.URL.Path)
		switch r.URL.Path {
		case "/health":
			_ = json.NewEncoder(w).Encode(map[string]string{"status": "ok"})
		case "/api/v1/sessions":
			_ = json.NewEncoder(w).Encode(map[string]string{"id": "ses_chat"})
		case "/api/v1/prompt":
			var body map[string]any
			_ = json.NewDecoder(r.Body).Decode(&body)
			if p, ok := body["prompt"].(string); ok {
				prompts = append(prompts, p)
			}
			_ = json.NewEncoder(w).Encode(map[string]string{"sessionID": "ses_chat", "reply": "ok"})
		default:
			t.Errorf("unexpected request to %s", r.URL.Path)
		}
	}))
	defer srv.Close()

	dir := t.TempDir()
	input := filepath.Join(dir, "stdin.txt")
	if err := os.WriteFile(input, []byte("hello\n:q\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(input)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	oldStdin := os.Stdin
	os.Stdin = f
	defer func() { os.Stdin = oldStdin }()

	t.Setenv("CREATECODE_TOKEN", "tok")
	if err := chatCmd([]string{"--server", srv.URL, "--cwd", dir}); err != nil {
		t.Fatalf("chatCmd: %v", err)
	}
	if len(prompts) != 1 || prompts[0] != "hello" {
		t.Fatalf("prompts = %v", prompts)
	}
	want := []string{"/health", "/api/v1/sessions", "/api/v1/prompt"}
	if len(paths) != len(want) {
		t.Fatalf("requests = %v, want %v", paths, want)
	}
}
