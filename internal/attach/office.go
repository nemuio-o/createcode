package attach

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
)

const (
	maxOfficeArchiveBytes  = 20 << 20
	maxOfficeExpandedBytes = 32 << 20
	maxOfficeTextBytes     = 256 << 10
	maxOfficeFiles         = 8
)

// LoadOffice extracts plain text from bounded Office Open XML documents. It
// never extracts files to disk or evaluates macros, relationships, or objects.
func LoadOffice(root string, paths []string) ([]File, error) {
	if len(paths) > maxOfficeFiles {
		return nil, fmt.Errorf("at most %d Office documents can be attached", maxOfficeFiles)
	}
	absRoot, err := filepath.Abs(root)
	if err != nil {
		return nil, err
	}
	realRoot := absRoot
	if real, e := filepath.EvalSymlinks(absRoot); e == nil {
		realRoot = real
	}
	out := make([]File, 0, len(paths))
	for _, path := range paths {
		ext := strings.ToLower(filepath.Ext(path))
		if ext != ".docx" && ext != ".xlsx" && ext != ".pptx" {
			return nil, fmt.Errorf("include %q: supported Office formats are DOCX, XLSX, and PPTX (macro-enabled and legacy formats are not supported)", path)
		}
		abs := path
		if !filepath.IsAbs(abs) {
			abs = filepath.Join(absRoot, path)
		}
		abs = filepath.Clean(abs)
		if !insidePath(absRoot, abs) {
			return nil, fmt.Errorf("include path %q escapes the workspace", path)
		}
		info, err := os.Stat(abs)
		if err != nil {
			return nil, fmt.Errorf("include %q: %w", path, err)
		}
		if info.IsDir() || info.Size() > maxOfficeArchiveBytes {
			return nil, fmt.Errorf("include %q must be an Office file no larger than 20 MiB", path)
		}
		if real, err := filepath.EvalSymlinks(abs); err == nil && !insidePath(realRoot, real) {
			return nil, fmt.Errorf("include path %q escapes the workspace via a symlink", path)
		}
		f, err := os.Open(abs)
		if err != nil {
			return nil, fmt.Errorf("include %q: %w", path, err)
		}
		data, err := io.ReadAll(io.LimitReader(f, maxOfficeArchiveBytes+1))
		f.Close()
		if err != nil {
			return nil, fmt.Errorf("include %q: %w", path, err)
		}
		if len(data) > maxOfficeArchiveBytes {
			return nil, fmt.Errorf("include %q exceeds the 20 MiB Office file limit", path)
		}
		file, err := OfficeFromBytes(path, data)
		if err != nil {
			return nil, err
		}
		out = append(out, file)
	}
	return out, nil
}

