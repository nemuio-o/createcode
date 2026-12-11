package risk

import (
	"encoding/json"
	"os"
	"path/filepath"
	"testing"
)

func mustArgs(t *testing.T, v any) json.RawMessage {
	t.Helper()
	data, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestAssessPathsAndTools(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	outsideFile := filepath.Join(outside, "x")

	cases := []struct {
		name          string
		ctx           Context
		tool          string
		args          any
		wantTier      Tier
		wantReason    Reason
		wantSandboxed bool
	}{
		{name: "write inside", tool: "write", args: map[string]string{"path": "src/a.go"}, wantTier: TierBoundary},
		{name: "write parent escape", tool: "write", args: map[string]string{"path": "../x"}, wantTier: TierHigh, wantReason: ReasonOutsideWorkspace},
		{name: "write absolute outside", tool: "write", args: map[string]string{"path": outsideFile}, wantTier: TierHigh, wantReason: ReasonOutsideWorkspace},
		{name: "protected git hooks", tool: "write", args: map[string]string{"path": ".git/hooks/pre-commit"}, wantTier: TierHigh, wantReason: ReasonProtectedPath},
		{name: "protected permissions", tool: "write", args: map[string]string{"path": ".createcode/permissions"}, wantTier: TierHigh, wantReason: ReasonProtectedPath},
		{name: "protected claude", tool: "write", args: map[string]string{"path": ".claude/settings.json"}, wantTier: TierHigh, wantReason: ReasonProtectedPath},
		{name: "protected mcp", tool: "write", args: map[string]string{"path": ".mcp.json"}, wantTier: TierHigh, wantReason: ReasonProtectedPath},
		{name: "protected env", tool: "write", args: map[string]string{"path": ".env"}, wantTier: TierHigh, wantReason: ReasonProtectedPath},
		{name: "protected env local", tool: "write", args: map[string]string{"path": ".env.local"}, wantTier: TierHigh, wantReason: ReasonProtectedPath},
		{name: "protected vscode tasks", tool: "write", args: map[string]string{"path": ".vscode/tasks.json"}, wantTier: TierHigh, wantReason: ReasonProtectedPath},
		{name: "protected workflows", tool: "write", args: map[string]string{"path": ".github/workflows/ci.yml"}, wantTier: TierHigh, wantReason: ReasonProtectedPath},
		{name: "issue template is boundary", tool: "write", args: map[string]string{"path": ".github/ISSUE_TEMPLATE.md"}, wantTier: TierBoundary},
		{name: "move outside", tool: "move", args: map[string]string{"from": "src/a.go", "to": outsideFile}, wantTier: TierHigh, wantReason: ReasonOutsideWorkspace},
		{name: "webfetch allowed", ctx: Context{AllowDomains: []string{"go.dev"}}, tool: "webfetch", args: map[string]string{"url": "https://pkg.go.dev/x"}, wantTier: TierBoundary},
		{name: "webfetch evil", tool: "webfetch", args: map[string]string{"url": "https://evil.example/x"}, wantTier: TierHigh, wantReason: ReasonNetwork},
		{name: "webfetch wildcard ignored", ctx: Context{AllowDomains: []string{"*.go.dev"}}, tool: "webfetch", args: map[string]string{"url": "https://pkg.go.dev/x"}, wantTier: TierHigh, wantReason: ReasonNetwork},
		{name: "unknown tool", tool: "mcp__x", args: map[string]string{}, wantTier: TierHigh, wantReason: ReasonUnknownTool},
		{name: "read tool is unknown", tool: "read", args: map[string]string{"path": "a.go"}, wantTier: TierHigh, wantReason: ReasonUnknownTool},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ctx := tc.ctx
			ctx.Root = root
			got := Assess(ctx, tc.tool, mustArgs(t, tc.args))
			if got.Tier != tc.wantTier || got.Reason != tc.wantReason {
				t.Fatalf("Assess = tier %q reason %q, want %q/%q", got.Tier, got.Reason, tc.wantTier, tc.wantReason)
			}
			if got.Sandboxed != tc.wantSandboxed {
				t.Fatalf("Sandboxed = %v, want %v", got.Sandboxed, tc.wantSandboxed)
			}
		})
	}
}

