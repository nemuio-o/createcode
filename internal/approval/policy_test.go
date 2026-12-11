package approval

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"testing"

	"github.com/nemuio-o/createcode/internal/workspacetrust"
)

func TestPolicyDenyBeatsAllowAndBase(t *testing.T) {
	p := NewPolicy(Auto{}, []string{"bash"}, []string{"bash"})
	ok, err := p.Approve(context.Background(), "bash", nil)
	if err != nil || ok {
		t.Fatalf("denied tool must be rejected even if also allowed: %v, %v", ok, err)
	}
}

func TestPolicyDenyBeatsAuto(t *testing.T) {
	p := NewPolicy(Auto{}, nil, []string{"bash"})
	if ok, _ := p.Approve(context.Background(), "bash", nil); ok {
		t.Fatal("deny must override an auto-approving base")
	}
	// Unlisted tools fall through to the auto base.
	if ok, _ := p.Approve(context.Background(), "write", nil); !ok {
		t.Fatal("unlisted tool should delegate to the base")
	}
}

func TestPolicyAllowSkipsPrompt(t *testing.T) {
	// A CLI base over empty input rejects on EOF; allow must short-circuit it.
	base := &CLI{In: emptyReader{}, Out: discard{}}
	p := NewPolicy(base, []string{"read"}, nil)
	if ok, err := p.Approve(context.Background(), "read", nil); err != nil || !ok {
		t.Fatalf("allowed tool must be accepted without prompting: %v, %v", ok, err)
	}
	if !p.Allowed("read") || p.Denied("read") {
		t.Fatal("allowed should report true / denied false")
	}
}

func TestPolicyEmptyDelegates(t *testing.T) {
	p := NewPolicy(Auto{}, nil, nil)
	if ok, _ := p.Approve(context.Background(), "anything", nil); !ok {
		t.Fatal("empty policy should delegate to the base")
	}
}

func TestParsePolicy(t *testing.T) {
	data := []byte("# comment\nallow=read, grep\n\ndeny=bash write\nunknown=x\n")
	p := ParsePolicy(nil, data)
	for _, tool := range []string{"read", "grep"} {
		if !p.Allowed(tool) {
			t.Fatalf("%s should be allowed", tool)
		}
	}
	for _, tool := range []string{"bash", "write"} {
		if !p.Denied(tool) {
			t.Fatalf("%s should be denied", tool)
		}
	}
	// nil base + unlisted => rejected.
	if ok, _ := p.Approve(context.Background(), "mcp", nil); ok {
		t.Fatal("unlisted tool with nil base must be rejected")
	}
}

func TestLoadPolicyFileAndEnv(t *testing.T) {
	dir := t.TempDir()
	workspacetrust.TrustForTest(t, dir)
	if err := os.MkdirAll(filepath.Join(dir, ".createcode"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".createcode", "permissions"), []byte("allow=read\ndeny=bash\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CREATECODE_ALLOW", "grep")
	t.Setenv("CREATECODE_DENY", "mcp")
	p := LoadPolicy(Auto{}, dir)
	if !p.Allowed("read") || !p.Allowed("grep") {
		t.Fatalf("file+env allow not merged: %+v", p.allow)
	}
	if !p.Denied("bash") || !p.Denied("mcp") {
		t.Fatalf("file+env deny not merged: %+v", p.deny)
	}
	// deny still overrides the auto base.
	if ok, _ := p.Approve(context.Background(), "mcp", nil); ok {
		t.Fatal("merged deny must override Auto")
	}
}

type emptyReader struct{}

func (emptyReader) Read([]byte) (int, error) { return 0, os.ErrClosed }

type discard struct{}

func (discard) Write(p []byte) (int, error) { return len(p), nil }

func TestParsePolicyInlineCommentAndCase(t *testing.T) {
	p := ParsePolicy(nil, []byte("allow=Read,GREP # tools to allow\ndeny=Bash\n"))
	if !p.Allowed("read") || !p.Allowed("grep") {
		t.Fatalf("allow case/comment not handled: %+v", p.allow)
	}
	if !p.Denied("bash") {
		t.Fatalf("deny case not handled: %+v", p.deny)
	}
	if p.Allowed("tools") || p.Allowed("to") || p.Allowed("allow") {
		t.Fatalf("inline comment leaked into allow: %+v", p.allow)
	}
}

func TestPolicyPathDenyBeatsAllowAndAuto(t *testing.T) {
	p := ParsePolicy(Auto{}, []byte("allow=write\ndeny_path=secrets/**,*.env\n"))
	if ok, _ := p.Approve(context.Background(), "write", json.RawMessage(`{"path":"secrets/token.txt","content":"x"}`)); ok {
		t.Fatal("a path deny must beat the allow list")
	}
	if ok, _ := p.Approve(context.Background(), "write", json.RawMessage(`{"path":"config.env"}`)); ok {
		t.Fatal("a base-name *.env deny must apply")
	}
	if ok, _ := p.Approve(context.Background(), "write", json.RawMessage(`{"path":"src/main.go"}`)); !ok {
		t.Fatal("a non-denied path should still be allowed")
	}
	// deny_path does not affect tools without a path argument.
	if ok, _ := p.Approve(context.Background(), "bash", json.RawMessage(`{"command":"ls"}`)); !ok {
		t.Fatal("a tool without a path should fall through to Auto")
	}
}

func TestMatchPath(t *testing.T) {
	cases := []struct {
		pat, p string
		want   bool
	}{
		{"**", "a/b/c", true},
		{"secrets/**", "secrets/x", true},
		{"secrets/**", "secrets", true},
		{"secrets/**", "src/x", false},
		{"*.env", "cfg.env", true},
		{"*.env", "dir/cfg.env", true},
		{"docs/*.md", "docs/a.md", true},
		{"docs/*.md", "docs/sub/a.md", false},
		{"C:/Windows/**", `c:\windows\system32`, true},
		{"C:/Windows/**", `C:\Windows`, true},
		{"c:/windows/**", "C:/WINDOWS/System32/drivers/etc/hosts", true},
		{"secrets/**", "Secrets/Token.txt", true},
		{"secrets/**", "./secrets/a", true},
		{"secrets/", "secrets", true},
		{"secrets", "secrets/", true},
		{"secrets//**", "secrets/a", true},
		{"*.ENV", "cfg.env", true},
		{"*.env", `"config.env"`, true},
		{"secrets/*.txt", `Secrets\A.TXT`, true},
		{"secrets/**", "C:/x/secrets/a", false},
		{"C:/Windows/**", `C:\WindowsApps\x`, false},
	}
	for _, c := range cases {
		if got := MatchPath(c.pat, c.p); got != c.want {
			t.Errorf("MatchPath(%q, %q) = %v, want %v", c.pat, c.p, got, c.want)
		}
	}
}

func TestLoadPolicyDenyPathsFileAndEnv(t *testing.T) {
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, ".createcode"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".createcode", "permissions"), []byte("deny_path=secrets/**\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CREATECODE_DENY_PATHS", "*.pem")
	p := LoadPolicy(Auto{}, dir)
	if ok, _ := p.Approve(context.Background(), "write", json.RawMessage(`{"path":"secrets/a"}`)); ok {
		t.Fatal("file deny_path not applied")
	}
	if ok, _ := p.Approve(context.Background(), "write", json.RawMessage(`{"path":"key.pem"}`)); ok {
		t.Fatal("env deny_path not applied")
	}
}

