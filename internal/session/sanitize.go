package session

import (
	"regexp"

	"github.com/nemuio-o/createcode/internal/provider"
)

const redacted = "[REDACTED]"

// Known credential shapes redacted anywhere in text.
var secretPatterns = []*regexp.Regexp{
	regexp.MustCompile(`sk-[A-Za-z0-9_-]{16,}`),
	regexp.MustCompile(`AKIA[0-9A-Z]{16}`),
	regexp.MustCompile(`AIza[0-9A-Za-z_-]{35}`),
	regexp.MustCompile(`gh[pousr]_[A-Za-z0-9]{20,}`),
	regexp.MustCompile(`github_pat_[A-Za-z0-9_]{20,}`),
	regexp.MustCompile(`xox[baprs]-[A-Za-z0-9-]{10,}`),
}

// assignmentRE matches "key = value" for credential keys, with a value of at
// least 6 characters so short non-secrets (e.g. token=100) are left alone.
var assignmentRE = regexp.MustCompile(`(?i)(pass(word)?|passwd|secret|token|api[_-]?key|access[_-]?key|client[_-]?secret)(\s*[:=]\s*)("[^"]*"|'[^']*'|[^\s,;]{6,})`)

var bearerRE = regexp.MustCompile(`(?i)\bBearer\s+[A-Za-z0-9._~+/-]{8,}=*`)

// Redact replaces recognized secrets in text with a placeholder. It is
// best-effort: it targets common credential formats and key=value assignments,
// not every possible secret.
func Redact(text string) string {
	if text == "" {
		return text
	}
	for _, re := range secretPatterns {
		text = re.ReplaceAllString(text, redacted)
	}
	text = assignmentRE.ReplaceAllStringFunc(text, func(m string) string {
		loc := assignmentRE.FindStringSubmatchIndex(m)
		key := m[loc[2]:loc[3]]
		sep := m[loc[6]:loc[7]]
		value := m[loc[8]:loc[9]]
		quote := ""
		if len(value) >= 2 && (value[0] == '"' || value[0] == '\'') {
			quote = string(value[0])
		}
		return key + sep + quote + redacted + quote
	})
	text = bearerRE.ReplaceAllString(text, "Bearer "+redacted)
	return text
}

// SanitizeExport returns a sanitized copy of an export for sharing: secrets in
// the session title and in message content/tool arguments are redacted, and the
// session's working directory is cleared. The original is not modified.
func SanitizeExport(exp *Export) *Export {
	if exp == nil {
		return nil
	}
	out := &Export{Session: exp.Session}
	out.Session.Title = Redact(exp.Session.Title)
	out.Session.CWD = ""
	out.Messages = make([]provider.Message, len(exp.Messages))
	for i, m := range exp.Messages {
		nm := m
		nm.Content = Redact(m.Content)
		if len(m.ToolCalls) > 0 {
			nm.ToolCalls = make([]provider.ToolCall, len(m.ToolCalls))
			for j, tc := range m.ToolCalls {
				nt := tc
				nt.Function.Arguments = Redact(tc.Function.Arguments)
				nm.ToolCalls[j] = nt
			}
		}
		out.Messages[i] = nm
	}
	return out
}
