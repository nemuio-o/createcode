package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestOpenInEditorResolvesInsideWorkspace(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	root := t.TempDir()
	file := filepath.Join(root, "a.go")
	writeServeFile(t, file, "package a\n")
	configPath := filepath.Join(t.TempDir(), "config")
	writeServeFile(t, configPath, "editor.command = code -g\n")
	t.Setenv("CREATECODE_USER_CONFIG", configPath)

	var argv []string
	s.editorRun = func(args []string, dir string) error {
		argv = append([]string(nil), args...)
		return nil
	}
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	body := `{"path":"a.go","line":12}`
	req, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/open-in-editor?cwd="+urlQuery(root), strings.NewReader(body))
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, want 200", resp.StatusCode)
	}
	if len(argv) != 3 || argv[0] != "code" || argv[1] != "-g" || argv[2] != file+":12" {
		t.Fatalf("editor argv = %v, want [code -g %s:12]", argv, file)
	}
}

func TestOpenInEditorRefusesEscapesAndMissing(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	root := t.TempDir()
	writeServeFile(t, filepath.Join(root, "ok.go"), "package a\n")
	outside := t.TempDir()
	writeServeFile(t, filepath.Join(outside, "secret.go"), "package b\n")
	configPath := filepath.Join(t.TempDir(), "config")
	writeServeFile(t, configPath, "editor.command = code\n")
	t.Setenv("CREATECODE_USER_CONFIG", configPath)
	s.editorRun = func([]string, string) error { return nil }
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	post := func(body string) int {
		t.Helper()
		req, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/open-in-editor?cwd="+urlQuery(root), strings.NewReader(body))
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp.StatusCode
	}
	if code := post(`{"path":"../escape.go"}`); code != http.StatusBadRequest {
		t.Fatalf("traversal = %d, want 400", code)
	}
	if code := post(`{"path":` + quoteJSON(filepath.Join(outside, "secret.go")) + `}`); code != http.StatusBadRequest {
		t.Fatalf("outside absolute = %d, want 400", code)
	}
	if code := post(`{"path":"missing.go"}`); code != http.StatusNotFound {
		t.Fatalf("missing = %d, want 404", code)
	}
}

func TestOpenInEditorRefusesSymlinkEscape(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	root := t.TempDir()
	outside := t.TempDir()
	target := filepath.Join(outside, "secret.go")
	writeServeFile(t, target, "package secret\n")
	link := filepath.Join(root, "link.go")
	if err := os.Symlink(target, link); err != nil {
		t.Skip("symlinks are not available:", err)
	}
	configPath := filepath.Join(t.TempDir(), "config")
	writeServeFile(t, configPath, "editor.command = code\n")
	t.Setenv("CREATECODE_USER_CONFIG", configPath)
	s.editorRun = func([]string, string) error { return nil }
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	req, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/open-in-editor?cwd="+urlQuery(root), strings.NewReader(`{"path":"link.go"}`))
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("symlink escape = %d, want 400", resp.StatusCode)
	}
}

func TestSplitEditorCommandAndVSCodeDetection(t *testing.T) {
	argv, err := splitEditorCommand(`"C:\Program Files\Microsoft VS Code\Code.exe" -g`)
	if err != nil {
		t.Fatal(err)
	}
	if len(argv) != 2 || !strings.HasSuffix(argv[0], "Code.exe") || !vscodeLike(argv[0]) {
		t.Fatalf("argv = %v, vscode = %t", argv, vscodeLike(argv[0]))
	}
	if vscodeLike("notepad.exe") {
		t.Fatal("notepad must not be treated as VS Code")
	}
}

func urlQuery(value string) string {
	return url.QueryEscape(value)
}

func quoteJSON(value string) string {
	data, _ := json.Marshal(value)
	return string(data)
}