func TestDeniedCallPathDenyForReadTool(t *testing.T) {
	p := ParsePolicy(Auto{}, []byte("deny_path=secrets/**\n"))
	if !p.DeniedCall("read", json.RawMessage(`{"path":"secrets/a"}`)) {
		t.Fatal("reading a denied path must be denied (read does not require approval)")
	}
	if p.DeniedCall("read", json.RawMessage(`{"path":"src/a"}`)) {
		t.Fatal("a non-denied path should pass")
	}
	if p.DeniedCall("bash", nil) {
		t.Fatal("bash is not on the deny list")
	}
}

func TestDecideGlobsAndAskPrecedence(t *testing.T) {
	p := ParsePolicy(Auto{}, []byte("allow=mcp__demo__*\nask=mcp__demo__danger\ndeny=mcp__demo__drop\n"))
	if d := p.Decide("mcp__demo__echo", nil); d != DecisionAllow {
		t.Fatalf("glob allow = %v", d)
	}
	if d := p.Decide("mcp__demo__danger", nil); d != DecisionAsk {
		t.Fatalf("ask must beat allow glob = %v", d)
	}
	if d := p.Decide("mcp__demo__drop", nil); d != DecisionDeny {
		t.Fatalf("deny must beat allow glob = %v", d)
	}
	if d := p.Decide("read", nil); d != DecisionDefer {
		t.Fatalf("unlisted = %v, want defer", d)
	}
}

func TestDecideAskOverridesAutoBase(t *testing.T) {
	p := ParsePolicy(Auto{}, []byte("ask=write\n"))
	ok, err := p.Approve(context.Background(), "write", json.RawMessage(`{}`))
	if err != nil || !ok {
		t.Fatalf("ask should delegate to the base (Auto allows): %v %v", ok, err)
	}
	p = ParsePolicy(Deny{}, []byte("ask=write\n"))
	if ok, _ := p.Approve(context.Background(), "write", nil); ok {
		t.Fatal("ask with denying base must not silently allow")
	}
}

func TestBuildModeAllowsWorkspaceEditsButKeepsExplicitAskAndDeny(t *testing.T) {
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, ".createcode"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".createcode", "permissions"), []byte("ask=edit\ndeny=write\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	base := Deny{}
	build := LoadPolicyForMode(base, root, "build")
	if got := build.Decide("write", json.RawMessage(`{"path":"src/main.go"}`)); got != DecisionDeny {
		t.Fatalf("build write decision = %v, want deny", got)
	}
	if got := build.Decide("edit", json.RawMessage(`{"path":"src/main.go"}`)); got != DecisionAsk {
		t.Fatalf("build edit decision = %v, want ask", got)
	}
	if got := build.Decide("replace", json.RawMessage(`{"path":"src/main.go"}`)); got != DecisionAllow {
		t.Fatalf("build replace decision = %v, want allow", got)
	}
	plan := LoadPolicyForMode(base, root, "plan")
	if got := plan.Decide("replace", json.RawMessage(`{"path":"src/main.go"}`)); got != DecisionDefer {
		t.Fatalf("plan replace decision = %v, want defer", got)
	}
}
