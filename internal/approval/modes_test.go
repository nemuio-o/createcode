package approval

import (
	"bufio"
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nemuio-o/createcode/internal/risk"
	"github.com/nemuio-o/createcode/internal/workspacetrust"
)

func TestClassifyCommand(t *testing.T) {
	deny := []string{"rm -rf *", "git push *"}
	cases := []struct {
		name string
		cmd  string
		want bool
	}{
		{"git status", "git status", true},
		{"git status short", "git status --short", true},
		{"git status porcelain", "git status --porcelain", true},
		{"git diff", "git diff", true},
		{"git diff stat", "git diff --stat", true},
		{"git diff cached", "git diff --cached", true},
		{"git log", "git log", true},
		{"git log oneline", "git log --oneline", true},
		{"git show", "git show", true},
		{"git show stat", "git show --stat", true},
		{"go build", "go build", true},
		{"go build all", "go build ./...", true},
		{"go vet", "go vet", true},
		{"go vet all", "go vet ./...", true},
		{"go test", "go test", true},
		{"go test all", "go test ./...", true},
		{"go test count", "go test ./... -count=1", true},
		{"ls", "ls", true},
		{"dir", "dir", true},
		{"cat", "cat", true},
		{"type", "type", true},
		{"Get-Content", "Get-Content", true},
		{"node version", "node --version", true},
		{"extra whitespace", "  git   status  ", true},
		{"unlisted flag", "ls -la", false},
		{"unlisted argument", "git show HEAD", false},
		{"unlisted subcommand", "git push", false},
		{"unlisted command", "rm -rf /", false},
		{"empty", "", false},
		{"semicolon", "ls; rm -rf /", false},
		{"double ampersand", "ls && rm -rf /", false},
		{"pipe", "ls | more", false},
		{"redirect out", "cat README.md > out.txt", false},
		{"redirect append", "cat README.md >> out.txt", false},
		{"redirect in", "cat < README.md", false},
		{"command substitution", "echo $(whoami)", false},
		{"backtick substitution", "echo `whoami`", false},
		{"newline chain", "ls\nrm -rf /", false},
		{"background", "ls &", false},
		{"stderr redirect", "go test ./... 2>&1", false},
		{"double pipe", "ls || rm -rf /", false},
		{"deny wins over allowlist", "git status", false},
	}
	// The last case reuses an allowlisted command to prove a deny pattern wins;
	// it gets the matching pattern only for that entry.
	for _, tc := range cases {
		patterns := deny
		if tc.name == "deny wins over allowlist" {
			patterns = []string{"git status"}
		}
		got := ClassifyCommand(tc.cmd, patterns)
		if got.Auto != tc.want {
			t.Errorf("%s: ClassifyCommand(%q) auto = %v (%s), want %v", tc.name, tc.cmd, got.Auto, got.Reason, tc.want)
		}
		if !got.Auto && got.Reason == "" {
			t.Errorf("%s: refused command has no reason", tc.name)
		}
	}
}

func TestParseModeDefaultsToSandbox(t *testing.T) {
	for _, raw := range []string{"", "  ", "sandbox", "AUTO"} {
		if got := ParseMode(raw); got != ModeSandbox {
			t.Errorf("ParseMode(%q) = %q, want sandbox", raw, got)
		}
	}
	for _, raw := range []string{"ask", "ASK", "unknown", "yes"} {
		if got := ParseMode(raw); got != ModeAsk {
			t.Errorf("ParseMode(%q) = %q, want ask", raw, got)
		}
	}
	if got := ParseMode("classify"); got != ModeClassify {
		t.Errorf("ParseMode(classify) = %q", got)
	}
	if got := ParseMode("bypass"); got != ModeBypass {
		t.Errorf("ParseMode(bypass) = %q", got)
	}
}

