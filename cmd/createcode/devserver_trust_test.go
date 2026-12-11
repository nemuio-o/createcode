package main

import (
	"testing"

	"github.com/nemuio-o/createcode/internal/workspacetrust"
)

func TestDevserverStartAllowed(t *testing.T) {
	workspacetrust.IsolateForTest(t)
	root := t.TempDir()

	if err := devserverStartAllowed(root, false); err == nil {
		t.Fatal("an untrusted folder must refuse to start the dev server")
	}
	if err := devserverStartAllowed(root, true); err != nil {
		t.Fatalf("--allow-untrusted must permit the start: %v", err)
	}

	workspacetrust.TrustForTest(t, root)
	if err := devserverStartAllowed(root, false); err != nil {
		t.Fatalf("a trusted folder must permit the start: %v", err)
	}
}