func TestAssessPlanFiles(t *testing.T) {
	root := t.TempDir()
	cases := []struct {
		name   string
		plan   []string
		tool   string
		args   any
		want   Tier
		reason Reason
	}{
		{name: "dir allowed", plan: []string{"src/"}, tool: "write", args: map[string]string{"path": "src/a.go"}, want: TierBoundary},
		{name: "dir outside", plan: []string{"src/"}, tool: "write", args: map[string]string{"path": "docs/x.md"}, want: TierHigh, reason: ReasonOutsidePlan},
		{name: "glob allowed", plan: []string{"*.md"}, tool: "write", args: map[string]string{"path": "README.md"}, want: TierBoundary},
		{name: "double star allowed", plan: []string{"internal/**"}, tool: "write", args: map[string]string{"path": "internal/a/b.go"}, want: TierBoundary},
		{name: "replace without path", plan: []string{"src/"}, tool: "replace", args: map[string]string{"find": "x"}, want: TierHigh, reason: ReasonOutsidePlan},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := Assess(Context{Root: root, PlanFiles: tc.plan}, tc.tool, mustArgs(t, tc.args))
			if got.Tier != tc.want || got.Reason != tc.reason {
				t.Fatalf("Assess = tier %q reason %q, want %q/%q", got.Tier, got.Reason, tc.want, tc.reason)
			}
		})
	}
}

func TestAssessSymlinkEscape(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	link := filepath.Join(root, "link")
	if err := os.Symlink(outside, link); err != nil {
		t.Skipf("symlink creation is unavailable: %v", err)
	}
	got := Assess(Context{Root: root}, "write", mustArgs(t, map[string]string{"path": "link/x"}))
	if got.Tier != TierHigh || got.Reason != ReasonOutsideWorkspace {
		t.Fatalf("symlink escape = tier %q reason %q, want outside_workspace", got.Tier, got.Reason)
	}
}

func TestAssessShell(t *testing.T) {
	root := t.TempDir()
	sandboxed := Context{Root: root, ShellSandboxed: true}
	unsandboxedAV := Context{Root: root}

	cases := []struct {
		name       string
		ctx        Context
		args       any
		wantTier   Tier
		wantReason Reason
		wantSbox   bool
	}{
		{name: "no os sandbox", ctx: unsandboxedAV, args: map[string]string{"command": "go test ./..."}, wantTier: TierHigh, wantReason: ReasonUnsandboxed},
		{name: "sandbox false", ctx: sandboxed, args: map[string]any{"command": "git status", "sandbox": false}, wantTier: TierHigh, wantReason: ReasonUnsandboxed},
		{name: "go test", ctx: sandboxed, args: map[string]string{"command": "go test ./..."}, wantTier: TierBoundary, wantSbox: true},
		{name: "npm build", ctx: sandboxed, args: map[string]string{"command": "npm run build"}, wantTier: TierBoundary, wantSbox: true},
		{name: "npm install", ctx: sandboxed, args: map[string]string{"command": "npm install"}, wantTier: TierHigh, wantReason: ReasonNetwork},
		{name: "curl", ctx: sandboxed, args: map[string]string{"command": "curl https://x"}, wantTier: TierHigh, wantReason: ReasonNetwork},
		{name: "curl by path", ctx: sandboxed, args: map[string]string{"command": `C:\tools\curl.exe -s x`}, wantTier: TierHigh, wantReason: ReasonNetwork},
		{name: "git push", ctx: sandboxed, args: map[string]string{"command": "git push origin main"}, wantTier: TierHigh, wantReason: ReasonNetwork},
		{name: "git -C push", ctx: sandboxed, args: map[string]string{"command": "git -C sub push"}, wantTier: TierHigh, wantReason: ReasonNetwork},
		{name: "git status", ctx: sandboxed, args: map[string]string{"command": "git status"}, wantTier: TierBoundary, wantSbox: true},
		{name: "git commit", ctx: sandboxed, args: map[string]string{"command": "git commit -m x"}, wantTier: TierBoundary, wantSbox: true},
		{name: "git checkout branch", ctx: sandboxed, args: map[string]string{"command": "git checkout main"}, wantTier: TierBoundary, wantSbox: true},
		{name: "git checkout files", ctx: sandboxed, args: map[string]string{"command": "git checkout -- ."}, wantTier: TierHigh, wantReason: ReasonDestructive, wantSbox: true},
		{name: "git reset hard", ctx: sandboxed, args: map[string]string{"command": "git reset --hard"}, wantTier: TierHigh, wantReason: ReasonDestructive, wantSbox: true},
		{name: "git branch delete", ctx: sandboxed, args: map[string]string{"command": "git branch -D x"}, wantTier: TierHigh, wantReason: ReasonDestructive, wantSbox: true},
		{name: "rm rf", ctx: sandboxed, args: map[string]string{"command": "rm -rf build"}, wantTier: TierHigh, wantReason: ReasonDestructive, wantSbox: true},
		{name: "remove item", ctx: sandboxed, args: map[string]string{"command": "Remove-Item -Recurse x"}, wantTier: TierHigh, wantReason: ReasonDestructive, wantSbox: true},
		{name: "write hook", ctx: sandboxed, args: map[string]string{"command": "echo hi > .git/hooks/pre-commit"}, wantTier: TierHigh, wantReason: ReasonProtectedPath, wantSbox: true},
		{name: "cat env", ctx: sandboxed, args: map[string]string{"command": "cat .env"}, wantTier: TierHigh, wantReason: ReasonProtectedPath, wantSbox: true},
		{name: "go get", ctx: sandboxed, args: map[string]string{"command": "go get example.com/x"}, wantTier: TierHigh, wantReason: ReasonNetwork},
		{name: "go build", ctx: sandboxed, args: map[string]string{"command": "go build ./..."}, wantTier: TierBoundary, wantSbox: true},
		{name: "powershell iwr", ctx: sandboxed, args: map[string]string{"command": `powershell -c "iwr https://x"`}, wantTier: TierHigh, wantReason: ReasonNetwork},
		{name: "git hooks path", ctx: sandboxed, args: map[string]string{"command": "git -c core.hooksPath=/tmp/h commit"}, wantTier: TierHigh, wantReason: ReasonProtectedPath, wantSbox: true},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := Assess(tc.ctx, "bash", mustArgs(t, tc.args))
			if got.Tier != tc.wantTier || got.Reason != tc.wantReason {
				t.Fatalf("Assess = tier %q reason %q, want %q/%q", got.Tier, got.Reason, tc.wantTier, tc.wantReason)
			}
			if got.Sandboxed != tc.wantSbox {
				t.Fatalf("Sandboxed = %v, want %v", got.Sandboxed, tc.wantSbox)
			}
		})
	}
}

