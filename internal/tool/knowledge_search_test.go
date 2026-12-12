package tool

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nemuio-o/createcode/internal/testenv"
)

func TestKnowledgeSearchTool(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	testenv.DisableGoTelemetry(t)

	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "docs"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "docs", "auth.md"), []byte("# Authentication\n\nThe authentication token is verified before every request.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "docs", "deploy.md"), []byte("# Deploy\n\nRun the deploy script after the tests pass.\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(root, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "sub", "index.ts"), []byte("// token refresh\nexport function refreshToken() {}\n"), 0o644); err != nil {
		t.Fatal(err)
	}

	ws, err := NewWorkspace(root)
	if err != nil {
		t.Fatal(err)
	}
	tool := KnowledgeSearchTool{WS: ws}

	res, err := tool.Run(context.Background(), json.RawMessage(`{"query":"authentication token"}`))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(res.Output, "docs/auth.md:1") || !strings.Contains(res.Output, "Authentication") {
		t.Fatalf("output = %q", res.Output)
	}
	if res.Metadata["files"] != 3 {
		t.Fatalf("metadata = %+v", res.Metadata)
	}
	if res.Metadata["indexed"] != 3 {
		t.Fatalf("first build metadata = %+v", res.Metadata)
	}
	if _, ok := res.Metadata["results"]; !ok {
		t.Fatalf("results missing from metadata: %+v", res.Metadata)
	}

	res, err = tool.Run(context.Background(), json.RawMessage(`{"query":"authentication token"}`))
	if err != nil {
		t.Fatal(err)
	}
	if res.Metadata["indexed"] != 0 || res.Metadata["skipped"] != 3 {
		t.Fatalf("incremental metadata = %+v", res.Metadata)
	}

	res, err = tool.Run(context.Background(), json.RawMessage(`{"query":"authentication token","reindex":true}`))
	if err != nil {
		t.Fatal(err)
	}
	if res.Metadata["indexed"] != 3 || res.Metadata["skipped"] != 0 {
		t.Fatalf("reindex metadata = %+v", res.Metadata)
	}

	res, err = tool.Run(context.Background(), json.RawMessage(`{"query":"token","path":"sub","limit":1}`))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(res.Output, "index.ts") {
		t.Fatalf("subdir output = %q", res.Output)
	}
	if strings.Contains(res.Output, "auth.md") || strings.Contains(res.Output, "2. ") {
		t.Fatalf("limit/path not applied: %q", res.Output)
	}

	if _, err := tool.Run(context.Background(), json.RawMessage(`{"query":"   "}`)); err == nil {
		t.Fatal("empty query should fail")
	}
	if _, err := tool.Run(context.Background(), json.RawMessage(`{"query":"token","path":"../outside"}`)); err == nil {
		t.Fatal("escaping path should fail")
	}
}

func TestKnowledgeSearchToolRegistered(t *testing.T) {
	root := t.TempDir()
	ws, err := NewWorkspace(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, reg := range []*Registry{DefaultRegistry(ws), ReadOnlyRegistry(ws)} {
		if _, ok := reg.Get("knowledge_search"); !ok {
			t.Fatalf("knowledge_search not registered in %v", reg.Names())
		}
	}
}