func TestModeFromEnv(t *testing.T) {
	t.Setenv("CREATECODE_APPROVAL_MODE", "")
	if got := ModeFromEnv(false); got != ModeSandbox {
		t.Fatalf("default mode = %q, want sandbox", got)
	}
	t.Setenv("CREATECODE_APPROVAL_MODE", "ask")
	if got := ModeFromEnv(false); got != ModeAsk {
		t.Fatalf("env ask = %q", got)
	}
	t.Setenv("CREATECODE_APPROVAL_MODE", "classify")
	if got := ModeFromEnv(false); got != ModeClassify {
		t.Fatalf("env classify = %q", got)
	}
	t.Setenv("CREATECODE_APPROVAL_MODE", "nonsense")
	if got := ModeFromEnv(false); got != ModeAsk {
		t.Fatalf("unknown env = %q, want ask", got)
	}
	t.Setenv("CREATECODE_APPROVAL_MODE", "")
	if got := ModeFromEnv(true); got != ModeBypass {
		t.Fatalf("--yolo = %q, want bypass", got)
	}
}

type recordingApprover struct {
	calls int
	allow bool
}

func (r *recordingApprover) Approve(context.Context, string, json.RawMessage) (bool, error) {
	r.calls++
	return r.allow, nil
}

func TestModeApproverAskDelegatesEverything(t *testing.T) {
	base := &recordingApprover{allow: true}
	p := NewPolicy(base, nil, nil)
	m := WithMode(p, ModeAsk, nil)
	if ok, err := m.Approve(context.Background(), "bash", cmdArgs("git status")); err != nil || !ok {
		t.Fatalf("approve = %v, %v", ok, err)
	}
	if base.calls != 1 {
		t.Fatalf("ask mode delegated %d times, want 1", base.calls)
	}
}

func TestModeApproverClassify(t *testing.T) {
	base := &recordingApprover{}
	p := NewPolicy(base, nil, nil)
	m := WithMode(p, ModeClassify, nil)
	if ok, err := m.Approve(context.Background(), "bash", cmdArgs("git status")); err != nil || !ok {
		t.Fatalf("read-only command = %v, %v", ok, err)
	}
	if base.calls != 0 {
		t.Fatalf("classifier delegated a read-only command")
	}
	if ok, _ := m.Approve(context.Background(), "bash", cmdArgs("git push")); ok {
		t.Fatal("unlisted command was auto-approved")
	}
	if base.calls != 1 {
		t.Fatalf("unlisted command delegated %d times, want 1", base.calls)
	}
	if ok, _ := m.Approve(context.Background(), "write", cmdArgs("")); ok {
		t.Fatal("write tool was auto-approved by classify")
	}
	if base.calls != 2 {
		t.Fatalf("write tool delegated %d times, want 2", base.calls)
	}
}

func TestModeApproverClassifyRespectsDeny(t *testing.T) {
	base := &recordingApprover{allow: true}
	p := ParsePolicy(base, []byte("deny_cmd = git status\n"))
	m := WithMode(p, ModeClassify, nil)
	if ok, _ := m.Approve(context.Background(), "bash", cmdArgs("git status")); ok {
		t.Fatal("deny list lost to the read-only allowlist")
	}
	if base.calls != 0 {
		t.Fatal("deny was delegated instead of refused")
	}
}

func TestModeApproverBypass(t *testing.T) {
	base := &recordingApprover{}
	p := NewPolicy(base, nil, nil)
	m := WithMode(p, ModeBypass, nil)
	if ok, err := m.Approve(context.Background(), "write", nil); err != nil || !ok {
		t.Fatalf("bypass write = %v, %v", ok, err)
	}
	if base.calls != 0 {
		t.Fatal("bypass delegated to the base approver")
	}
}

func TestModeApproverBypassDenyWins(t *testing.T) {
	p := ParsePolicy(Auto{}, []byte("deny_cmd = rm -rf *\ndeny = write\n"))
	m := WithMode(p, ModeBypass, nil)
	if ok, _ := m.Approve(context.Background(), "bash", cmdArgs("rm -rf /")); ok {
		t.Fatal("bypass approved a denied command")
	}
	if ok, _ := m.Approve(context.Background(), "write", cmdArgs("")); ok {
		t.Fatal("bypass approved a denied tool")
	}
	if ok, _ := m.Approve(context.Background(), "bash", cmdArgs("ls")); !ok {
		t.Fatal("bypass refused an undennied command")
	}
}

