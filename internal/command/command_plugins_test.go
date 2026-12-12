package command

import (
	"path/filepath"
	"testing"

	"github.com/nemuio-o/createcode/internal/plugin"
	"github.com/nemuio-o/createcode/internal/testenv"
)

func isolateHome(t *testing.T) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("APPDATA", filepath.Join(home, "appdata"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, "config"))
	testenv.DisableGoTelemetry(t)
}

func TestLoadPluginCommandsRequireTrust(t *testing.T) {
	isolateHome(t)
	root := t.TempDir()
	write(t, filepath.Join(root, ".claude", "plugins", "p", ".claude-plugin", "plugin.json"), `{"name":"p"}`)
	write(t, filepath.Join(root, ".claude", "plugins", "p", "commands", "review.md"),
		"---\ndescription: plugin review\n---\nPlugin body")

	cmds, _ := Load(root)
	if _, ok := Find(cmds, "p:review"); ok {
		t.Fatal("untrusted plugin commands must not load")
	}

	if err := plugin.SetTrusted(root, "p", true); err != nil {
		t.Fatal(err)
	}
	cmds, _ = Load(root)
	c, ok := Find(cmds, "P:REVIEW")
	if !ok {
		t.Fatalf("plugin command missing: %+v", cmds)
	}
	if c.Name != "p:review" || c.Source != "plugin:p" || c.Description != "plugin review" {
		t.Fatalf("plugin command = %+v", c)
	}
}

func TestNativeCommandWinsOverPlugin(t *testing.T) {
	isolateHome(t)
	root := t.TempDir()
	write(t, filepath.Join(root, ".claude", "plugins", "p", ".claude-plugin", "plugin.json"), `{"name":"p"}`)
	write(t, filepath.Join(root, ".claude", "plugins", "p", "commands", "review.md"), "Plugin body")
	if err := plugin.SetTrusted(root, "p", true); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(root, ".createcode", "commands", "p", "review.md"), "Native body")

	cmds, _ := Load(root)
	c, ok := Find(cmds, "p:review")
	if !ok || c.Source != "createcode" || c.Body != "Native body" {
		t.Fatalf("native command should win: %+v", c)
	}
}
