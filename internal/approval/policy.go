package approval

import (
	"context"
	"encoding/json"
	"os"
	"path"
	"path/filepath"
	"strings"
	"unicode"

	"github.com/nemuio-o/createcode/internal/workspacetrust"
)

// Policy wraps a base Approver with explicit allow/deny tool lists and
// path-scoped deny globs. A denied tool — or a tool whose target path matches a
// denied path glob — is always rejected (even when the base would auto-approve
// it); an allowed tool is always accepted (skipping the base's prompt); any other
// tool is delegated to the base approver. Deny is the stronger, fail-safe rule.
type Policy struct {
	base      Approver
	allow     map[string]bool
	deny      map[string]bool
	allowPats []string
	denyPats  []string
	askPats   []string
	denyPaths []string
	allowCMDs []string
	denyCMDs  []string
	// restricted is true when the workspace is not trusted (Restricted Mode).
	// Classify mode then refuses to auto-run code that builds or executes the
	// repository.
	restricted bool
}

// Restricted reports whether the policy runs in Restricted Mode (an untrusted
// workspace). It is nil-safe and returns false for a nil policy.
func (p *Policy) Restricted() bool {
	return p != nil && p.restricted
}

// Decision is the outcome of a policy rule for one tool call.
type Decision int

const (
	// DecisionDefer means no rule matched; the tool's RequiresApproval and the
	// base approver decide.
	DecisionDefer Decision = iota
	DecisionAllow
	DecisionAsk
	DecisionDeny
	// DecisionSandboxAllow lets a boundary-tier call run without a prompt in
	// sandbox mode. Unlike DecisionAllow it is not an explicit user rule, so
	// the agent's repeated-call guard still applies.
	DecisionSandboxAllow
)

// NewPolicy builds a Policy over base with the given allow/deny tool names.
func NewPolicy(base Approver, allow, deny []string) *Policy {
	p := &Policy{base: base, allow: map[string]bool{}, deny: map[string]bool{}}
	for _, n := range allow {
		p.addAllow(n)
	}
	for _, n := range deny {
		p.addDeny(n)
	}
	return p
}

// Decide reports the explicit decision for a tool call. Deny beats ask, ask
// beats allow, so an explicit ask cannot be bypassed by a broader allow glob.
func (p *Policy) Decide(tool string, args json.RawMessage) Decision {
	if p == nil {
		return DecisionDefer
	}
	if p.DeniedCall(tool, args) {
		return DecisionDeny
	}
	if matchTool(p.askPats, tool) {
		return DecisionAsk
	}
	if p.allowed(tool) {
		return DecisionAllow
	}
	if len(p.allowCMDs) > 0 {
		if cmd := argCommand(args); cmd != "" && matchAnyAllowCommand(p.allowCMDs, cmd) {
			return DecisionAllow
		}
	}
	return DecisionDefer
}

func (p *Policy) Approve(ctx context.Context, tool string, args json.RawMessage) (bool, error) {
	return p.ApproveWithReason(ctx, tool, args, "")
}

func (p *Policy) ApproveWithReason(ctx context.Context, tool string, args json.RawMessage, reasonCode string) (bool, error) {
	if p == nil {
		return false, nil
	}
	switch p.Decide(tool, args) {
	case DecisionDeny:
		return false, nil
	case DecisionAllow:
		return true, nil
	case DecisionAsk:
		reasonCode = ReasonExplicitPolicyAsk
	}
	if p.base == nil {
		return false, nil
	}
	if reasoned, ok := p.base.(ReasonedApprover); ok && reasonCode != "" {
		return reasoned.ApproveWithReason(ctx, tool, args, reasonCode)
	}
	return p.base.Approve(ctx, tool, args)
}

// DeniedCall reports whether a tool call is refused by the tool deny list or a
// path-scoped deny glob. It is consulted for EVERY tool — including ones that do
// not otherwise require approval (read/grep/glob/task/verify) — so the policy
// cannot be bypassed via a read-only tool.
func (p *Policy) DeniedCall(tool string, args json.RawMessage) bool {
	if p == nil {
		return false
	}
	if p.denied(tool) {
		return true
	}
	if len(p.denyPaths) > 0 {
		if path := argPath(args); path != "" {
			for _, pat := range p.denyPaths {
				if MatchPath(pat, path) {
					return true
				}
			}
		}
	}
	if len(p.denyCMDs) > 0 {
		if cmd := argCommand(args); cmd != "" && matchAnyCommand(p.denyCMDs, cmd) {
			return true
		}
	}
	return false
}

// argCommand extracts a "command" argument from a tool call (the bash tool), if
// present.
func argCommand(args json.RawMessage) string {
	if len(args) == 0 {
		return ""
	}
	var a struct {
		Command string `json:"command"`
	}
	if err := json.Unmarshal(args, &a); err != nil {
		return ""
	}
	return strings.TrimSpace(a.Command)
}