func insidePath(root, path string) bool {
	rel, err := filepath.Rel(root, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

// OfficeFromBytes extracts an Office Open XML document from a bounded upload.
func OfficeFromBytes(name string, data []byte) (File, error) {
	ext := strings.ToLower(filepath.Ext(name))
	if ext != ".docx" && ext != ".xlsx" && ext != ".pptx" {
		return File{}, fmt.Errorf("%s: supported Office formats are DOCX, XLSX, and PPTX", name)
	}
	if len(data) > maxOfficeArchiveBytes {
		return File{}, fmt.Errorf("%s exceeds the 20 MiB Office file limit", name)
	}
	reader, err := zip.NewReader(bytes.NewReader(data), int64(len(data)))
	if err != nil {
		return File{}, fmt.Errorf("%s is not a valid Office Open XML archive", name)
	}
	text, err := extractOfficeText(reader, ext)
	if err != nil {
		return File{}, fmt.Errorf("extract %q: %w", name, err)
	}
	return File{Path: filepath.Base(name), Content: text}, nil
}

func extractOfficeText(reader *zip.Reader, ext string) (string, error) {
	files := make(map[string]*zip.File, len(reader.File))
	var expanded uint64
	if len(reader.File) > 4096 {
		return "", fmt.Errorf("Office archive contains too many entries")
	}
	for _, file := range reader.File {
		if file.FileInfo().IsDir() {
			continue
		}
		if file.UncompressedSize64 > maxOfficeExpandedBytes || expanded+file.UncompressedSize64 > maxOfficeExpandedBytes {
			return "", fmt.Errorf("Office archive expands beyond 32 MiB")
		}
		expanded += file.UncompressedSize64
		files[file.Name] = file
	}
	var names []string
	switch ext {
	case ".docx":
		names = []string{"word/document.xml"}
	case ".pptx":
		for name := range files {
			if strings.HasPrefix(name, "ppt/slides/slide") && strings.HasSuffix(name, ".xml") {
				names = append(names, name)
			}
		}
		if len(names) > 256 {
			return "", fmt.Errorf("presentation contains more than 256 slides")
		}
		sort.Slice(names, func(i, j int) bool { return slideNumber(names[i]) < slideNumber(names[j]) })
	case ".xlsx":
		shared := []string(nil)
		if file := files["xl/sharedStrings.xml"]; file != nil {
			var err error
			shared, err = readSharedStrings(file)
			if err != nil {
				return "", err
			}
		}
		var sheets []string
		for name := range files {
			if strings.HasPrefix(name, "xl/worksheets/sheet") && strings.HasSuffix(name, ".xml") {
				sheets = append(sheets, name)
			}
		}
		if len(sheets) > 256 {
			return "", fmt.Errorf("workbook contains more than 256 worksheets")
		}
		sort.Slice(sheets, func(i, j int) bool { return sheetNumber(sheets[i]) < sheetNumber(sheets[j]) })
		var b strings.Builder
		for _, name := range sheets {
			values, err := readSheetValues(files[name], shared)
			if err != nil {
				return "", err
			}
			if b.Len() > 0 {
				b.WriteString("\n")
			}
			b.WriteString(values)
			if b.Len() > maxOfficeTextBytes {
				return "", fmt.Errorf("extracted Office text exceeds 256 KiB")
			}
		}
		return strings.TrimSpace(b.String()), nil
	}
	var b strings.Builder
	for _, name := range names {
		file := files[name]
		if file == nil {
			continue
		}
		text, err := readXMLText(file)
		if err != nil {
			return "", err
		}
		if b.Len() > 0 {
			b.WriteString("\n")
		}
		b.WriteString(text)
		if b.Len() > maxOfficeTextBytes {
			return "", fmt.Errorf("extracted Office text exceeds 256 KiB")
		}
	}
	if b.Len() == 0 {
		return "", fmt.Errorf("expected document content was not found")
	}
	return strings.TrimSpace(b.String()), nil
}

func readXMLText(file *zip.File) (string, error) {
	r, err := file.Open()
	if err != nil {
		return "", err
	}
	defer r.Close()
	limited := &io.LimitedReader{R: r, N: 4<<20 + 1}
	decoder := xml.NewDecoder(limited)
	var b strings.Builder
	for {
		token, err := decoder.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return "", fmt.Errorf("invalid Office XML: %w", err)
		}
		if text, ok := token.(xml.CharData); ok {
			value := strings.TrimSpace(string(text))
			if value != "" {
				if b.Len() > 0 {
					b.WriteByte(' ')
				}
				b.WriteString(value)
			}
		}
		if b.Len() > maxOfficeTextBytes {
			return "", fmt.Errorf("extracted Office text exceeds 256 KiB")
		}
	}
	if limited.N == 0 {
		return "", fmt.Errorf("Office XML part exceeds 4 MiB")
	}
	return strings.TrimSpace(b.String()), nil
}

func readSheetValues(file *zip.File, shared []string) (string, error) {
	r, err := file.Open()
	if err != nil {
		return "", err
	}
	defer r.Close()
	limited := &io.LimitedReader{R: r, N: 4<<20 + 1}
	decoder := xml.NewDecoder(limited)
	var b strings.Builder
	cellType, value := "", ""
	inCell, inValue, inInlineText := false, false, false
	for {
		token, err := decoder.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return "", fmt.Errorf("invalid worksheet XML: %w", err)
		}
		switch item := token.(type) {
		case xml.StartElement:
			if item.Name.Local == "c" {
				inCell = true
				cellType = ""
				value = ""
				for _, a := range item.Attr {
					if a.Name.Local == "t" {
						cellType = a.Value
					}
				}
			}
			if inCell && item.Name.Local == "v" {
				inValue = true
			}
			if inCell && cellType == "inlineStr" && item.Name.Local == "t" {
				inInlineText = true
			}
		case xml.CharData:
			if inCell && (inValue || inInlineText) {
				value += string(item)
			}
		case xml.EndElement:
			if item.Name.Local == "v" {
				inValue = false
			}
			if item.Name.Local == "t" {
				inInlineText = false
			}
			if item.Name.Local == "c" && inCell {
				inCell = false
				text := strings.TrimSpace(value)
				if cellType == "s" {
					text = sharedStringAt(shared, text)
				}
				if text != "" {
					if b.Len() > 0 {
						b.WriteString("\t")
					}
					b.WriteString(text)
				}
				if b.Len() > maxOfficeTextBytes {
					return "", fmt.Errorf("extracted Office text exceeds 256 KiB")
				}
			}
			if item.Name.Local == "row" && b.Len() > 0 {
				b.WriteByte('\n')
			}
		}
	}
	if limited.N == 0 {
		return "", fmt.Errorf("worksheet XML part exceeds 4 MiB")
	}
	return b.String(), nil
}

func sharedStringAt(shared []string, indexText string) string {
	index := 0
	if _, err := fmt.Sscanf(indexText, "%d", &index); err != nil || index < 0 {
		return ""
	}
	if index >= len(shared) {
		return ""
	}
	return shared[index]
}

func readSharedStrings(file *zip.File) ([]string, error) {
	r, err := file.Open()
	if err != nil {
		return nil, err
	}
	defer r.Close()
	limited := &io.LimitedReader{R: r, N: 4<<20 + 1}
	decoder := xml.NewDecoder(limited)
	var values []string
	var current strings.Builder
	inString := false
	for {
		token, err := decoder.Token()
		if err == io.EOF {
			break
		}
		if err != nil {
			return nil, fmt.Errorf("invalid shared strings XML: %w", err)
		}
		switch item := token.(type) {
		case xml.StartElement:
			if item.Name.Local == "si" {
				inString = true
				current.Reset()
			}
		case xml.CharData:
			if inString {
				current.Write([]byte(item))
			}
		case xml.EndElement:
			if item.Name.Local == "si" && inString {
				values = append(values, strings.TrimSpace(current.String()))
				inString = false
				if len(values) > 200000 {
					return nil, fmt.Errorf("workbook has too many shared strings")
				}
			}
		}
	}
	if limited.N == 0 {
		return nil, fmt.Errorf("shared strings XML part exceeds 4 MiB")
	}
	return values, nil
}

func slideNumber(name string) int { return trailingNumber(name, "ppt/slides/slide", ".xml") }
func sheetNumber(name string) int { return trailingNumber(name, "xl/worksheets/sheet", ".xml") }
func trailingNumber(name, prefix, suffix string) int {
	var n int
	_, _ = fmt.Sscanf(strings.TrimSuffix(strings.TrimPrefix(name, prefix), suffix), "%d", &n)
	return n
}