func TestModeApproverAuditLog(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "audit", "approvals.log")
	audit := &AuditLog{Path: path}
	p := ParsePolicy(Auto{}, []byte("deny_cmd = rm -rf *\n"))
	m := WithMode(p, ModeBypass, audit)
	if _, err := m.Approve(context.Background(), "bash", cmdArgs("ls")); err != nil {
		t.Fatalf("approve: %v", err)
	}
	if _, err := m.Approve(context.Background(), "bash", cmdArgs("rm -rf /")); err != nil {
		t.Fatalf("deny: %v", err)
	}
	f, err := os.Open(path)
	if err != nil {
		t.Fatalf("audit log: %v", err)
	}
	defer f.Close()
	var entries []AuditEntry
	sc := bufio.NewScanner(f)
	for sc.Scan() {
		var e AuditEntry
		if err := json.Unmarshal(sc.Bytes(), &e); err != nil {
			t.Fatalf("audit line %q: %v", sc.Text(), err)
		}
		entries = append(entries, e)
	}
	if len(entries) != 2 {
		t.Fatalf("audit entries = %d, want 2", len(entries))
	}
	if entries[0].Decision != "allow" || entries[0].Mode != string(ModeBypass) || entries[0].Reason == "" {
		t.Fatalf("allow entry = %+v", entries[0])
	}
	if entries[1].Decision != "deny" || entries[1].Reason != "deny list" {
		t.Fatalf("deny entry = %+v", entries[1])
	}
	if entries[0].Command != "ls" || entries[1].Time == "" {
		t.Fatalf("audit entry fields = %+v, %+v", entries[0], entries[1])
	}
}

func TestModeApproverNilPolicyDenies(t *testing.T) {
	m := WithMode(nil, ModeBypass, nil)
	if ok, err := m.Approve(context.Background(), "bash", cmdArgs("ls")); ok || err != nil {
		t.Fatalf("nil policy = %v, %v, want a refusal", ok, err)
	}
	if got := m.Decide("bash", cmdArgs("ls")); got != DecisionDefer {
		t.Fatalf("nil policy decide = %v", got)
	}
}

func TestAuditLogRecordNoPath(t *testing.T) {
	a := &AuditLog{}
	if err := a.Record(AuditEntry{Decision: "allow"}); err != nil {
		t.Fatalf("empty path: %v", err)
	}
	var nilLog *AuditLog
	if err := nilLog.Record(AuditEntry{Decision: "allow"}); err != nil {
		t.Fatalf("nil log: %v", err)
	}
}

func TestClassifyCommandReasonMentionsControl(t *testing.T) {
	if got := ClassifyCommand("ls | more", nil); !strings.Contains(got.Reason, "control") {
		t.Fatalf("reason = %q", got.Reason)
	}
}

type reasonRecordingApprover struct {
	calls  int
	reason string
	allow  bool
}

func (r *reasonRecordingApprover) Approve(context.Context, string, json.RawMessage) (bool, error) {
	r.calls++
	return r.allow, nil
}

func (r *reasonRecordingApprover) ApproveWithReason(_ context.Context, _ string, _ json.RawMessage, reason string) (bool, error) {
	r.calls++
	r.reason = reason
	return r.allow, nil
}

func pathArgs(path string) json.RawMessage {
	b, _ := json.Marshal(map[string]string{"path": path})
	return json.RawMessage(b)
}

func TestModeApproverSandboxBoundary(t *testing.T) {
	root := t.TempDir()
	riskCtx := &risk.Context{Root: root, ShellSandboxed: true}
	base := &reasonRecordingApprover{allow: true}
	m := WithMode(NewPolicy(base, nil, nil), ModeSandbox, nil).WithRisk(riskCtx)
	if got := m.Decide("write", pathArgs("src/a.go")); got != DecisionSandboxAllow {
		t.Fatalf("Decide = %v, want DecisionSandboxAllow", got)
	}
	ok, err := m.ApproveWithReason(context.Background(), "write", pathArgs("src/a.go"), ReasonToolRequiresApproval)
	if err != nil || !ok {
		t.Fatalf("approve = %v, %v", ok, err)
	}
	if base.calls != 0 {
		t.Fatalf("sandbox boundary write reached the base approver %d times", base.calls)
	}
}