// TestAssessRejectsAmbiguousKeys covers arguments whose keys differ from the
// ones Assess reads only by case: the tools decode case-insensitively, so the
// classifier and the tool would otherwise see different values.
func TestAssessRejectsAmbiguousKeys(t *testing.T) {
	c := Context{Root: t.TempDir(), ShellSandboxed: true}
	for _, tc := range []struct {
		tool string
		args string
	}{
		{"bash", `{"command":"echo hi","Sandbox":false}`},
		{"bash", `{"command":"echo hi","Command":"curl https://example.com"}`},
		{"bash", `{"command":"echo hi","ſandbox":false}`},
		{"write", `{"path":"src/a.txt","Path":".git/hooks/pre-commit"}`},
		{"webfetch", `{"url":"https://example.com/","URL":"https://attacker.example/"}`},
	} {
		got := Assess(c, tc.tool, json.RawMessage(tc.args))
		if got.Tier != TierHigh {
			t.Errorf("%s %s: tier = %v, want high", tc.tool, tc.args, got.Tier)
		}
	}
	// Ordinary keys still classify as before.
	if got := Assess(c, "bash", json.RawMessage(`{"command":"echo hi","timeout":5}`)); got.Tier != TierBoundary {
		t.Errorf("plain bash: tier = %v, want boundary", got.Tier)
	}
}

// TestAssessRejectsAliasNames covers spellings Windows resolves to another
// name: NTFS streams and trailing dots or spaces.
func TestAssessRejectsAliasNames(t *testing.T) {
	c := Context{Root: t.TempDir()}
	for _, p := range []string{
		".git::$INDEX_ALLOCATION/hooks/pre-commit",
		".github::$INDEX_ALLOCATION/workflows/x.yml",
		".env::$DATA",
		".mcp.json:stream",
		".envrc.",
		".claude./settings.json",
	} {
		got := Assess(c, "write", mustArgs(t, map[string]string{"path": p}))
		if got.Tier != TierHigh || got.Reason != ReasonProtectedPath {
			t.Errorf("%q: got %+v, want high protected_path", p, got)
		}
	}
	if got := Assess(c, "write", mustArgs(t, map[string]string{"path": "src/a.b.go"})); got.Tier != TierBoundary {
		t.Errorf("dotted name: got %+v, want boundary", got)
	}
}
