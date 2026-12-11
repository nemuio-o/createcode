package audit

import (
	"fmt"
	"strconv"
	"strings"
)

// parseYAML decodes the small YAML subset used by audit specs. It intentionally
// supports only the Spec shape (goal plus a list of checks) so no external YAML
// dependency is needed. Both flow sequences ([a, b]) and block sequences
// (one item per "- value" line) are accepted for command.
func parseYAML(data []byte) (Spec, error) {
	text := strings.ReplaceAll(string(data), "\r\n", "\n")
	text = strings.ReplaceAll(text, "\r", "\n")
	text = strings.TrimPrefix(text, "\ufeff")
	lines := strings.Split(text, "\n")

	var spec Spec
	inChecks := false
	checksIndent := 0
	curIdx := -1
	commandIndent := -1

	for i, raw := range lines {
		raw = strings.TrimRight(raw, " \t")
		trimmed := strings.TrimSpace(raw)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") || trimmed == "---" || trimmed == "..." {
			continue
		}
		indent := leadingSpaces(raw)
		if indent < 0 {
			return Spec{}, fmt.Errorf("line %d: tabs are not supported for indentation", i+1)
		}
		content := stripYAMLComment(raw[indent:])
		content = strings.TrimRight(content, " \t")
		if content == "" {
			continue
		}

		if commandIndent >= 0 {
			if indent >= commandIndent && (content == "-" || strings.HasPrefix(content, "- ")) {
				value := strings.TrimSpace(strings.TrimPrefix(content, "-"))
				spec.Checks[curIdx].Command = append(spec.Checks[curIdx].Command, yamlScalar(value))
				continue
			}
			commandIndent = -1
		}

		if inChecks && (indent < checksIndent || (indent == checksIndent && !strings.HasPrefix(content, "-"))) {
			inChecks = false
			curIdx = -1
		}
		if !inChecks {
			key, value, ok := yamlKeyValue(content)
			if !ok {
				return Spec{}, fmt.Errorf("line %d: expected 'key: value'", i+1)
			}
			switch key {
			case "goal":
				spec.Goal = yamlScalar(value)
			case "checks":
				if value != "" && value != "[]" {
					return Spec{}, fmt.Errorf("line %d: checks must be a block sequence", i+1)
				}
				inChecks = true
				checksIndent = indent
			}
			continue
		}

		if strings.HasPrefix(content, "-") {
			spec.Checks = append(spec.Checks, Check{})
			curIdx = len(spec.Checks) - 1
			rest := strings.TrimSpace(strings.TrimPrefix(content, "-"))
			if rest == "" {
				continue
			}
			key, value, ok := yamlKeyValue(rest)
			if !ok {
				return Spec{}, fmt.Errorf("line %d: expected a check field", i+1)
			}
			if err := setYAMLCheckField(&spec, curIdx, key, value, indent, &commandIndent); err != nil {
				return Spec{}, fmt.Errorf("line %d: %w", i+1, err)
			}
			continue
		}

		if curIdx < 0 {
			return Spec{}, fmt.Errorf("line %d: check field outside a check", i+1)
		}
		key, value, ok := yamlKeyValue(content)
		if !ok {
			return Spec{}, fmt.Errorf("line %d: expected 'key: value'", i+1)
		}
		if err := setYAMLCheckField(&spec, curIdx, key, value, indent, &commandIndent); err != nil {
			return Spec{}, fmt.Errorf("line %d: %w", i+1, err)
		}
	}

	for i := range spec.Checks {
		if len(spec.Checks[i].Command) == 0 {
			return Spec{}, fmt.Errorf("check %d has no command", i+1)
		}
	}
	return spec, nil
}

