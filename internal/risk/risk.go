// Package risk sorts a tool call into one of two tiers for sandbox mode.
//
// TierBoundary covers work that stays inside the workspace boundary: file edits
// under the workspace root (recorded by checkpoints, so they can be rewound)
// and shell commands that run inside the OS sandbox. TierHigh covers the calls
// that must stop at the approval gate: outbound network, destructive commands,
// paths outside the workspace, paths that later run code (hooks, agent
// configuration), files outside an approved contract plan, and any tool this
// package does not know.
//
// The approver and the bash tool both call Assess with the same Context, so
// the decision to skip the prompt and the decision to run inside the sandbox
// can never disagree.
package risk

import (
	"encoding/json"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"runtime"
	"sort"
	"strings"
)

// Tier is the risk tier of one tool call.
type Tier string

const (
	// TierBoundary calls stay inside the workspace boundary and may run without
	// a prompt in sandbox mode.
	TierBoundary Tier = "boundary"
	// TierHigh calls stop at the approval gate.
	TierHigh Tier = "high"
)

// Reason explains a TierHigh decision. The values are stable API strings: the
// approval record stores them as "risk_<reason>" reason codes.
type Reason string

const (
	ReasonNone             Reason = ""
	ReasonNetwork          Reason = "network"
	ReasonDestructive      Reason = "destructive"
	ReasonOutsideWorkspace Reason = "outside_workspace"
	ReasonProtectedPath    Reason = "protected_path"
	ReasonOutsidePlan      Reason = "outside_plan"
	ReasonUnsandboxed      Reason = "unsandboxed"
	ReasonUnknownTool      Reason = "unknown_tool"
)

// ReasonCodePrefix prefixes a Reason in an approval reason code.
const ReasonCodePrefix = "risk_"

// Code returns the approval reason code for r ("risk_network", ...), or "" for
// ReasonNone.
func (r Reason) Code() string {
	if r == ReasonNone {
		return ""
	}
	return ReasonCodePrefix + string(r)
}

// Context is what Assess needs to know about the run.
type Context struct {
	// Root is the workspace root. An empty root makes every path call high risk.
	Root string
	// ShellSandboxed is true when bash commands run inside the OS sandbox
	// (write access limited to Root and a scratch directory, no network).
	ShellSandboxed bool
	// PlanFiles is the file scope of the approved contract plan. Empty means no
	// contract scope applies. Entries are workspace-relative paths, directories
	// (a trailing slash is optional) or path.Match globs.
	PlanFiles []string
	// AllowDomains lists hosts webfetch may reach without a prompt. It must come
	// from the user's own configuration, never from the repository.
	AllowDomains []string
}

// Assessment is the result for one call.
type Assessment struct {
	Tier   Tier
	Reason Reason
	// Detail names the path, host or command fragment behind Reason.
	Detail string
	// Sandboxed is true for a bash call that must run inside the OS sandbox.
	// It is false for every other tool and for bash calls that leave it.
	Sandboxed bool
}

// Auto reports whether the call may run without a prompt in sandbox mode.
func (a Assessment) Auto() bool { return a.Tier == TierBoundary }

func high(reason Reason, detail string) Assessment {
	return Assessment{Tier: TierHigh, Reason: reason, Detail: detail}
}

var boundary = Assessment{Tier: TierBoundary}

