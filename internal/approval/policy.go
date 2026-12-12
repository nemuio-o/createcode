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

	restricted bool
}

func (p *Policy) Restricted() bool {
	return p != nil && p.restricted
}

type Decision int

const (
	DecisionDefer Decision = iota
	DecisionAllow
	DecisionAsk
	DecisionDeny

	DecisionSandboxAllow
)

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

		for _, seg := range segs {
			if MatchCommand(pat, seg) {
				return true
			}
		}
	}
	return false
}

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

func (p *Policy) Allowed(tool string) bool { return p != nil && p.allowed(tool) }

func (p *Policy) Denied(tool string) bool { return p != nil && p.denied(tool) }

func (p *Policy) allowed(tool string) bool {
	return p.allow[strings.ToLower(tool)] || matchTool(p.allowPats, tool)
}

func (p *Policy) denied(tool string) bool {
	return p.deny[strings.ToLower(tool)] || matchTool(p.denyPats, tool)
}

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

func ParsePolicy(base Approver, data []byte) *Policy {
	p := &Policy{base: base, allow: map[string]bool{}, deny: map[string]bool{}}
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if i := strings.Index(line, "#"); i >= 0 {
			line = strings.TrimSpace(line[:i])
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

func splitCommands(value string) []string {
	var out []string
	for _, c := range strings.Split(value, ",") {
		if c = strings.TrimSpace(c); c != "" {
			out = append(out, c)
		}
	}
	return out
}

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

func LoadPolicy(base Approver, root string) *Policy {
	allow := map[string]bool{}
	deny := map[string]bool{}
	var allowPats, denyPats, askPats []string
	var denyPaths, allowCMDs, denyCMDs []string
	if data, err := os.ReadFile(filepath.Join(root, ".createcode", "permissions")); err == nil {
		fromData := ParsePolicy(base, data)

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

func (p *Policy) DenyCommands() []string {
	if p == nil {
		return nil
	}
	return append([]string(nil), p.denyCMDs...)
}

func CommandDenied(patterns []string, cmd string) bool {
	return matchAnyCommand(patterns, cmd)
}

func (p *Policy) DenyPaths() []string {
	if p == nil {
		return nil
	}
	return append([]string(nil), p.denyPaths...)
}

func LoadDenyPaths(root string) []string {
	var out []string
	if data, err := os.ReadFile(filepath.Join(root, ".createcode", "permissions")); err == nil {
		out = append(out, ParsePolicy(nil, data).denyPaths...)
	}
	out = append(out, splitList(os.Getenv("CREATECODE_DENY_PATHS"))...)
	return out
}

func LoadDenyCommands(root string) []string {
	var out []string
	if data, err := os.ReadFile(filepath.Join(root, ".createcode", "permissions")); err == nil {
		out = append(out, ParsePolicy(nil, data).denyCMDs...)
	}
	out = append(out, splitCommands(os.Getenv("CREATECODE_DENY_CMDS"))...)
	return out
}
