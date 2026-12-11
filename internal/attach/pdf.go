package attach

import (
	"bytes"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
)

const (
	maxPDFBytes      = 10 << 20
	maxPDFBatchBytes = 20 << 20
	maxPDFCount      = 4
)

// PDF is a validated PDF file read from the selected workspace. Name is kept
// as a relative display path; Data is returned only to the authenticated UI,
// which performs extraction in its bundled PDF.js worker.
type PDF struct {
	Path string
	Data []byte
}

// LoadPDFs reads PDFs without allowing path traversal or symlink escapes.
// Size and batch limits bound memory use before the browser parser receives the
// bytes. Text extraction and page count limits are enforced by the UI parser.
func LoadPDFs(root string, paths []string) ([]PDF, error) {
	if len(paths) > maxPDFCount {
		return nil, fmt.Errorf("attach at most %d PDF files at a time", maxPDFCount)
	}
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	realRoot := absRoot
	if r, err := filepath.EvalSymlinks(absRoot); err == nil {
		realRoot = r
	}
	out := make([]PDF, 0, len(paths))
	total := 0
	for _, path := range paths {
		if strings.TrimSpace(path) == "" {
			return nil, fmt.Errorf("empty PDF path")
		}
		abs := path
		if !filepath.IsAbs(abs) {
			abs = filepath.Join(absRoot, path)
		}
		abs = filepath.Clean(abs)
		rel, err := filepath.Rel(absRoot, abs)
		if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return nil, fmt.Errorf("PDF path %q escapes the workspace", path)
		}
		info, err := os.Stat(abs)
		if err != nil {
			return nil, fmt.Errorf("PDF %q: %w", path, err)
		}
		if info.IsDir() {
			return nil, fmt.Errorf("PDF %q is a directory", path)
		}
		if real, err := filepath.EvalSymlinks(abs); err == nil {
			realRel, err := filepath.Rel(realRoot, real)
			if err != nil || realRel == ".." || strings.HasPrefix(realRel, ".."+string(filepath.Separator)) {
				return nil, fmt.Errorf("PDF path %q escapes the workspace via a symlink", path)
			}
		}
		if info.Size() > maxPDFBytes {
			return nil, fmt.Errorf("PDF %q is too large: maximum %d MiB per file", path, maxPDFBytes/(1<<20))
		}
		if total+int(info.Size()) > maxPDFBatchBytes {
			return nil, fmt.Errorf("attached PDFs exceed the %d MiB total limit", maxPDFBatchBytes/(1<<20))
		}
		f, err := os.Open(abs)
		if err != nil {
			return nil, fmt.Errorf("PDF %q: %w", path, err)
		}
		data, readErr := io.ReadAll(io.LimitReader(f, maxPDFBytes+1))
		closeErr := f.Close()
		if readErr != nil {
			return nil, fmt.Errorf("PDF %q: %w", path, readErr)
		}
		if closeErr != nil {
			return nil, fmt.Errorf("PDF %q: %w", path, closeErr)
		}
		if len(data) > maxPDFBytes {
			return nil, fmt.Errorf("PDF %q is too large: maximum %d MiB per file", path, maxPDFBytes/(1<<20))
		}
		if !looksLikePDF(data) {
			return nil, fmt.Errorf("file %q is not a PDF document", path)
		}
		total += len(data)
		out = append(out, PDF{Path: path, Data: data})
	}
	return out, nil
}

func looksLikePDF(data []byte) bool {
	if len(data) < len("%PDF-") {
		return false
	}
	check := data
	if len(check) > 1024 {
		check = check[:1024]
	}
	return bytes.Contains(check, []byte("%PDF-"))
}
