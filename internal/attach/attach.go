// Package attach loads external files into an agent prompt, confined to the
// workspace root.
package attach

import (
	"bytes"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"unicode"
	"unicode/utf8"
)

const maxTextFileBytes = 1 << 20

// File is one included file.
type File struct {
	Path    string
	Content string
}

// Load reads each path (relative to root unless absolute), refusing paths that
// escape root, missing files, and directories.
func Load(root string, paths []string) ([]File, error) {
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	realRoot := absRoot
	if r, err := filepath.EvalSymlinks(absRoot); err == nil {
		realRoot = r
	}
	out := make([]File, 0, len(paths))
	for _, p := range paths {
		if strings.TrimSpace(p) == "" {
			return nil, fmt.Errorf("empty include path")
		}
		abs := p
		if !filepath.IsAbs(abs) {
			abs = filepath.Join(absRoot, p)
		}
		abs = filepath.Clean(abs)
		rel, rerr := filepath.Rel(absRoot, abs)
		if rerr != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return nil, fmt.Errorf("include path %q escapes the workspace", p)
		}
		info, serr := os.Stat(abs)
		if serr != nil {
			return nil, fmt.Errorf("include %q: %w", p, serr)
		}
		if info.IsDir() {
			return nil, fmt.Errorf("include %q is a directory", p)
		}
		// Reject escapes via an existing symlink/junction leaving the workspace.
		if real, err := filepath.EvalSymlinks(abs); err == nil {
			if relReal, err := filepath.Rel(realRoot, real); err != nil || relReal == ".." || strings.HasPrefix(relReal, ".."+string(filepath.Separator)) {
				return nil, fmt.Errorf("include path %q escapes the workspace via a symlink", p)
			}
		}
		if info.Size() > maxTextFileBytes {
			return nil, fmt.Errorf("include %q is too large: text and code attachments are limited to %d MiB", p, maxTextFileBytes/(1<<20))
		}
		f, rerr := os.Open(abs)
		if rerr != nil {
			return nil, fmt.Errorf("include %q: %w", p, rerr)
		}
		b, rerr := io.ReadAll(io.LimitReader(f, maxTextFileBytes+1))
		f.Close()
		if rerr != nil {
			return nil, fmt.Errorf("include %q: %w", p, rerr)
		}
		switch strings.ToLower(filepath.Ext(p)) {
		case ".pdf":
			return nil, fmt.Errorf("include %q is a PDF; PDF text extraction is not supported yet", p)
		case ".doc", ".docx", ".xls", ".xlsx", ".ppt", ".pptx", ".odt", ".ods", ".odp":
			return nil, fmt.Errorf("include %q is an Office document; document extraction is not supported yet", p)
		}
		if len(b) > maxTextFileBytes || bytes.IndexByte(b, 0) >= 0 || !utf8.Valid(b) {
			return nil, fmt.Errorf("include %q is not a supported text or code file; attach images as images", p)
		}
		for _, r := range string(b) {
			if unicode.IsControl(r) && r != '\n' && r != '\r' && r != '\t' && r != '\f' {
				return nil, fmt.Errorf("include %q is not a supported text or code file", p)
			}
		}
		contentType, _, _ := strings.Cut(http.DetectContentType(b), ";")
		if !strings.HasPrefix(contentType, "text/") && contentType != "application/json" && contentType != "application/xml" && contentType != "application/javascript" {
			return nil, fmt.Errorf("include %q is not a supported text or code file (detected %s)", p, contentType)
		}
		out = append(out, File{Path: p, Content: string(b)})
	}
	return out, nil
}

// Render appends the included files to the prompt as fenced blocks.
func Render(prompt string, files []File) string {
	if len(files) == 0 {
		return prompt
	}
	var b strings.Builder
	b.WriteString(strings.TrimRight(prompt, "\n"))
	b.WriteString("\n\n")
	for _, f := range files {
		fmt.Fprintf(&b, "### Included: %s\n```\n%s\n```\n", f.Path, strings.TrimRight(f.Content, "\n"))
	}
	return strings.TrimRight(b.String(), "\n")
}