func matchAnyCommand(patterns []string, cmd string) bool {
	segs := commandSegments(cmd)
	for _, pat := range patterns {
		if MatchCommand(pat, cmd) {
			return true
		}
		// A denied command that is not the first segment of a chain (e.g.
		// "echo hi; rm -rf /") must still be refused, so each segment is checked.
		for _, seg := range segs {
			if MatchCommand(pat, seg) {
				return true
			}
		}
	}
	return false
}

// commandSegments splits a shell command on control operators so a deny pattern
// is matched against every chained sub-command, not only the leading one.
func commandSegments(cmd string) []string {
	return strings.FieldsFunc(cmd, func(r rune) bool {
		return strings.ContainsRune(";|&`$()\n\r", r)
	})
}

func matchAnyAllowCommand(patterns []string, cmd string) bool {
	for _, pat := range patterns {
		if MatchAllowCommand(pat, cmd) {
			return true
		}
	}
	return false
}

// normalizeCommand builds the comparison key for command patterns: it lowercases,
// collapses runs of whitespace (preserving newlines so chained commands stay
// separable), strips quotes, converts Windows backslashes to slashes, and drops
// a leading "./". Environment references such as $env:FOO and %FOO% are left
// literal — they are compared as written, never expanded.
func normalizeCommand(s string) string {
	s = strings.TrimSpace(s)
	s = strings.NewReplacer(`"`, "", `'`, "", `\`, "/").Replace(s)
	var b strings.Builder
	b.Grow(len(s))
	space := false
	for _, r := range s {
		if r == '\n' || r == '\r' {
			space = false
			b.WriteRune(r)
			continue
		}
		if unicode.IsSpace(r) {
			space = true
			continue
		}
		if space && b.Len() > 0 {
			b.WriteByte(' ')
		}
		space = false
		b.WriteRune(r)
	}
	s = b.String()
	for strings.HasPrefix(s, "./") {
		s = s[2:]
	}
	return strings.ToLower(s)
}

// MatchCommand reports whether a shell command matches a command pattern. A
// pattern ending in "*" matches a prefix; otherwise it must match exactly. Both
// sides are normalized (see normalizeCommand) so spelling differences — case,
// quotes, separators, redundant whitespace, a leading "./" — cannot bypass a
// deny. Use this for deny patterns: it stays permissive so a chained command is
// still caught by a prefix deny.
func MatchCommand(pattern, cmd string) bool {
	pattern = normalizeCommand(pattern)
	cmd = normalizeCommand(cmd)
	if pattern == "" || cmd == "" {
		return false
	}
	if strings.HasSuffix(pattern, "*") {
		return strings.HasPrefix(cmd, strings.TrimSuffix(pattern, "*"))
	}
	return pattern == cmd
}

// MatchAllowCommand is MatchCommand with a stricter rule for prefix patterns: a
// prefix allow does not match when the command contains shell control operators
// (; | & ` $ < > ( ) newline), so "allow go test *" cannot auto-approve
// "go test ./...; rm -rf /". Exact matches are unaffected.
func MatchAllowCommand(pattern, cmd string) bool {
	pattern = normalizeCommand(pattern)
	cmd = normalizeCommand(cmd)
	if pattern == "" || cmd == "" {
		return false
	}
	if strings.HasSuffix(pattern, "*") {
		if hasShellControl(cmd) {
			return false
		}
		return strings.HasPrefix(cmd, strings.TrimSuffix(pattern, "*"))
	}
	return pattern == cmd
}

func hasShellControl(s string) bool {
	return strings.ContainsAny(s, ";|&`$<>()\n\r")
}

// argPath extracts a "path" argument from a tool call, if present.
func argPath(args json.RawMessage) string {
	if len(args) == 0 {
		return ""
	}
	var a struct {
		Path string `json:"path"`
	}
	if err := json.Unmarshal(args, &a); err != nil {
		return ""
	}
	return strings.TrimSpace(a.Path)
}

// normalizePath builds the comparison key for path globs: case-insensitive,
// slash-separated, without quotes, a leading "./", duplicate slashes, or a
// trailing slash (except for the root). This keeps deny_path rules from being
// bypassed by Windows spelling variations.
func normalizePath(s string) string {
	s = strings.TrimSpace(s)
	s = strings.ReplaceAll(s, "\"", "")
	s = strings.ReplaceAll(s, "'", "")
	s = filepath.ToSlash(s)
	s = strings.ReplaceAll(s, `\`, "/")
	for strings.HasPrefix(s, "./") {
		s = s[2:]
	}
	for strings.Contains(s, "//") {
		s = strings.ReplaceAll(s, "//", "/")
	}
	if len(s) > 1 {
		s = strings.TrimRight(s, "/")
	}
	return strings.ToLower(s)
}

// MatchPath reports whether a workspace-relative path matches a deny glob. A
// trailing "/**" matches everything under that directory; otherwise path.Match
// (always slash-separated, so "*" never crosses "/") is tried against the whole
// path and against the base name. Both sides are normalized so case, Windows
// separators, and a trailing slash do not change the result.
func MatchPath(pattern, p string) bool {
	pattern = normalizePath(pattern)
	p = normalizePath(p)
	if pattern == "" || p == "" {
		return false
	}
	if pattern == "**" {
		return true
	}
	if strings.HasSuffix(pattern, "/**") {
		prefix := strings.TrimSuffix(pattern, "/**")
		return p == prefix || strings.HasPrefix(p, prefix+"/")
	}
	if ok, err := path.Match(pattern, p); err == nil && ok {
		return true
	}
	if ok, err := path.Match(pattern, path.Base(p)); err == nil && ok {
		return true
	}
	return false
}

// Allowed reports whether tool is explicitly allowed (exact name or glob).
func (p *Policy) Allowed(tool string) bool { return p != nil && p.allowed(tool) }

// Denied reports whether tool is explicitly denied (exact name or glob).
func (p *Policy) Denied(tool string) bool { return p != nil && p.denied(tool) }

func (p *Policy) allowed(tool string) bool {
	return p.allow[strings.ToLower(tool)] || matchTool(p.allowPats, tool)
}

func (p *Policy) denied(tool string) bool {
	return p.deny[strings.ToLower(tool)] || matchTool(p.denyPats, tool)
}

// addAllow records an exact tool name or, when the entry contains a glob
// metacharacter, a name pattern (useful for mcp__<server>__*).
func (p *Policy) addAllow(entry string) {
	if hasGlob(entry) {
		p.allowPats = append(p.allowPats, strings.ToLower(entry))
		return
	}
	p.allow[strings.ToLower(entry)] = true
}

func (p *Policy) addDeny(entry string) {
	if hasGlob(entry) {
		p.denyPats = append(p.denyPats, strings.ToLower(entry))
		return
	}
	p.deny[strings.ToLower(entry)] = true
}

func hasGlob(s string) bool { return strings.ContainsAny(s, "*?[") }

func matchTool(patterns []string, tool string) bool {
	t := strings.ToLower(tool)
	for _, pat := range patterns {
		if ok, err := path.Match(pat, t); err == nil && ok {
			return true
		}
	}
	return false
}

func addList(dst *[]string, value string) {
	for _, n := range splitList(value) {
		if n = strings.ToLower(n); n != "" {
			*dst = append(*dst, n)
		}
	}
}

// ParsePolicy reads a permissions file body: lines of the form `allow=a,b`,
// `deny=x,y`, and `deny_path=glob,glob` (comma or whitespace separated). Blank
// lines and `#` comments are ignored. Unknown keys are ignored.
func ParsePolicy(base Approver, data []byte) *Policy {
	p := &Policy{base: base, allow: map[string]bool{}, deny: map[string]bool{}}
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if i := strings.Index(line, "#"); i >= 0 {
			line = strings.TrimSpace(line[:i]) // drop an inline comment
		}
		key, value, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		switch strings.ToLower(strings.TrimSpace(key)) {
		case "allow":
			for _, n := range splitList(value) {
				p.addAllow(n)
			}
		case "deny":
			for _, n := range splitList(value) {
				p.addDeny(n)
			}
		case "ask":
			addList(&p.askPats, value)
		case "deny_path":
			p.denyPaths = append(p.denyPaths, splitList(value)...)
		case "allow_cmd", "allow_command":
			p.allowCMDs = append(p.allowCMDs, splitCommands(value)...)
		case "deny_cmd", "deny_command":
			p.denyCMDs = append(p.denyCMDs, splitCommands(value)...)
		}
	}
	return p
}

// splitCommands splits a comma separated list of shell commands (which may
// contain spaces), preserving case and dropping empties.
func splitCommands(value string) []string {
	var out []string
	for _, c := range strings.Split(value, ",") {
		if c = strings.TrimSpace(c); c != "" {
			out = append(out, c)
		}
	}
	return out
}

// splitList splits a comma/whitespace separated list, preserving case.
func splitList(value string) []string {
	var out []string
	for _, n := range strings.FieldsFunc(value, func(r rune) bool {
		return r == ',' || r == ' ' || r == '\t'
	}) {
		if n = strings.TrimSpace(n); n != "" {
			out = append(out, n)
		}
	}
	return out
}

// LoadPolicy builds a Policy from <root>/.createcode/permissions (missing file is
// ignored) merged with the CREATECODE_ALLOW / CREATECODE_DENY / CREATECODE_DENY_PATHS
// environment variables. With no configuration it delegates every decision to base.
func LoadPolicy(base Approver, root string) *Policy {
	allow := map[string]bool{}
	deny := map[string]bool{}
	var allowPats, denyPats, askPats []string
	var denyPaths, allowCMDs, denyCMDs []string
	if data, err := os.ReadFile(filepath.Join(root, ".createcode", "permissions")); err == nil {
		fromData := ParsePolicy(base, data)
		// Restricted Mode: a repository the user has not trusted cannot
		// pre-approve anything. Its deny/ask rules still apply because they
		// only narrow access.
		if workspacetrust.IsTrusted(root) {
			for n := range fromData.allow {
				allow[n] = true
			}
			allowPats = append(allowPats, fromData.allowPats...)
			allowCMDs = append(allowCMDs, fromData.allowCMDs...)
		}
		for n := range fromData.deny {
			deny[n] = true
		}
		denyPats = append(denyPats, fromData.denyPats...)
		askPats = append(askPats, fromData.askPats...)
		denyPaths = append(denyPaths, fromData.denyPaths...)
		denyCMDs = append(denyCMDs, fromData.denyCMDs...)
	}
	merge := &Policy{allow: allow, deny: deny}
	addList(&merge.askPats, os.Getenv("CREATECODE_ASK"))
	for _, n := range splitList(os.Getenv("CREATECODE_ALLOW")) {
		merge.addAllow(n)
	}
	for _, n := range splitList(os.Getenv("CREATECODE_DENY")) {
		merge.addDeny(n)
	}
	askPats = append(askPats, merge.askPats...)
	allowPats = append(allowPats, merge.allowPats...)
	denyPats = append(denyPats, merge.denyPats...)
	denyPaths = append(denyPaths, splitList(os.Getenv("CREATECODE_DENY_PATHS"))...)
	allowCMDs = append(allowCMDs, splitCommands(os.Getenv("CREATECODE_ALLOW_CMDS"))...)
	denyCMDs = append(denyCMDs, splitCommands(os.Getenv("CREATECODE_DENY_CMDS"))...)
	restricted := root != "" && !workspacetrust.IsTrusted(root)
	return &Policy{base: base, allow: allow, deny: deny, allowPats: allowPats, denyPats: denyPats, askPats: askPats, denyPaths: denyPaths, allowCMDs: allowCMDs, denyCMDs: denyCMDs, restricted: restricted}
}

func LoadPolicyForMode(base Approver, root, mode string) *Policy {
	p := LoadPolicy(base, root)
	if mode == "build" {
		for _, name := range []string{"write", "edit", "replace", "move", "copy", "refactor"} {
			p.addAllow(name)
		}
	}
	return p
}

// DenyCommands returns the configured command-deny patterns.
func (p *Policy) DenyCommands() []string {
	if p == nil {
		return nil
	}
	return append([]string(nil), p.denyCMDs...)
}

// CommandDenied reports whether cmd, or any shell segment of it, matches a
// deny_cmd pattern. Tools that launch processes directly use it so the policy
// holds even when no approver is attached to the call.
func CommandDenied(patterns []string, cmd string) bool {
	return matchAnyCommand(patterns, cmd)
}

// DenyPaths returns the configured path-deny globs.
func (p *Policy) DenyPaths() []string {
	if p == nil {
		return nil
	}
	return append([]string(nil), p.denyPaths...)
}

// LoadDenyPaths returns the path-deny globs from <root>/.createcode/permissions
// (deny_path=) merged with CREATECODE_DENY_PATHS. The workspace uses this to
// enforce path policy at the filesystem layer, which also covers tools whose
// path argument is a directory (e.g. replace writing glob-matched files).
func LoadDenyPaths(root string) []string {
	var out []string
	if data, err := os.ReadFile(filepath.Join(root, ".createcode", "permissions")); err == nil {
		out = append(out, ParsePolicy(nil, data).denyPaths...)
	}
	out = append(out, splitList(os.Getenv("CREATECODE_DENY_PATHS"))...)
	return out
}

// LoadDenyCommands returns the command-deny patterns from
// <root>/.createcode/permissions (deny_cmd=) merged with CREATECODE_DENY_CMDS.
func LoadDenyCommands(root string) []string {
	var out []string
	if data, err := os.ReadFile(filepath.Join(root, ".createcode", "permissions")); err == nil {
		out = append(out, ParsePolicy(nil, data).denyCMDs...)
	}
	out = append(out, splitCommands(os.Getenv("CREATECODE_DENY_CMDS"))...)
	return out
}