func setYAMLCheckField(spec *Spec, index int, key, value string, indent int, commandIndent *int) error {
	check := &spec.Checks[index]
	switch key {
	case "name":
		check.Name = yamlScalar(value)
	case "cwd":
		check.Cwd = yamlScalar(value)
	case "command":
		switch {
		case value == "":
			*commandIndent = indent
		case strings.HasPrefix(strings.TrimSpace(value), "["):
			items, err := yamlFlowSequence(value)
			if err != nil {
				return err
			}
			check.Command = items
		default:
			shell := ShellCheck(check.Name, yamlScalar(value))
			check.Command = shell.Command
		}
	case "expect_exit":
		n, err := strconv.Atoi(yamlScalar(value))
		if err != nil {
			return fmt.Errorf("expect_exit must be an integer: %w", err)
		}
		check.ExpectExit = n
	case "timeout_sec":
		n, err := strconv.Atoi(yamlScalar(value))
		if err != nil {
			return fmt.Errorf("timeout_sec must be an integer: %w", err)
		}
		check.TimeoutSec = n
	}
	return nil
}

func yamlKeyValue(s string) (string, string, bool) {
	inSingle, inDouble := false, false
	for i, r := range s {
		switch r {
		case '\'':
			if !inDouble {
				inSingle = !inSingle
			}
		case '"':
			if !inSingle {
				inDouble = !inDouble
			}
		case ':':
			if inSingle || inDouble {
				continue
			}
			key := strings.TrimSpace(s[:i])
			if key == "" {
				return "", "", false
			}
			return key, strings.TrimSpace(s[i+1:]), true
		}
	}
	return "", "", false
}

func yamlFlowSequence(s string) ([]string, error) {
	value := strings.TrimSpace(s)
	if !strings.HasPrefix(value, "[") || !strings.HasSuffix(value, "]") {
		return nil, fmt.Errorf("command must be a sequence")
	}
	inner := strings.TrimSpace(value[1 : len(value)-1])
	if inner == "" {
		return []string{}, nil
	}
	var out []string
	var current strings.Builder
	inSingle, inDouble := false, false
	for _, r := range inner {
		switch r {
		case '\'':
			if !inDouble {
				inSingle = !inSingle
			}
			current.WriteRune(r)
		case '"':
			if !inSingle {
				inDouble = !inDouble
			}
			current.WriteRune(r)
		case ',':
			if inSingle || inDouble {
				current.WriteRune(r)
				continue
			}
			item := yamlScalar(current.String())
			if item == "" {
				return nil, fmt.Errorf("command contains an empty item")
			}
			out = append(out, item)
			current.Reset()
		default:
			current.WriteRune(r)
		}
	}
	if inSingle || inDouble {
		return nil, fmt.Errorf("unterminated quote in command")
	}
	item := yamlScalar(current.String())
	if item == "" {
		return nil, fmt.Errorf("command contains an empty item")
	}
	return append(out, item), nil
}

func leadingSpaces(s string) int {
	count := 0
	for _, r := range s {
		switch r {
		case ' ':
			count++
		case '\t':
			return -1
		default:
			return count
		}
	}
	return count
}

func stripYAMLComment(s string) string {
	inSingle, inDouble := false, false
	for i, r := range s {
		switch r {
		case '\'':
			if !inDouble {
				inSingle = !inSingle
			}
		case '"':
			if !inSingle {
				inDouble = !inDouble
			}
		case '#':
			if inSingle || inDouble {
				continue
			}
			if i == 0 || s[i-1] == ' ' || s[i-1] == '\t' {
				return s[:i]
			}
		}
	}
	return s
}

func yamlScalar(s string) string {
	value := strings.TrimSpace(s)
	if value == "" || value == "null" || value == "~" {
		return ""
	}
	if len(value) >= 2 && value[0] == '\'' && value[len(value)-1] == '\'' {
		return strings.ReplaceAll(value[1:len(value)-1], "''", "'")
	}
	if len(value) >= 2 && value[0] == '"' && value[len(value)-1] == '"' {
		if unquoted, err := strconv.Unquote(value); err == nil {
			return unquoted
		}
		return value[1 : len(value)-1]
	}
	return value
}
