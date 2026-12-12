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

type Tier string

const (
	TierBoundary Tier = "boundary"

	TierHigh Tier = "high"
)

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

const ReasonCodePrefix = "risk_"

func (r Reason) Code() string {
	if r == ReasonNone {
		return ""
	}
	return ReasonCodePrefix + string(r)
}

type Context struct {
	Root string

	ShellSandboxed bool

	PlanFiles []string

	AllowDomains []string
}

type Assessment struct {
	Tier   Tier
	Reason Reason

	Detail string

	Sandboxed bool
}

func (a Assessment) Auto() bool { return a.Tier == TierBoundary }

func high(reason Reason, detail string) Assessment {
	return Assessment{Tier: TierHigh, Reason: reason, Detail: detail}
}

var boundary = Assessment{Tier: TierBoundary}

func Assess(c Context, tool string, args json.RawMessage) Assessment {
	var a map[string]any
	if len(args) > 0 {
		if err := json.Unmarshal(args, &a); err != nil {
			return high(ReasonUnknownTool, "unreadable arguments")
		}
	}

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

var assessedKeys = []string{"path", "from", "to", "glob", "url", "command", "sandbox"}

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

func realPath(p string) string {
	cur := p
	var rest []string
	for {
		if resolved, err := filepath.EvalSymlinks(cur); err == nil {
			parts := append([]string{resolved}, reverse(rest)...)
			return filepath.Join(parts...)
		}
		if _, err := os.Lstat(cur); err == nil {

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

func IsProtected(rel string) bool { return protectedPath(rel) }

func reverse(s []string) []string {
	out := make([]string, len(s))
	for i, v := range s {
		out[len(s)-1-i] = v
	}
	return out
}

func ProtectedPaths() []string {
	out := make([]string, 0, len(protectedDirs)+len(protectedFiles)+1)
	out = append(out, protectedDirs...)
	out = append(out, protectedFiles...)
	return append(out, ".env*")
}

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

		if prefix, found := strings.CutSuffix(e, "/**"); found && (key == prefix || strings.HasPrefix(key, prefix+"/")) {
			return true
		}
	}
	return false
}
