package tool

import (
	"bytes"
	"os"
	pathpkg "path"
	"path/filepath"
	"strings"
)

type editorConfig struct {
	EndOfLine          string
	InsertFinalNewline *bool
}

// loadEditorConfig resolves the settings that apply to an unknown file name in
// dir, so only [*] sections match. Use loadEditorConfigFor when the name is known.
func loadEditorConfig(dir string) editorConfig {
	return loadEditorConfigFor(dir, "")
}

func loadEditorConfigFor(dir, base string) editorConfig {
	type layer struct {
		cfg  editorConfig
		root bool
	}
	var layers []layer
	for cur := filepath.Clean(dir); ; cur = filepath.Dir(cur) {
		if cfg, root, ok := readEditorConfig(filepath.Join(cur, ".editorconfig"), base); ok {
			layers = append(layers, layer{cfg: cfg, root: root})
			if root {
				break
			}
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			break
		}
	}
	var out editorConfig
	for i := len(layers) - 1; i >= 0; i-- {
		if layers[i].cfg.EndOfLine != "" {
			out.EndOfLine = layers[i].cfg.EndOfLine
		}
		if v := layers[i].cfg.InsertFinalNewline; v != nil {
			val := *v
			out.InsertFinalNewline = &val
		}
	}
	return out
}

func readEditorConfig(p, base string) (editorConfig, bool, bool) {
	data, err := os.ReadFile(p)
	if err != nil {
		return editorConfig{}, false, false
	}
	var cfg editorConfig
	root := false
	inSection := false
	matched := true
	for i, raw := range strings.Split(string(data), "\n") {
		line := strings.TrimSuffix(raw, "\r")
		if i == 0 {
			line = strings.TrimPrefix(line, "\ufeff")
		}
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, ";") {
			continue
		}
		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
			inSection = true
			matched = matchEditorConfigSection(strings.TrimSpace(line[1:len(line)-1]), base)
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		key = strings.ToLower(strings.TrimSpace(key))
		value = strings.ToLower(strings.TrimSpace(value))
		if key == "root" && !inSection {
			root = value == "true"
			continue
		}
		if !matched {
			continue
		}
		switch key {
		case "end_of_line":
			if value == "lf" || value == "crlf" {
				cfg.EndOfLine = value
			}
		case "insert_final_newline":
			switch value {
			case "true":
				v := true
				cfg.InsertFinalNewline = &v
			case "false":
				v := false
				cfg.InsertFinalNewline = &v
			}
		}
	}
	return cfg, root, true
}

func matchEditorConfigSection(section, base string) bool {
	if base == "" {
		return section == "*"
	}
	for _, pattern := range expandBraces(section) {
		if ok, _ := pathpkg.Match(pattern, base); ok {
			return true
		}
	}
	return false
}

func expandBraces(pattern string) []string {
	open := strings.IndexByte(pattern, '{')
	if open < 0 {
		return []string{pattern}
	}
	close := strings.IndexByte(pattern[open:], '}')
	if close < 0 {
		return []string{pattern}
	}
	close += open
	var out []string
	for _, alt := range strings.Split(pattern[open+1:close], ",") {
		out = append(out, expandBraces(pattern[:open]+alt+pattern[close+1:])...)
	}
	return out
}

func applyEditorConfig(path string, existed bool, old []byte) error {
	cfg := loadEditorConfigFor(filepath.Dir(path), filepath.Base(path))
	if cfg.EndOfLine == "" && cfg.InsertFinalNewline == nil {
		return nil
	}
	if existed && !hasMixedEOL(old) {
		return nil
	}
	data, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	updated := data
	if cfg.EndOfLine != "" {
		updated = normalizeEOL(updated, cfg.EndOfLine)
	}
	if cfg.InsertFinalNewline != nil {
		updated = setFinalNewline(updated, *cfg.InsertFinalNewline, cfg.EndOfLine)
	}
	if bytes.Equal(updated, data) {
		return nil
	}
	return os.WriteFile(path, updated, 0o644)
}

func hasMixedEOL(b []byte) bool {
	crlf, bareLF, bareCR := false, false, false
	for i := 0; i < len(b); i++ {
		switch b[i] {
		case '\r':
			if i+1 < len(b) && b[i+1] == '\n' {
				crlf = true
				i++
			} else {
				bareCR = true
			}
		case '\n':
			bareLF = true
		}
	}
	kinds := 0
	if crlf {
		kinds++
	}
	if bareLF {
		kinds++
	}
	if bareCR {
		kinds++
	}
	return kinds > 1
}

func normalizeEOL(b []byte, eol string) []byte {
	s := strings.ReplaceAll(string(b), "\r\n", "\n")
	s = strings.ReplaceAll(s, "\r", "\n")
	if eol == "crlf" {
		s = strings.ReplaceAll(s, "\n", "\r\n")
	}
	return []byte(s)
}

func setFinalNewline(b []byte, insert bool, eol string) []byte {
	if !insert {
		return bytes.TrimRight(b, "\r\n")
	}
	if len(b) == 0 || b[len(b)-1] == '\n' {
		return b
	}
	sep := []byte("\n")
	switch {
	case eol == "crlf":
		sep = []byte("\r\n")
	case eol == "" && bytes.Contains(b, []byte("\r\n")):
		sep = []byte("\r\n")
	}
	return append(b, sep...)
}
