package approval

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/nemuio-o/createcode/internal/workspacetrust"
)

func writePermissions(t *testing.T, root, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(root, ".createcode"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".createcode", "permissions"), []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestRestrictedModeIgnoresRepositoryAllows(t *testing.T) {
	workspacetrust.IsolateForTest(t)
	root := t.TempDir()
	writePermissions(t, root, "allow=bash\nallow_cmd=rm -rf *\nallow=edit:**\ndeny=write\n")
	p := LoadPolicy(Deny{}, root)
	if p.Allowed("bash") {
		t.Fatal("an untrusted repository must not pre-approve bash")
	}
	if len(p.allowCMDs) != 0 || len(p.allowPats) != 0 {
		t.Fatalf("untrusted allow_cmd/allow patterns leaked: %v %v", p.allowCMDs, p.allowPats)
	}
	if ok, _ := p.Approve(context.Background(), "bash", nil); ok {
		t.Fatal("bash must fall through to the base approver in Restricted Mode")
	}
	if !p.Denied("write") {
		t.Fatal("deny rules from an untrusted repository must still apply")
	}
}

func TestClassifyRestrictedFallsThroughForRepositoryCode(t *testing.T) {
	workspacetrust.IsolateForTest(t)
	root := t.TempDir()

	base := &recordingApprover{allow: true}
	untrusted := WithMode(LoadPolicy(base, root), ModeClassify, nil)
	if ok, err := untrusted.Approve(context.Background(), "bash", cmdArgs("go test ./...")); err != nil || !ok {
		t.Fatalf("untrusted go test = %v, %v", ok, err)
	}
	if base.calls != 1 {
		t.Fatalf("untrusted classifies must fall through to the prompt, base calls = %d", base.calls)
	}

	workspacetrust.TrustForTest(t, root)
	base = &recordingApprover{allow: true}
	trusted := WithMode(LoadPolicy(base, root), ModeClassify, nil)
	if ok, err := trusted.Approve(context.Background(), "bash", cmdArgs("go test ./...")); err != nil || !ok {
		t.Fatalf("trusted go test = %v, %v", ok, err)
	}
	if base.calls != 0 {
		t.Fatalf("trusted repository code must auto-approve, base calls = %d", base.calls)
	}
}

func TestClassifyRestrictedStillAllowsReadOnlyCommands(t *testing.T) {
	workspacetrust.IsolateForTest(t)
	root := t.TempDir()
	base := &recordingApprover{allow: true}
	m := WithMode(LoadPolicy(base, root), ModeClassify, nil)
	for _, cmd := range []string{"git status", "ls"} {
		if ok, err := m.Approve(context.Background(), "bash", cmdArgs(cmd)); err != nil || !ok {
			t.Fatalf("%s = %v, %v", cmd, ok, err)
		}
	}
	if base.calls != 0 {
		t.Fatalf("read-only commands must stay auto-approved, base calls = %d", base.calls)
	}
}

func TestTrustedParentEnablesRepositoryAllows(t *testing.T) {
	workspacetrust.IsolateForTest(t)
	parent := t.TempDir()
	root := filepath.Join(parent, "repo")
	writePermissions(t, root, "allow=bash\n")
	if err := workspacetrust.Set(parent, true); err != nil {
		t.Fatal(err)
	}
	if !LoadPolicy(Deny{}, root).Allowed("bash") {
		t.Fatal("trust granted on the parent folder should enable the repository allow")
	}
	if err := workspacetrust.Set(root, false); err != nil {
		t.Fatal(err)
	}
	if LoadPolicy(Deny{}, root).Allowed("bash") {
		t.Fatal("revoking the repository must win over the trusted parent")
	}
}
