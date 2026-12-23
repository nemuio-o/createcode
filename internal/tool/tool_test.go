package tool

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nemuio-o/createcode/internal/plugin"
	"github.com/nemuio-o/createcode/internal/testenv"
)

func mustWS(t *testing.T) *Workspace {
	t.Helper()
	testenv.IsolateHome(t)
	ws, err := NewWorkspace(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return ws
}

func mustJSON(t *testing.T, v any) json.RawMessage {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func TestResolveRejectsAbsoluteAndEscapes(t *testing.T) {
	ws := mustWS(t)
	if _, err := ws.Resolve(ws.Root); err == nil {
		t.Error("absolute path should be rejected")
	}
	if _, err := ws.Resolve("../evil"); err == nil {
		t.Error(".. should be rejected")
	}
	if _, err := ws.Resolve("a/../../evil"); err == nil {
		t.Error("escaping path should be rejected")
	}
	if _, err := ws.Resolve("ok/file.txt"); err != nil {
		t.Errorf("relative path should be allowed: %v", err)
	}
}

func TestApprovalRequirements(t *testing.T) {
	ws := mustWS(t)
	for _, tc := range []struct {
		tool Tool
		want bool
	}{
		{ReadTool{ws}, false}, {GlobTool{ws}, false}, {GrepTool{ws}, false},
		{WriteTool{ws}, true}, {EditTool{ws}, true}, {BashTool{ws}, true},
	} {
		if got := tc.tool.RequiresApproval(); got != tc.want {
			t.Errorf("%s requiresApproval = %v, want %v", tc.tool.Name(), got, tc.want)
		}
	}
}

func TestWriteReadEditRoundTrip(t *testing.T) {
	ws := mustWS(t)
	ctx := context.Background()
	if _, err := (WriteTool{ws}).Run(ctx, mustJSON(t, map[string]string{"path": "a/b.txt", "content": "hello world"})); err != nil {
		t.Fatal(err)
	}
	r, err := (ReadTool{ws}).Run(ctx, mustJSON(t, map[string]string{"path": "a/b.txt"}))
	if err != nil || r.Output != "hello world" {
		t.Fatalf("read = %q, err = %v", r.Output, err)
	}
	if _, err := (EditTool{ws}).Run(ctx, mustJSON(t, map[string]string{"path": "a/b.txt", "old": "hello world", "new": "hello there"})); err != nil {
		t.Fatal(err)
	}
	r2, _ := (ReadTool{ws}).Run(ctx, mustJSON(t, map[string]string{"path": "a/b.txt"}))
	if r2.Output != "hello there" {
		t.Fatalf("after edit = %q", r2.Output)
	}
	if _, err := (EditTool{ws}).Run(ctx, mustJSON(t, map[string]string{"path": "a/b.txt", "old": "missing string", "new": "x"})); err == nil {
		t.Fatal("expected an error when the old string is absent")
	}
}

func TestGlobGrepBash(t *testing.T) {
	ws := mustWS(t)
	ctx := context.Background()
	if _, err := (WriteTool{ws}).Run(ctx, mustJSON(t, map[string]string{"path": "x.go", "content": "package x\nfunc Hello() {}\n"})); err != nil {
		t.Fatal(err)
	}
	g, err := (GlobTool{ws}).Run(ctx, mustJSON(t, map[string]string{"pattern": "*.go"}))
	if err != nil || !strings.Contains(g.Output, "x.go") {
		t.Fatalf("glob = %q, err = %v", g.Output, err)
	}
	gr, err := (GrepTool{ws}).Run(ctx, mustJSON(t, map[string]string{"pattern": "Hello"}))
	if err != nil || !strings.Contains(gr.Output, "x.go:") || !strings.Contains(gr.Output, "Hello") {
		t.Fatalf("grep = %q, err = %v", gr.Output, err)
	}
	b, err := (BashTool{ws}).Run(ctx, mustJSON(t, map[string]string{"command": "echo hi"}))
	if err != nil || !strings.Contains(b.Output, "hi") {
		t.Fatalf("bash = %q, err = %v", b.Output, err)
	}
}

func TestReadOnlyRegistryExcludesWriters(t *testing.T) {
	names := strings.Join(ReadOnlyRegistry(mustWS(t)).Names(), ",")
	for _, w := range []string{"write", "edit", "bash"} {
		if strings.Contains(names, w) {
			t.Fatalf("read-only registry contains %q: %s", w, names)
		}
	}
	if !strings.Contains(names, "read") {
		t.Fatalf("read-only registry is missing read: %s", names)
	}
}

func TestWriteConflictDetection(t *testing.T) {
	ws := mustWS(t)
	ctx := context.Background()
	if _, err := (WriteTool{ws}).Run(ctx, mustJSON(t, map[string]string{"path": "c.txt", "content": "v1"})); err != nil {
		t.Fatal(err)
	}
	if _, err := (ReadTool{ws}).Run(ctx, mustJSON(t, map[string]string{"path": "c.txt"})); err != nil {
		t.Fatal(err)
	}
	abs, _ := ws.Resolve("c.txt")
	if err := os.WriteFile(abs, []byte("external change"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := (WriteTool{ws}).Run(ctx, mustJSON(t, map[string]string{"path": "c.txt", "content": "v2"})); err == nil {
		t.Fatal("expected a write conflict after an external change")
	}
	if _, err := (ReadTool{ws}).Run(ctx, mustJSON(t, map[string]string{"path": "c.txt"})); err != nil {
		t.Fatal(err)
	}
	if _, err := (WriteTool{ws}).Run(ctx, mustJSON(t, map[string]string{"path": "c.txt", "content": "v3"})); err != nil {
		t.Fatalf("write after re-read should succeed: %v", err)
	}
}

func TestWriteSkipsIdenticalContent(t *testing.T) {
	ws := mustWS(t)
	ctx := context.Background()
	args := mustJSON(t, map[string]string{"path": "same.txt", "content": "unchanged"})
	if _, err := (WriteTool{ws}).Run(ctx, args); err != nil {
		t.Fatal(err)
	}
	var beforeWrites int
	ws.SetBeforeWrite(func(string, bool, []byte) { beforeWrites++ })
	result, err := (WriteTool{ws}).Run(ctx, args)
	if err != nil {
		t.Fatal(err)
	}
	if beforeWrites != 0 || !strings.Contains(result.Output, "already contains") {
		t.Fatalf("identical write = output %q, beforeWrites=%d", result.Output, beforeWrites)
	}
}

func TestVerifyCommandResolution(t *testing.T) {
	ws := mustWS(t)
	t.Setenv("CREATECODE_VERIFY", "")
	if VerifyCommand(ws) != "" {
		t.Fatal("expected no command without configuration")
	}
	if err := os.MkdirAll(filepath.Join(ws.Root, ".createcode"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ws.Root, ".createcode", "verify"), []byte("# comment\necho verified\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	if got := VerifyCommand(ws); got != "echo verified" {
		t.Fatalf("verify command = %q", got)
	}
	t.Setenv("CREATECODE_VERIFY", "echo env")
	if got := VerifyCommand(ws); got != "echo env" {
		t.Fatalf("env override = %q", got)
	}
}

func TestVerifyToolRunsConfiguredCommand(t *testing.T) {
	ws := mustWS(t)
	t.Setenv("CREATECODE_VERIFY", "echo ok")
	res, err := (VerifyTool{ws}).Run(context.Background(), nil)
	if err != nil || !strings.Contains(res.Output, "ok") {
		t.Fatalf("verify = %q, err = %v", res.Output, err)
	}
}

func TestSkillToolListAndGet(t *testing.T) {
	ws := mustWS(t)
	dir := filepath.Join(ws.Root, ".createcode", "skills", "demo")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	content := "---\nname: demo\ndescription: a demo skill\n---\nDo the thing.\n"
	if err := os.WriteFile(filepath.Join(dir, "SKILL.md"), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	list, err := (SkillTool{ws}).Run(context.Background(), mustJSON(t, map[string]string{}))
	if err != nil || !strings.Contains(list.Output, "demo") {
		t.Fatalf("list = %q, err = %v", list.Output, err)
	}
	got, err := (SkillTool{ws}).Run(context.Background(), mustJSON(t, map[string]string{"name": "demo"}))
	if err != nil || !strings.Contains(got.Output, "Do the thing") {
		t.Fatalf("get = %q, err = %v", got.Output, err)
	}
	if _, err := (SkillTool{ws}).Run(context.Background(), mustJSON(t, map[string]string{"name": "missing"})); err == nil {
		t.Fatal("expected an error for a missing skill")
	}
}

func TestReadOffsetPastEOFIsEmpty(t *testing.T) {
	ws := mustWS(t)
	ctx := context.Background()
	if _, err := (WriteTool{ws}).Run(ctx, mustJSON(t, map[string]string{"path": "x.txt", "content": "a\nb\n"})); err != nil {
		t.Fatal(err)
	}
	res, err := (ReadTool{ws}).Run(ctx, mustJSON(t, map[string]any{"path": "x.txt", "offset": 99}))
	if err != nil || res.Output != "" {
		t.Fatalf("read past EOF = %q, err = %v", res.Output, err)
	}
}

func TestPluginToolRuns(t *testing.T) {
	ws := mustWS(t)
	pt := PluginTool{WS: ws, Def: plugin.ToolDef{Name: "goversion", Command: "go", Args: []string{"version"}}}
	if !pt.RequiresApproval() {
		t.Fatal("plugin tools should require approval")
	}
	res, err := pt.Run(context.Background(), nil)
	if err != nil || !strings.Contains(res.Output, "go version") {
		t.Fatalf("plugin output = %q, err = %v", res.Output, err)
	}
}

func TestReadRejectsEscape(t *testing.T) {
	ws := mustWS(t)
	if _, err := (ReadTool{ws}).Run(context.Background(), mustJSON(t, map[string]string{"path": "../secret"})); err == nil {
		t.Fatal("read should reject an escaping path")
	}
}
