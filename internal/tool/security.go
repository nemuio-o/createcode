package tool

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"

	"github.com/nemuio-o/createcode/internal/gitops"
)

// SecurityTool scans for common hardcoded-secret patterns, either the whole
// workspace or (with diff=true) only the changes in the git working diff. It is
// read-only and never echoes a matched value (the finding is redacted).
type SecurityTool struct{ WS *Workspace }

func (SecurityTool) Name() string { return "security" }
func (SecurityTool) Description() string {
	return "Scan for hardcoded secrets (private keys, cloud/API tokens, credentials). {diff: true} scans only the git working diff. Reports path:line and rule with the value redacted."
}
func (SecurityTool) RequiresApproval() bool { return false }
func (SecurityTool) Parameters() json.RawMessage {
	return json.RawMessage(`{"type":"object","properties":{"path":{"type":"string"},"diff":{"type":"boolean"}}}`)
}

type secretRule struct {
	name string
	re   *regexp.Regexp
}

var secretRules = []secretRule{
	{"private-key", regexp.MustCompile(`-----BEGIN [A-Z ]*PRIVATE KEY-----`)},
	{"aws-access-key", regexp.MustCompile(`\bAKIA[0-9A-Z]{16}\b`)},
	{"google-api-key", regexp.MustCompile(`\bAIza[0-9A-Za-z_\-]{35}\b`)},
	{"slack-token", regexp.MustCompile(`\bxox[baprs]-[0-9A-Za-z-]{10,}\b`)},
	{"github-token", regexp.MustCompile(`\bgh[pousr]_[0-9A-Za-z]{36,}\b`)},
	{"credential-assignment", regexp.MustCompile(`(?i)(api[_-]?key|secret|token|password|passwd|access[_-]?key)\s*[:=]\s*["']?[0-9A-Za-z_\-]{16,}`)},
}

func (t SecurityTool) Run(ctx context.Context, raw json.RawMessage) (Result, error) {
	var a struct {
		Path string `json:"path"`
		Diff bool   `json:"diff"`
	}
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &a); err != nil {
			return Result{}, err
		}
	}
	if a.Diff {
		return t.scanDiff(ctx)
	}
	root := t.WS.Root
	if strings.TrimSpace(a.Path) != "" {
		var err error
		root, err = t.WS.Resolve(a.Path)
		if err != nil {
			return Result{}, err
		}
	}
	var findings []string
	_ = filepath.WalkDir(root, func(p string, d os.DirEntry, err error) error {
		if err != nil {
			return nil
		}
		if d.IsDir() {
			if d.Name() == ".git" {
				return filepath.SkipDir
			}
			return nil
		}
		rel, _ := filepath.Rel(t.WS.Root, p)
		rel = filepath.ToSlash(rel)
		if t.WS.denied(rel) {
			return nil
		}
		data, err := os.ReadFile(p)
		if err != nil || bytesLooksBinary(data) {
			return nil
		}
		for i, line := range strings.Split(string(data), "\n") {
			if rule, loc, ok := matchSecret(line); ok {
				findings = append(findings, fmt.Sprintf("%s:%d: %s: %s", rel, i+1, rule.name, redact(line, loc)))
				if len(findings) >= 200 {
					return filepath.SkipAll
				}
			}
		}
		return nil
	})
	if len(findings) == 0 {
		return Result{Title: "security", Output: "no secret patterns found"}, nil
	}
	return Result{Title: "security", Output: strings.Join(findings, "\n")}, nil
}

// scanDiff scans only added lines of the staged and unstaged git diff.
func (t SecurityTool) scanDiff(ctx context.Context) (Result, error) {
	if !gitops.IsRepo(ctx, t.WS.Root) {
		return Result{}, fmt.Errorf("%s is not a git repository", t.WS.Root)
	}
	var b strings.Builder
	for _, staged := range []bool{false, true} {
		out, err := gitops.Diff(ctx, t.WS.Root, staged)
		if err != nil {
			return Result{}, err
		}
		b.WriteString(out)
	}
	findings := scanDiffText(b.String())
	if len(findings) == 0 {
		return Result{Title: "security", Output: "no secret patterns in the diff"}, nil
	}
	return Result{Title: "security", Output: strings.Join(findings, "\n")}, nil
}

