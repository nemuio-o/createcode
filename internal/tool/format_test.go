package tool

import (
	"context"
	"strings"
	"testing"
)

func enableAutoFormat(t *testing.T) {
	t.Helper()
	t.Setenv("CREATECODE_AUTOFORMAT", "")
	t.Setenv("CREATECODE_AUTOFORMAT_GO", "")
	t.Setenv("CREATECODE_AUTOFORMAT_JSON", "")
	t.Setenv("CREATECODE_AUTOFORMAT_PRETTIER", "")
}

func writeViaTool(t *testing.T, ws *Workspace, path, content string) Result {
	t.Helper()
	r, err := (WriteTool{ws}).Run(context.Background(), mustJSON(t, map[string]string{"path": path, "content": content}))
	if err != nil {
		t.Fatal(err)
	}
	return r
}

func TestAutoFormatGoOnWrite(t *testing.T) {
	enableAutoFormat(t)
	ws := mustWS(t)
	r := writeViaTool(t, ws, "main.go", "package main\n\nfunc  main( ){\n}\n")
	if !strings.Contains(r.Output, "format: gofmt applied") {
		t.Fatalf("output = %q", r.Output)
	}
	if got := readTestFile(t, ws.Root+"/main.go"); got != "package main\n\nfunc main() {\n}\n" {
		t.Fatalf("content = %q", got)
	}
}

func TestAutoFormatJSONOnWrite(t *testing.T) {
	enableAutoFormat(t)
	ws := mustWS(t)
	r := writeViaTool(t, ws, "data.json", "{\"a\":1,\"b\":[1,2]}\n")
	if !strings.Contains(r.Output, "format: json applied") {
		t.Fatalf("output = %q", r.Output)
	}
	want := "{\n  \"a\": 1,\n  \"b\": [\n    1,\n    2\n  ]\n}\n"
	if got := readTestFile(t, ws.Root+"/data.json"); got != want {
		t.Fatalf("content = %q, want %q", got, want)
	}
}

func TestAutoFormatJSONKeepsExistingIndent(t *testing.T) {
	enableAutoFormat(t)
	ws := mustWS(t)
	content := "{\n    \"a\": 1,\n    \"b\": 2\n}\n"
	r := writeViaTool(t, ws, "data.json", content)
	if !strings.Contains(r.Output, "format: json (no changes)") {
		t.Fatalf("output = %q", r.Output)
	}
	if got := readTestFile(t, ws.Root+"/data.json"); got != content {
		t.Fatalf("content = %q", got)
	}
}

func TestAutoFormatSkipsUnknownExtension(t *testing.T) {
	enableAutoFormat(t)
	ws := mustWS(t)
	content := "#  title\n\nno   formatter\n"
	r := writeViaTool(t, ws, "notes.md", content)
	if !strings.Contains(r.Output, "format: skipped (.md has no formatter)") {
		t.Fatalf("output = %q", r.Output)
	}
	if got := readTestFile(t, ws.Root+"/notes.md"); got != content {
		t.Fatalf("content = %q", got)
	}
}

func TestAutoFormatDisabledGlobally(t *testing.T) {
	enableAutoFormat(t)
	t.Setenv("CREATECODE_AUTOFORMAT", "0")
	ws := mustWS(t)
	content := "package main\n\nfunc  main( ){\n}\n"
	r := writeViaTool(t, ws, "main.go", content)
	if strings.Contains(r.Output, "format:") {
		t.Fatalf("output should have no format line: %q", r.Output)
	}
	if got := readTestFile(t, ws.Root+"/main.go"); got != content {
		t.Fatalf("content = %q", got)
	}
}

func TestAutoFormatGoDisabledIndividually(t *testing.T) {
	enableAutoFormat(t)
	t.Setenv("CREATECODE_AUTOFORMAT_GO", "0")
	ws := mustWS(t)
	content := "package main\n\nfunc  main( ){\n}\n"
	r := writeViaTool(t, ws, "main.go", content)
	if !strings.Contains(r.Output, "format: skipped (gofmt disabled)") {
		t.Fatalf("output = %q", r.Output)
	}
	if got := readTestFile(t, ws.Root+"/main.go"); got != content {
		t.Fatalf("content = %q", got)
	}
}