// Assess classifies one tool call. It never reads file contents; it only
// resolves paths (including symlinks of existing ancestors) against Root.
func Assess(c Context, tool string, args json.RawMessage) Assessment {
	var a map[string]any
	if len(args) > 0 {
		if err := json.Unmarshal(args, &a); err != nil {
			return high(ReasonUnknownTool, "unreadable arguments")
		}
	}
	// The tools decode their arguments into structs, and encoding/json matches
	// keys case-insensitively. A key that differs from the one read here only
	// by case would make this classifier and the tool see different values.
	if key := ambiguousKey(a); key != "" {
		return high(ReasonUnknownTool, "ambiguous argument "+key)
	}
	str := func(key string) string {
		v, _ := a[key].(string)
		return strings.TrimSpace(v)
	}
	switch strings.ToLower(tool) {
	case "write", "edit", "notebook":
		return c.assessPaths(str("path"))
	case "move", "copy":
		return c.assessPaths(str("from"), str("to"))
	case "replace", "refactor":
		// Multi-file rewrites: the target is a path and/or glob inside Root.
		p, g := str("path"), str("glob")
		if res := c.assessPaths(nonEmpty(p, ".")); !res.Auto() {
			return res
		}
		if len(c.PlanFiles) > 0 && (p == "" || !c.inPlan(p)) {
			return high(ReasonOutsidePlan, nonEmpty(g, nonEmpty(p, ".")))
		}
		return boundary
	case "webfetch":
		u, err := url.Parse(str("url"))
		if err != nil || u.Hostname() == "" || !hostAllowed(u.Hostname(), c.AllowDomains) {
			return high(ReasonNetwork, hostOf(u, str("url")))
		}
		return boundary
	case "bash":
		return c.assessShell(str("command"), a["sandbox"])
	default:
		return high(ReasonUnknownTool, tool)
	}
}

// assessedKeys are the argument names Assess reads.
var assessedKeys = []string{"path", "from", "to", "glob", "url", "command", "sandbox"}

