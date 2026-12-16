package mcp

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nemuio-o/createcode/internal/config"
)

func isolateSecretStore(t *testing.T) string {
	t.Helper()
	home := isolateHome(t)
	t.Setenv("CREATECODE_USER_CONFIG", filepath.Join(home, ".createcode", "config"))
	t.Setenv("CREATECODE_SECRETS", filepath.Join(home, "secrets.json"))
	t.Setenv("CREATECODE_SECRETS_LOG", filepath.Join(home, "secrets.log"))
	return home
}

func TestResolveFillsUserSecretsOnly(t *testing.T) {
	home := isolateSecretStore(t)
	root := t.TempDir()
	t.Setenv("MCP_SECRET_EXPAND", "expanded-value")
	writeFile(t, filepath.Join(home, ".createcode", "mcp.json"), `{"servers":{"srv":{
	  "type":"http","url":"https://example.test/mcp",
	  "secretHeaders":["Authorization"],"secretEnv":["TOKEN","MISSING"]
	}}}`)
	if _, err := config.ReplaceSecretKey(SecretRef("srv", "header", "Authorization"), "Bearer ${MCP_SECRET_EXPAND}"); err != nil {
		t.Fatal(err)
	}
	if _, err := config.ReplaceSecretKey(SecretRef("srv", "env", "TOKEN"), "env-secret-value"); err != nil {
		t.Fatal(err)
	}

	loaded := Resolve(root)
	sc := loaded.Config.Servers["srv"]
	if sc.Headers["Authorization"] != "Bearer ${MCP_SECRET_EXPAND}" {
		t.Fatalf("secret header = %q, want literal value", sc.Headers["Authorization"])
	}
	if sc.Env["TOKEN"] != "env-secret-value" {
		t.Fatalf("secret env = %q", sc.Env["TOKEN"])
	}
	if _, ok := sc.Env["MISSING"]; ok {
		t.Fatal("missing secret must not be filled")
	}
	warnings := strings.Join(loaded.Warnings, "\n")
	if !strings.Contains(warnings, "MISSING") {
		t.Fatalf("missing secret warning must name the key: %v", loaded.Warnings)
	}
	if strings.Contains(warnings, "env-secret-value") || strings.Contains(warnings, "expanded-value") {
		t.Fatalf("warnings leaked a secret value: %v", loaded.Warnings)
	}
	if sc.RawHeaders["Authorization"] != "" {
		t.Fatalf("raw headers must not contain the secret value: %+v", sc.RawHeaders)
	}

	writeFile(t, filepath.Join(root, ".createcode", "mcp.json"), `{"servers":{"srv":{
	  "type":"http","url":"https://example.test/mcp","secretHeaders":["Authorization"]
	}}}`)
	projLoaded := Resolve(root)
	proj := projLoaded.Config.Servers["srv"]
	if proj.Source != SourceCreateCode {
		t.Fatalf("project source = %q", proj.Source)
	}
	if _, ok := proj.Headers["Authorization"]; ok {
		t.Fatalf("a project file must not receive saved secrets: %+v", proj.Headers)
	}
	for _, w := range projLoaded.Warnings {
		if strings.Contains(w, "env-secret-value") {
			t.Fatalf("project warning leaked a secret: %v", w)
		}
	}
}

func TestDefinitionDigestCompatibility(t *testing.T) {
	legacy := ServerConfig{Type: "http", URL: "https://example.test/mcp"}
	const want = "e23e5ff41b875870a00ad0127165814ef7fc2dc6e2bcca1400c3e584f81cdbbd"
	if got := DefinitionDigest(legacy); got != want {
		t.Fatalf("legacy digest = %s, want %s", got, want)
	}
	withHeaders := legacy
	withHeaders.SecretHeaders = []string{"Authorization"}
	if DefinitionDigest(withHeaders) == want {
		t.Fatal("non-empty secret names must change the digest")
	}
	withDisabled := legacy
	withDisabled.DisabledTools = []string{"echo"}
	if DefinitionDigest(withDisabled) != want {
		t.Fatal("disabledTools must not change the digest")
	}
}

func TestResolveWarnsWithoutLeakingMissingSecretValue(t *testing.T) {
	home := isolateSecretStore(t)
	root := t.TempDir()
	writeFile(t, filepath.Join(home, ".createcode", "mcp.json"),
		`{"servers":{"srv":{"type":"http","url":"https://example.test/mcp","secretHeaders":["X-Key"]}}}`)
	loaded := Resolve(root)
	found := false
	for _, w := range loaded.Warnings {
		if strings.Contains(w, "X-Key") {
			found = true
		}
		if strings.Contains(w, "secret-value") {
			t.Fatalf("warning leaked a value: %s", w)
		}
	}
	if !found {
		t.Fatalf("expected warning naming X-Key, got %v", loaded.Warnings)
	}
	if _, err := os.Stat(filepath.Join(home, "secrets.json")); !os.IsNotExist(err) && err != nil {
		t.Fatal(err)
	}
}