func TestAutoFormatPreservesCRLFAndBOM(t *testing.T) {
	enableAutoFormat(t)
	ws := mustWS(t)
	content := "\ufeffpackage main\r\n\r\nfunc  main( ){\r\n}\r\n"
	r := writeViaTool(t, ws, "main.go", content)
	if !strings.Contains(r.Output, "format: gofmt applied") {
		t.Fatalf("output = %q", r.Output)
	}
	got := readTestFile(t, ws.Root+"/main.go")
	want := "\ufeffpackage main\r\n\r\nfunc main() {\r\n}\r\n"
	if got != want {
		t.Fatalf("content = %q, want %q", got, want)
	}
	if bare := strings.ReplaceAll(got, "\r\n", ""); strings.Contains(bare, "\n") {
		t.Fatalf("formatter introduced bare LF: %q", got)
	}
}

func TestAutoFormatInvalidGoLeavesWriteSuccessful(t *testing.T) {
	enableAutoFormat(t)
	ws := mustWS(t)
	content := "package main\n\nfunc main( {\n"
	r := writeViaTool(t, ws, "main.go", content)
	if !strings.Contains(r.Output, "format: gofmt failed:") {
		t.Fatalf("output = %q", r.Output)
	}
	if got := readTestFile(t, ws.Root+"/main.go"); got != content {
		t.Fatalf("content = %q", got)
	}
}

func TestAutoFormatInvalidJSONLeavesWriteSuccessful(t *testing.T) {
	enableAutoFormat(t)
	ws := mustWS(t)
	content := "{\"a\":"
	r := writeViaTool(t, ws, "data.json", content)
	if !strings.Contains(r.Output, "format: json skipped (invalid JSON)") {
		t.Fatalf("output = %q", r.Output)
	}
	if got := readTestFile(t, ws.Root+"/data.json"); got != content {
		t.Fatalf("content = %q", got)
	}
}

func TestAutoFormatEditFormatsGoFile(t *testing.T) {
	enableAutoFormat(t)
	ws := mustWS(t)
	writeViaTool(t, ws, "main.go", "package main\n\nfunc f() int {\n\treturn 1\n}\n")
	r, err := (EditTool{ws}).Run(context.Background(), mustJSON(t, map[string]string{
		"path": "main.go", "old": "return 1", "new": "return    1",
	}))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(r.Output, "format: gofmt applied") {
		t.Fatalf("output = %q", r.Output)
	}
	want := "package main\n\nfunc f() int {\n\treturn 1\n}\n"
	if got := readTestFile(t, ws.Root+"/main.go"); got != want {
		t.Fatalf("content = %q, want %q", got, want)
	}
}

func TestAutoFormatPrettierSkippedWithoutLocalInstall(t *testing.T) {
	enableAutoFormat(t)
	ws := mustWS(t)
	content := "const  x=1\n"
	r := writeViaTool(t, ws, "app.ts", content)
	if !strings.Contains(r.Output, "format: skipped (prettier not installed)") {
		t.Fatalf("output = %q", r.Output)
	}
	if got := readTestFile(t, ws.Root+"/app.ts"); got != content {
		t.Fatalf("content = %q", got)
	}
}

func TestDetectIndent(t *testing.T) {
	for _, tc := range []struct {
		in   string
		want string
	}{
		{"{\n\t\"a\": 1\n}", "\t"},
		{"{\n    \"a\": 1\n}", "    "},
		{"{\"a\":1}", "  "},
		{"{\n\"a\": 1\n}", "  "},
	} {
		if got := detectIndent([]byte(tc.in)); got != tc.want {
			t.Errorf("detectIndent(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}
