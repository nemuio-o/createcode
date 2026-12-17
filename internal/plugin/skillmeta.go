package plugin

import "strings"

// SkillMeta is what a SKILL.md says about itself before its text.
type SkillMeta struct {
	Name           string
	Description    string
	HasName        bool
	HasDescription bool
	Body           string
}

// ReadSkillMeta reads the name and description at the top of a SKILL.md. It
// takes the ways of writing them found in published skills, which are often not
// valid YAML: plain, quoted, folded over lines, or with a colon in the text.
// Fields below another key are not the skill's own.
func ReadSkillMeta(content string) SkillMeta {
	meta := SkillMeta{Body: content}
	if !strings.HasPrefix(content, "---") {
		return meta
	}
	rest := strings.TrimLeft(strings.TrimPrefix(content, "---"), "\r\n")
	end := strings.Index(rest, "\n---")
	if end < 0 {
		return meta
	}
	meta.Body = strings.TrimLeft(strings.TrimPrefix(rest[end:], "\n---"), "\r\n")
	lines := strings.Split(rest[:end], "\n")
	for i := 0; i < len(lines); i++ {
		line := strings.TrimRight(lines[i], "\r")
		if line == "" || line[0] == ' ' || line[0] == '\t' || line[0] == '#' {
			continue
		}
		key, value, ok := strings.Cut(line, ":")
		if !ok {
			continue
		}
		parts := []string{strings.TrimSpace(value)}
		if v := parts[0]; v != "" && (v[0] == '>' || v[0] == '|') && strings.Trim(v[1:], "+-0123456789 ") == "" {
			parts = nil
		}
		for i+1 < len(lines) && (strings.TrimSpace(lines[i+1]) == "" || lines[i+1][0] == ' ' || lines[i+1][0] == '\t') {
			i++
			if part := strings.TrimSpace(lines[i]); part != "" {
				parts = append(parts, part)
			}
		}
		text := unquote(strings.TrimSpace(strings.Join(parts, " ")))
		switch strings.TrimSpace(key) {
		case "name":
			meta.Name, meta.HasName = text, true
		case "description":
			meta.Description, meta.HasDescription = text, true
		}
	}
	return meta
}

func unquote(s string) string {
	if len(s) < 2 || s[0] != s[len(s)-1] {
		return s
	}
	switch s[0] {
	case '"':
		return strings.NewReplacer(`\"`, `"`, `\\`, `\`, `\n`, " ").Replace(s[1 : len(s)-1])
	case '\'':
		return strings.ReplaceAll(s[1:len(s)-1], "''", "'")
	}
	return s
}
