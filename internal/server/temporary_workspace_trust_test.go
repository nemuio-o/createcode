package server

import (
	"path/filepath"
	"testing"

	"github.com/nemuio-o/createcode/internal/workspacetrust"
)

func TestTrustTemporaryWorkspaceRootTrustsOnlyWithoutADecision(t *testing.T) {
	dir := workspacetrust.IsolateForTest(t)
	root := filepath.Join(dir, "CreateCode", "workspaces")
	if err := trustTemporaryWorkspaceRoot(root); err != nil {
		t.Fatal(err)
	}
	if !workspacetrust.IsTrusted(filepath.Join(root, "ses_0123456789abcdef")) {
		t.Fatal("a private-section workspace must be trusted through its root")
	}

	// An explicit "not trusted" decision by the user is never overwritten.
	other := filepath.Join(dir, "other", "workspaces")
	if err := workspacetrust.Set(filepath.Dir(other), false); err != nil {
		t.Fatal(err)
	}
	if err := trustTemporaryWorkspaceRoot(other); err != nil {
		t.Fatal(err)
	}
	if workspacetrust.IsTrusted(other) {
		t.Fatal("the user's not-trusted decision on a parent must win")
	}
}
