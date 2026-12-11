package share

import (
	"regexp"
	"strings"

	"github.com/nemuio-o/createcode/internal/session"
)

const redacted = "[REDACTED]"

// credentialRE matches a credential assignment or header. The value runs to
// the end of the line, a comma, semicolon, or closing brace so headers such as
// "Authorization: Bearer abc" are masked as a whole.
var credentialRE = regexp.MustCompile(`(?i)(["']?)([A-Za-z][A-Za-z0-9_.-]*)(["']?)(\s*[:=]\s*)("(?:[^"\\]|\\.)*"|'[^']*'|[^\r\n,;}]+)`)

// MaskText redacts known credential shapes and any value whose key looks like a
// secret: *_KEY, TOKEN, PASSWORD, SECRET, or Authorization.
func MaskText(text string) string {
	if text == "" {
		return text
	}
	return maskCredentials(session.Redact(text))
}

func maskCredentials(text string) string {
	return credentialRE.ReplaceAllStringFunc(text, func(match string) string {
		index := credentialRE.FindStringSubmatchIndex(match)
		if len(index) < 12 {
			return match
		}
		key := match[index[4]:index[5]]
		if !sensitiveKey(key) {
			return match
		}
		open := match[index[2]:index[3]]
		closeQuote := match[index[6]:index[7]]
		sep := match[index[8]:index[9]]
		value := match[index[10]:index[11]]
		quote := ""
		if len(value) >= 1 && (value[0] == '"' || value[0] == '\'') {
			quote = string(value[0])
		}
		return open + key + closeQuote + sep + quote + redacted + quote
	})
}

func sensitiveKey(name string) bool {
	upper := strings.ToUpper(strings.TrimSpace(name))
	if upper == "KEY" {
		return true
	}
	if strings.HasSuffix(upper, "_KEY") || strings.HasSuffix(upper, "-KEY") {
		return true
	}
	for _, marker := range []string{"TOKEN", "PASSWORD", "PASSWD", "SECRET", "AUTHORIZATION"} {
		if strings.Contains(upper, marker) {
			return true
		}
	}
	return false
}
