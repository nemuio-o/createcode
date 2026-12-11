package main

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nemuio-o/createcode/internal/config"
)

func TestModelsCmdShowsIDsFromConfiguredProvider(t *testing.T) {
	root := t.TempDir()
	workspace := filepath.Join(root, "workspace")
	if err := os.Mkdir(workspace, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CREATECODE_USER_CONFIG", filepath.Join(root, "user-config"))
	t.Setenv("CREATECODE_SECRETS", filepath.Join(root, "secrets.json"))
	t.Setenv("CREATECODE_API_KEY", "")
	t.Setenv("COMMANDCODE_API_KEY", "")

	requestSeen := false
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		requestSeen = true
		if r.URL.Path != "/models" || r.Header.Get("Authorization") != "Bearer synthetic-model-key" {
			t.Errorf("unexpected request: path=%q authorization=%q", r.URL.Path, r.Header.Get("Authorization"))
		}
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"data":[{"id":"provider-live-only"}]}`))
	}))
	defer server.Close()
	if err := config.SetUserConfig("base_url", server.URL); err != nil {
		t.Fatal(err)
	}
	if err := config.SetUserConfig("model", "preset-model"); err != nil {
		t.Fatal(err)
	}
	if _, err := config.AddSecretKey(config.DefaultSecretName, "synthetic-model-key"); err != nil {
		t.Fatal(err)
	}

	outputPath := filepath.Join(root, "models.txt")
	if err := modelsCmd([]string{"--cwd", workspace, "--out", outputPath}); err != nil {
		t.Fatal(err)
	}
	if !requestSeen {
		t.Fatal("configured provider model-list endpoint was not requested")
	}
	output, err := os.ReadFile(outputPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(output), "provider-live-only") {
		t.Fatalf("models output does not include the provider's live ID: %s", output)
	}
}
