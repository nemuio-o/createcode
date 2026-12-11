package tool

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"go/format"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"
)

// autoFormatTimeout bounds external formatters so a stuck process cannot stall
// the tool call.
const autoFormatTimeout = 10 * time.Second

type formatterKind int

const (
	noFormatter formatterKind = iota
	gofmtFormatter
	jsonFormatter
	prettierFormatter
)

func formatterFor(path string) formatterKind {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".go":
		return gofmtFormatter
	case ".json":
		return jsonFormatter
	case ".ts", ".tsx", ".js", ".jsx", ".css":
		return prettierFormatter
	}
	return noFormatter
}

func formatterName(k formatterKind) string {
	switch k {
	case gofmtFormatter:
		return "gofmt"
	case jsonFormatter:
		return "json"
	case prettierFormatter:
		return "prettier"
	}
	return ""
}

func formatterEnvKey(k formatterKind) string {
	switch k {
	case gofmtFormatter:
		return "CREATECODE_AUTOFORMAT_GO"
	case jsonFormatter:
		return "CREATECODE_AUTOFORMAT_JSON"
	case prettierFormatter:
		return "CREATECODE_AUTOFORMAT_PRETTIER"
	}
	return ""
}

func autoFormatDisabled() bool {
	return disabledValue(os.Getenv("CREATECODE_AUTOFORMAT"))
}

func formatterDisabled(k formatterKind) bool {
	return disabledValue(os.Getenv(formatterEnvKey(k)))
}

func disabledValue(v string) bool {
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "0", "false", "off", "no":
		return true
	}
	return false
}

// autoFormat formats a file that was just written and returns one line for the
// tool output. It never returns an error: formatting is best effort and the
// write itself has already succeeded. An empty string means no line is added.
func autoFormat(ctx context.Context, ws *Workspace, path string) string {
	if autoFormatDisabled() {
		return ""
	}
	kind := formatterFor(path)
	if kind == noFormatter {
		ext := filepath.Ext(path)
		if ext == "" {
			ext = "file"
		}
		return fmt.Sprintf("format: skipped (%s has no formatter)", ext)
	}
	if formatterDisabled(kind) {
		return fmt.Sprintf("format: skipped (%s disabled)", formatterName(kind))
	}
	switch kind {
	case gofmtFormatter:
		return formatGoFile(path)
	case jsonFormatter:
		return formatJSONFile(path)
	case prettierFormatter:
		return formatWithPrettier(ctx, ws.Root, path)
	}
	return ""
}

func withFormatStatus(out, status string) string {
	if status == "" {
		return out
	}
	return out + "\n" + status
}

type textStyle struct {
	bom  bool
	crlf bool
}

func sniffStyle(b []byte) textStyle {
	return textStyle{
		bom:  bytes.HasPrefix(b, []byte{0xEF, 0xBB, 0xBF}),
		crlf: bytes.Contains(b, []byte("\r\n")),
	}
}

// restoreStyle reapplies the BOM and line endings the file had before
// formatting, so formatting never rewrites the project's EOL convention.
func restoreStyle(b []byte, s textStyle) []byte {
	if s.crlf {
		b = bytes.ReplaceAll(b, []byte("\r\n"), []byte("\n"))
		b = bytes.ReplaceAll(b, []byte("\n"), []byte("\r\n"))
	}
	if s.bom {
		b = append([]byte{0xEF, 0xBB, 0xBF}, b...)
	}
	return b
}

func stripBOM(b []byte) []byte {
	return bytes.TrimPrefix(b, []byte{0xEF, 0xBB, 0xBF})
}

func formatGoFile(path string) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return "format: gofmt failed: " + oneLine(err.Error())
	}
	style := sniffStyle(data)
	out, err := format.Source(stripBOM(data))
	if err != nil {
		return "format: gofmt failed: " + oneLine(err.Error())
	}
	return writeFormatResult(path, data, restoreStyle(out, style), "gofmt")
}

func formatJSONFile(path string) string {
	data, err := os.ReadFile(path)
	if err != nil {
		return "format: json failed: " + oneLine(err.Error())
	}
	body := stripBOM(data)
	if !json.Valid(body) {
		return "format: json skipped (invalid JSON)"
	}
	var buf bytes.Buffer
	if err := json.Indent(&buf, body, "", detectIndent(body)); err != nil {
		return "format: json failed: " + oneLine(err.Error())
	}
	return writeFormatResult(path, data, restoreStyle(buf.Bytes(), sniffStyle(data)), "json")
}

// detectIndent keeps the indentation the file already used (tabs or N spaces)
// and falls back to two spaces for compact JSON.
func detectIndent(b []byte) string {
	i := bytes.IndexByte(b, '\n')
	if i < 0 {
		return "  "
	}
	j := i + 1
	for j < len(b) && (b[j] == ' ' || b[j] == '\t') {
		j++
	}
	if j > i+1 {
		return string(b[i+1 : j])
	}
	return "  "
}

func writeFormatResult(path string, before, after []byte, name string) string {
	if bytes.Equal(before, after) {
		return "format: " + name + " (no changes)"
	}
	if err := writeFormatted(path, after); err != nil {
		return "format: " + name + " failed: " + oneLine(err.Error())
	}
	return "format: " + name + " applied"
}

func writeFormatted(path string, data []byte) error {
	perm := os.FileMode(0o644)
	if info, err := os.Stat(path); err == nil {
		perm = info.Mode().Perm()
	}
	return os.WriteFile(path, data, perm)
}

func formatWithPrettier(ctx context.Context, root, path string) string {
	if !hasLocalPrettier(root) {
		return "format: skipped (prettier not installed)"
	}
	npx, err := exec.LookPath("npx")
	if err != nil {
		return "format: skipped (npx not found)"
	}
	runCtx, cancel := context.WithTimeout(ctx, autoFormatTimeout)
	defer cancel()
	cmd := exec.CommandContext(runCtx, npx, "--no-install", "prettier", "--write", path)
	cmd.Dir = root
	out, err := cmd.CombinedOutput()
	if errors.Is(runCtx.Err(), context.DeadlineExceeded) {
		return "format: prettier timed out after 10s"
	}
	if err != nil {
		msg := oneLine(string(out))
		if msg == "" {
			msg = oneLine(err.Error())
		}
		return "format: prettier failed: " + msg
	}
	return "format: prettier applied"
}

func hasLocalPrettier(root string) bool {
	binDir := filepath.Join(root, "node_modules", ".bin")
	for _, name := range []string{"prettier", "prettier.cmd", "prettier.exe", "prettier.ps1"} {
		if info, err := os.Stat(filepath.Join(binDir, name)); err == nil && !info.IsDir() {
			return true
		}
	}
	info, err := os.Stat(filepath.Join(root, "node_modules", "prettier", "package.json"))
	return err == nil && !info.IsDir()
}

func oneLine(s string) string {
	s = strings.TrimSpace(s)
	if i := strings.IndexAny(s, "\r\n"); i >= 0 {
		s = strings.TrimSpace(s[:i])
	}
	if r := []rune(s); len(r) > 200 {
		s = string(r[:200]) + "..."
	}
	return s
}
