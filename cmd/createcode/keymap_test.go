package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nemuio-o/createcode/internal/keymap"
)

func TestKeymapCLI(t *testing.T) {
	isolateHomeDir(t)
	userPath := filepath.Join(t.TempDir(), "keymap.json")
	t.Setenv("CREATECODE_KEYMAP", userPath)
	root := t.TempDir()

	var err error
	out := captureStdout(t, func() {
		err = keymapCmd([]string{"list", "--cwd", root})
	})
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []string{"palette.open", "ctrl+shift+p", "user:", "project:"} {
		if !strings.Contains(out, want) {
			t.Fatalf("list output missing %q:\n%s", want, out)
		}
	}

	out = captureStdout(t, func() {
		err = keymapCmd([]string{"set", "palette.open", "Shift+Ctrl+K", "--cwd", root})
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "palette.open: ctrl+shift+k") {
		t.Fatalf("set output = %q", out)
	}
	saved, err := keymap.Load(userPath)
	if err != nil {
		t.Fatal(err)
	}
	if len(saved.Bindings) != 1 || saved.Bindings[0].Key != "ctrl+shift+k" {
		t.Fatalf("saved = %+v", saved)
	}

	out = captureStdout(t, func() {
		err = keymapCmd([]string{"list", "--cwd", root, "--json"})
	})
	if err != nil {
		t.Fatal(err)
	}
	var resolved keymap.Resolution
	if err := json.Unmarshal([]byte(out), &resolved); err != nil {
		t.Fatalf("list --json: %v\n%s", err, out)
	}
	if resolved.Version != 1 || len(resolved.Bindings) != 10 {
		t.Fatalf("resolved = %+v", resolved)
	}

	if err := keymapCmd([]string{"set", "nope", "ctrl+y"}); err == nil {
		t.Fatal("unknown binding accepted")
	}
	if err := keymapCmd([]string{"set", "session.new", "hyper+y"}); err == nil {
		t.Fatal("invalid key accepted")
	}

	out = captureStdout(t, func() {
		err = keymapCmd([]string{"validate", "--cwd", root})
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "ok: 10 bindings resolved") {
		t.Fatalf("validate output = %q", out)
	}

	out = captureStdout(t, func() {
		err = keymapCmd([]string{"reset"})
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "reset user keymap") {
		t.Fatalf("reset output = %q", out)
	}
	if _, err := os.Stat(userPath); !os.IsNotExist(err) {
		t.Fatalf("user keymap still exists: %v", err)
	}

	out = captureStdout(t, func() {
		err = keymapCmd([]string{"list", "--cwd", root})
	})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, "ctrl+shift+p") {
		t.Fatalf("default binding not restored:\n%s", out)
	}
}