func scanDiffText(diff string) []string {
	var out []string
	file := ""
	for _, line := range strings.Split(diff, "\n") {
		switch {
		case strings.HasPrefix(line, "+++ b/"):
			file = strings.TrimPrefix(line, "+++ b/")
			continue
		case strings.HasPrefix(line, "+++ "):
			file = strings.TrimSpace(strings.TrimPrefix(line, "+++ "))
			continue
		case len(line) == 0 || line[0] != '+' || strings.HasPrefix(line, "+++"):
			continue
		}
		content := line[1:]
		if rule, loc, ok := matchSecret(content); ok {
			out = append(out, fmt.Sprintf("%s: %s: %s", file, rule.name, redact(content, loc)))
			if len(out) >= 200 {
				return out
			}
		}
	}
	return out
}

func matchSecret(line string) (secretRule, []int, bool) {
	for _, rule := range secretRules {
		if loc := rule.re.FindStringIndex(line); loc != nil {
			return rule, loc, true
		}
	}
	return secretRule{}, nil, false
}

func redact(line string, loc []int) string {
	return strings.TrimSpace(line[:loc[0]] + "[redacted]" + line[loc[1]:])
}

// secretHit is one secret-pattern match on a line of file content. The matched
// value is kept only for comparison with the previous content and must never be
// written to an error message or log.
type secretHit struct {
	line  int
	rule  string
	value string
}

// findSecretHits returns every secret-pattern match in text, with the line
// number (1-based) and the rule name.
func findSecretHits(text string) []secretHit {
	var out []secretHit
	for i, line := range strings.Split(text, "\n") {
		if rule, loc, ok := matchSecret(line); ok {
			out = append(out, secretHit{line: i + 1, rule: rule.name, value: line[loc[0]:loc[1]]})
		}
	}
	return out
}

// checkNoNewSecret refuses updated content that adds a value matching a secret
// pattern which was not already present in old. A secret line that already
// existed is left alone, so a normal edit around it still succeeds. The message
// names the rule and the line only; the value itself is never echoed.
func checkNoNewSecret(displayPath string, old, updated []byte) error {
	if len(updated) == 0 {
		return nil
	}
	oldText := string(old)
	for _, hit := range findSecretHits(string(updated)) {
		if hit.value != "" && strings.Contains(oldText, hit.value) {
			continue
		}
		return fmt.Errorf("refused to write %s: line %d matches secret rule %q. "+
			"Keep the value out of the file: put it in an environment variable or a git-ignored file and reference it instead (the value is not shown)",
			displayPath, hit.line, hit.rule)
	}
	return nil
}

// MaskSecrets replaces every secret-pattern value in text with a fixed marker,
// so text that may contain a credential can be shown or sent to a client
// safely. It is the exported form of the shared matcher used by the tools.
func MaskSecrets(text string) string { return scrubSecretValues(text) }

// CheckNoNewSecret refuses content that adds a value matching a secret pattern
// which was not already present in old. The value itself is never echoed. It is
// the exported form of the write guard used by the write and replace tools.
func CheckNoNewSecret(displayPath string, old, updated []byte) error {
	return checkNoNewSecret(displayPath, old, updated)
}

// scrubSecretValues replaces every secret-pattern value in text with a fixed
// marker, so tool output that may contain a credential (wrangler logs, rows) is
// safe to show.
func scrubSecretValues(text string) string {
	if text == "" {
		return ""
	}
	for _, rule := range secretRules {
		text = rule.re.ReplaceAllString(text, "[redacted "+rule.name+"]")
	}
	return text
}
