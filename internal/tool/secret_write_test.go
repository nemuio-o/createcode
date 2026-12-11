package tool

import (
	"context"
	"os"
	"strings"
	"testing"
)

// testSecret is a value that matches the github-token rule. It must never be
// echoed in a refusal message.
const testSecret = "ghp_abcdefghijklmnopqrstuvwxyz0123456789"

func runWrite(t *testing.T, ws *Workspace, args map[string]any) (Result, error) {
	t.Helper()
	return (WriteTool{ws}).Run(context.Background(), mustJSON(t, args))
}

func TestWriteRefusesNewSecret(t *testing.T) {
	ws := mustWS(t)
	_, err := runWrite(t, ws, map[string]any{"path": "cfg.txt", "content": "a\nb\napi_token = " + testSecret + "\n"})
	if err == nil {
		t.Fatal("expected a new secret to be refused")
	}
	msg := err.Error()
	if !strings.Contains(msg, "github-token") {
		t.Fatalf("message should name the rule: %q", msg)
	}
	if !strings.Contains(msg, "line 3") {
		t.Fatalf("message should name the line: %q", msg)
	}
	if strings.Contains(msg, testSecret) {
		t.Fatalf("refusal message must not contain the value: %q", msg)
	}
	if _, statErr := os.Stat(ws.Root + "/cfg.txt"); statErr == nil {
		t.Fatal("file must not be written when the secret is refused")
	}
}

func TestWriteAllowsExistingSecretLine(t *testing.T) {
	ws := mustWS(t)
	original := "header\nghp_token = " + testSecret + "\nfooter\n"
	writeTestFile(t, ws.Root+"/cfg.txt", original)

	updated := "header changed\nghp_token = " + testSecret + "\nfooter\n"
	if _, err := runWrite(t, ws, map[string]any{"path": "cfg.txt", "content": updated}); err != nil {
		t.Fatalf("rewriting an existing secret line should be allowed: %v", err)
	}
	if got := readTestFile(t, ws.Root+"/cfg.txt"); got != updated {
		t.Fatalf("content = %q", got)
	}
}

func TestEditRefusesNewSecret(t *testing.T) {
	ws := mustWS(t)
	writeTestFile(t, ws.Root+"/cfg.txt", "line one\nline two\n")
	_, err := runEdit(t, ws, map[string]any{"path": "cfg.txt", "old": "line two", "new": "token: " + testSecret})
	if err == nil {
		t.Fatal("expected edit adding a secret to be refused")
	}
	if strings.Contains(err.Error(), testSecret) {
		t.Fatalf("refusal message must not contain the value: %q", err.Error())
	}
	if got := readTestFile(t, ws.Root+"/cfg.txt"); got != "line one\nline two\n" {
		t.Fatalf("file changed despite refusal: %q", got)
	}
}

func TestEditAllowsUnrelatedChangeBesideExistingSecret(t *testing.T) {
	ws := mustWS(t)
	writeTestFile(t, ws.Root+"/cfg.txt", "token: "+testSecret+"\nkeep me\n")
	if _, err := runEdit(t, ws, map[string]any{"path": "cfg.txt", "old": "keep me\n", "new": "changed me\n"}); err != nil {
		t.Fatalf("editing beside an existing secret should be allowed: %v", err)
	}
	if got := readTestFile(t, ws.Root+"/cfg.txt"); !strings.Contains(got, "changed me") {
		t.Fatalf("content = %q", got)
	}
}

func TestReplaceRefusesNewSecret(t *testing.T) {
	ws := mustWS(t)
	writeTestFile(t, ws.Root+"/a.txt", "placeholder value\n")
	_, err := (ReplaceTool{ws}).Run(context.Background(), mustJSON(t, map[string]any{
		"pattern":     "placeholder value",
		"replacement": "key = " + testSecret,
	}))
	if err == nil {
		t.Fatal("expected replace adding a secret to be refused")
	}
	if strings.Contains(err.Error(), testSecret) {
		t.Fatalf("refusal message must not contain the value: %q", err.Error())
	}
	if got := readTestFile(t, ws.Root+"/a.txt"); got != "placeholder value\n" {
		t.Fatalf("file changed despite refusal: %q", got)
	}
}