// ambiguousKey returns the first argument name that case-folds to another
// argument name or to an assessed key without matching it exactly.
func ambiguousKey(a map[string]any) string {
	keys := make([]string, 0, len(a))
	for k := range a {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for i, k := range keys {
		for _, other := range keys[i+1:] {
			if strings.EqualFold(k, other) {
				return k
			}
		}
		for _, want := range assessedKeys {
			if k != want && strings.EqualFold(k, want) {
				return k
			}
		}
	}
	return ""
}

func nonEmpty(v, fallback string) string {
	if v == "" {
		return fallback
	}
	return v
}

func hostOf(u *url.URL, raw string) string {
	if u != nil && u.Hostname() != "" {
		return u.Hostname()
	}
	return raw
}

func hostAllowed(host string, allow []string) bool {
	host = strings.ToLower(strings.TrimSuffix(host, "."))
	for _, entry := range allow {
		entry = strings.ToLower(strings.TrimSuffix(strings.TrimSpace(entry), "."))
		if entry == "" || strings.ContainsAny(entry, "*/:") {
			continue
		}
		if host == entry || strings.HasSuffix(host, "."+entry) {
			return true
		}
	}
	return false
}

// assessPaths checks each path for the workspace boundary, protected paths and
// the contract plan scope.
func (c Context) assessPaths(paths ...string) Assessment {
	for _, p := range paths {
		if p == "" {
			return high(ReasonOutsideWorkspace, "(missing path)")
		}
		if aliasName(p) {
			return high(ReasonProtectedPath, p)
		}
		rel, ok := c.relInside(p)
		if !ok {
			return high(ReasonOutsideWorkspace, p)
		}
		if protectedPath(rel) {
			return high(ReasonProtectedPath, rel)
		}
		if len(c.PlanFiles) > 0 && !c.inPlan(rel) {
			return high(ReasonOutsidePlan, rel)
		}
	}
	return boundary
}

// relInside resolves p against Root (following symlinks of the deepest
// existing ancestor) and returns the slash-separated path relative to Root.
func (c Context) relInside(p string) (string, bool) {
	root := strings.TrimSpace(c.Root)
	if root == "" {
		return "", false
	}
	rootAbs, err := filepath.Abs(root)
	if err != nil {
		return "", false
	}
	rootReal := realPath(rootAbs)
	target := p
	if !filepath.IsAbs(target) {
		if strings.HasPrefix(target, "~") || filepath.VolumeName(target) != "" || strings.HasPrefix(target, `\`) || strings.HasPrefix(target, "/") {
			return "", false
		}
		target = filepath.Join(rootAbs, target)
	}
	target = realPath(filepath.Clean(target))
	rel, err := filepath.Rel(rootReal, target)
	if err != nil {
		return "", false
	}
	rel = filepath.ToSlash(rel)
	if rel == ".." || strings.HasPrefix(rel, "../") || filepath.IsAbs(rel) {
		return "", false
	}
	return rel, true
}

// realPath resolves symlinks of the longest existing prefix of p and appends
// the rest unchanged, so a link inside Root that points outside is caught even
// when the final file does not exist yet.
func realPath(p string) string {
	cur := p
	var rest []string
	for {
		if resolved, err := filepath.EvalSymlinks(cur); err == nil {
			parts := append([]string{resolved}, reverse(rest)...)
			return filepath.Join(parts...)
		}
		if _, err := os.Lstat(cur); err == nil {
			// Exists but cannot be resolved (permission): keep as written.
			parts := append([]string{cur}, reverse(rest)...)
			return filepath.Join(parts...)
		}
		parent := filepath.Dir(cur)
		if parent == cur {
			return p
		}
		rest = append(rest, filepath.Base(cur))
		cur = parent
	}
}

// aliasName reports a path that Windows may resolve to a different name than
// the one written: an NTFS stream (".git::$INDEX_ALLOCATION", ".env::$DATA")
// or a component ending in a dot or space, which Win32 strips (".envrc.").
// Such a path cannot be compared against the protected list, so it always
// stops at the approval gate, on every OS.
func aliasName(p string) bool {
	rest := strings.TrimPrefix(p, filepath.VolumeName(p))
	if strings.Contains(rest, ":") {
		return true
	}
	for _, part := range strings.FieldsFunc(rest, func(r rune) bool { return r == '/' || r == '\\' }) {
		if part == "." || part == ".." {
			continue
		}
		if strings.TrimRight(part, ". ") != part {
			return true
		}
	}
	return false
}

// IsProtected reports whether a workspace-relative, slash-separated path is a
// protected path. Tools that rewrite many files use it to skip them.
func IsProtected(rel string) bool { return protectedPath(rel) }

func reverse(s []string) []string {
	out := make([]string, len(s))
	for i, v := range s {
		out[len(s)-1-i] = v
	}
	return out
}

// ProtectedPaths returns the workspace-relative path patterns that always stop
// at the approval gate: the protected directories and files plus any .env file.
// The returned slice is a copy and may be modified by the caller.
func ProtectedPaths() []string {
	out := make([]string, 0, len(protectedDirs)+len(protectedFiles)+1)
	out = append(out, protectedDirs...)
	out = append(out, protectedFiles...)
	return append(out, ".env*")
}

// protectedDirs and protectedFiles hold workspace paths whose contents later
// run code or change agent permissions: Git hooks and config, CreateCode and
// other agent configuration, editor tasks, MCP server definitions and
// environment files. Edits there always stop at the approval gate.
var protectedDirs = []string{".git", ".createcode", ".claude", ".vscode", ".idea", ".husky", ".github/workflows"}

var protectedFiles = []string{".mcp.json", ".envrc"}

func protectedPath(rel string) bool {
	key := foldPath(rel)
	if key == "." || key == "" {
		return false
	}
	for _, d := range protectedDirs {
		d = foldPath(d)
		if key == d || strings.HasPrefix(key, d+"/") {
			return true
		}
	}
	base := path.Base(key)
	for _, f := range protectedFiles {
		if key == foldPath(f) {
			return true
		}
	}
	return base == ".env" || strings.HasPrefix(base, ".env.")
}

func foldPath(p string) string {
	p = strings.Trim(filepath.ToSlash(strings.TrimSpace(p)), "/")
	p = strings.TrimPrefix(p, "./")
	if runtime.GOOS == "windows" || runtime.GOOS == "darwin" {
		p = strings.ToLower(p)
	}
	return p
}

// inPlan reports whether rel is covered by the contract plan's file scope.
func (c Context) inPlan(rel string) bool {
	if r, ok := c.relInside(rel); ok {
		rel = r
	}
	key := foldPath(rel)
	for _, entry := range c.PlanFiles {
		e := foldPath(entry)
		if e == "" {
			continue
		}
		if e == "." || key == e || strings.HasPrefix(key, e+"/") {
			return true
		}
		if ok, err := path.Match(e, key); err == nil && ok {
			return true
		}
		// "dir/**" style globs cover everything under dir.
		if prefix, found := strings.CutSuffix(e, "/**"); found && (key == prefix || strings.HasPrefix(key, prefix+"/")) {
			return true
		}
	}
	return false
}