func TestModeApproverSandboxDelegatesNetworkAndEscape(t *testing.T) {
	cases := []struct {
		name   string
		tool   string
		args   json.RawMessage
		reason string
	}{
		{name: "network", tool: "bash", args: cmdArgs("curl x"), reason: "risk_network"},
		{name: "workspace escape", tool: "write", args: pathArgs("../x"), reason: "risk_outside_workspace"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			base := &reasonRecordingApprover{allow: true}
			m := WithMode(NewPolicy(base, nil, nil), ModeSandbox, nil).WithRisk(&risk.Context{
				Root:           t.TempDir(),
				ShellSandboxed: true,
			})
			if ok, err := m.Approve(context.Background(), tc.tool, tc.args); err != nil || !ok {
				t.Fatalf("approve = %v, %v", ok, err)
			}
			if base.calls != 1 || base.reason != tc.reason {
				t.Fatalf("base calls=%d reason=%q, want %q", base.calls, base.reason, tc.reason)
			}
		})
	}
}

func TestModeApproverSandboxRepeatedCallAsks(t *testing.T) {
	base := &reasonRecordingApprover{allow: true}
	m := WithMode(NewPolicy(base, nil, nil), ModeSandbox, nil).WithRisk(&risk.Context{
		Root:           t.TempDir(),
		ShellSandboxed: true,
	})
	if ok, err := m.ApproveWithReason(context.Background(), "write", pathArgs("src/a.go"), ReasonRepeatedToolCall); err != nil || !ok {
		t.Fatalf("approve = %v, %v", ok, err)
	}
	if base.calls != 1 || base.reason != ReasonRepeatedToolCall {
		t.Fatalf("base calls=%d reason=%q, want %q", base.calls, base.reason, ReasonRepeatedToolCall)
	}
}

func TestModeApproverSandboxDenyWins(t *testing.T) {
	base := &reasonRecordingApprover{allow: true}
	m := WithMode(ParsePolicy(base, []byte("deny = write\n")), ModeSandbox, nil).WithRisk(&risk.Context{
		Root:           t.TempDir(),
		ShellSandboxed: true,
	})
	if ok, _ := m.Approve(context.Background(), "write", pathArgs("src/a.go")); ok {
		t.Fatal("deny list lost to the sandbox boundary")
	}
	if base.calls != 0 {
		t.Fatal("denied call was delegated to the base approver")
	}
}

func TestModeApproverSandboxUntrustedWorkspace(t *testing.T) {
	workspacetrust.IsolateForTest(t)
	root := t.TempDir()
	riskCtx := &risk.Context{Root: root, ShellSandboxed: true}

	bashBase := &reasonRecordingApprover{allow: true}
	bash := WithMode(LoadPolicy(bashBase, root), ModeSandbox, nil).WithRisk(riskCtx)
	if _, err := bash.Approve(context.Background(), "bash", cmdArgs("go test ./...")); err != nil {
		t.Fatalf("approve bash: %v", err)
	}
	if bashBase.calls != 1 || bashBase.reason != ReasonUntrustedWorkspace {
		t.Fatalf("base calls=%d reason=%q, want %q", bashBase.calls, bashBase.reason, ReasonUntrustedWorkspace)
	}

	writeBase := &reasonRecordingApprover{allow: true}
	write := WithMode(LoadPolicy(writeBase, root), ModeSandbox, nil).WithRisk(riskCtx)
	if ok, err := write.Approve(context.Background(), "write", pathArgs("src/a.go")); err != nil || !ok {
		t.Fatalf("approve write = %v, %v", ok, err)
	}
	if writeBase.calls != 0 {
		t.Fatalf("boundary write in an untrusted workspace reached the base approver %d times", writeBase.calls)
	}
}

func TestModeApproverSandboxWithoutRiskBehavesLikeAsk(t *testing.T) {
	base := &reasonRecordingApprover{allow: true}
	m := WithMode(NewPolicy(base, nil, nil), ModeSandbox, nil)
	if ok, err := m.ApproveWithReason(context.Background(), "write", pathArgs("src/a.go"), ReasonToolRequiresApproval); err != nil || !ok {
		t.Fatalf("approve = %v, %v", ok, err)
	}
	if base.calls != 1 || base.reason != ReasonToolRequiresApproval {
		t.Fatalf("base calls=%d reason=%q, want %q", base.calls, base.reason, ReasonToolRequiresApproval)
	}
}
