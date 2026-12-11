package agentdef

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nemuio-o/createcode/internal/plugin"
)

func writeDef(t *testing.T, root, name, content string) {
	t.Helper()
	dir := Dir(root)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, name+".md"), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

// isolateHome points the user dir at an empty temp dir so List/Load only see
// the project dir.
func isolateHome(t *testing.T) {
	t.Helper()
	tmp := t.TempDir()
	t.Setenv("HOME", tmp)
	t.Setenv("USERPROFILE", tmp)
	t.Setenv("APPDATA", filepath.Join(tmp, "appdata"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(tmp, "config"))
}

func TestParseFrontMatter(t *testing.T) {
	isolateHome(t)
	data := []byte("---\nmodel: my-model\nmode: plan\ncwd: /tmp/x\nsystem: head\nfoo: bar\n---\n\nYou are a reviewer.\n")
	def := Parse("rev", data)
	if def.Name != "rev" {
		t.Fatalf("Name = %q", def.Name)
	}
	if def.Model != "my-model" || def.Mode != "plan" || def.CWD != "/tmp/x" {
		t.Fatalf("meta = %+v", def)
	}
	if def.System != "head\n\nYou are a reviewer." {
		t.Fatalf("System = %q", def.System)
	}
}

func TestParseBodyOnly(t *testing.T) {
	def := Parse("rev", []byte("Just a prompt.\n"))
	if def.Model != "" || def.Mode != "" {
		t.Fatalf("meta should be empty: %+v", def)
	}
	if def.System != "Just a prompt." {
		t.Fatalf("System = %q", def.System)
	}
}

func TestParseHeaderOnly(t *testing.T) {
	def := Parse("rev", []byte("---\nmodel: m\n---\n"))
	if def.Model != "m" {
		t.Fatalf("Model = %q", def.Model)
	}
	if def.System != "" {
		t.Fatalf("System = %q, want empty", def.System)
	}
}

func TestParseCRLF(t *testing.T) {
	def := Parse("rev", []byte("---\r\nmodel: m\r\n---\r\n\r\nbody\r\n"))
	if def.Model != "m" || def.System != "body" {
		t.Fatalf("def = %+v", def)
	}
}

func TestParseBOM(t *testing.T) {
	def := Parse("rev", []byte("\ufeff---\nmodel: m\n---\nbody\n"))
	if def.Model != "m" || def.System != "body" {
		t.Fatalf("def = %+v, want a leading BOM ignored", def)
	}
}

// An unterminated front-matter fence is treated as a plain body file.
func TestParseUnterminatedFrontMatter(t *testing.T) {
	def := Parse("rev", []byte("---\nmodel: m\nno closing fence\n"))
	if def.Model != "" {
		t.Fatalf("Model = %q, want empty for unterminated header", def.Model)
	}
	if def.System != "---\nmodel: m\nno closing fence" {
		t.Fatalf("System = %q", def.System)
	}
}

func TestList(t *testing.T) {
	isolateHome(t)
	root := t.TempDir()

	names, err := List(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(names) != 0 {
		t.Fatalf("empty list = %v", names)
	}

	writeDef(t, root, "b", "b")
	writeDef(t, root, "a", "a")
	if err := os.WriteFile(filepath.Join(Dir(root), "skip.txt"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(Dir(root), ".hidden.md"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}

	names, err = List(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(names) != 2 || names[0] != "a" || names[1] != "b" {
		t.Fatalf("list = %v, want [a b]", names)
	}
}

func TestLoad(t *testing.T) {
	isolateHome(t)
	root := t.TempDir()
	writeDef(t, root, "rev", "---\nmodel: m\n---\nbody")

	def, err := Load(root, "rev")
	if err != nil {
		t.Fatal(err)
	}
	if def.Name != "rev" || def.Model != "m" || def.System != "body" {
		t.Fatalf("def = %+v", def)
	}

	if _, err := Load(root, "nope"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("err = %v, want ErrNotFound", err)
	}
	for _, bad := range []string{"../x", "a/b", ""} {
		if _, err := Load(root, bad); !errors.Is(err, ErrNotFound) {
			t.Fatalf("Load(%q) err = %v, want ErrNotFound", bad, err)
		}
	}
}

// The user dir is merged into List, and the project dir overrides it on Load.
func TestListAndLoadUserDir(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	userDir := filepath.Join(home, ".createcode", "agents")
	if err := os.MkdirAll(userDir, 0o755); err != nil {
		t.Fatal(err)
	}
	write := func(dir, name, content string) {
		if err := os.WriteFile(filepath.Join(dir, name+".md"), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(userDir, "u", "---\nmodel: user-model\n---\nuser body")
	write(userDir, "useronly", "user only")
	root := t.TempDir()
	writeDef(t, root, "u", "---\nmodel: project-model\n---\nproject body")
	writeDef(t, root, "p", "project only")

	names, err := List(root)
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"p", "u", "useronly"}
	if len(names) != 3 || names[0] != want[0] || names[1] != want[1] || names[2] != want[2] {
		t.Fatalf("List = %v, want %v", names, want)
	}
	if def, err := Load(root, "u"); err != nil || def.Model != "project-model" {
		t.Fatalf("Load(u) = %+v, err = %v (project should win)", def, err)
	}
	if def, err := Load(root, "useronly"); err != nil || def.System != "user only" {
		t.Fatalf("Load(useronly) = %+v, err = %v", def, err)
	}
}

func writePluginAgent(t *testing.T, userRoot, pluginName, file, content string) {
	t.Helper()
	dir := filepath.Join(userRoot, pluginName)
	if err := os.MkdirAll(filepath.Join(dir, ".claude-plugin"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(dir, "agents"), 0o755); err != nil {
		t.Fatal(err)
	}
	manifest := []byte(`{"name":"` + pluginName + `"}`)
	if err := os.WriteFile(filepath.Join(dir, ".claude-plugin", "plugin.json"), manifest, 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "agents", file+".md"), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestListPluginsAndLoadAgent(t *testing.T) {
	isolateHome(t)
	root := t.TempDir()
	userRoot := t.TempDir()
	t.Setenv("CREATECODE_PLUGIN_ROOTS", userRoot)

	writePluginAgent(t, userRoot, "bplug", "a", "---\nmodel: m-b\nmode: build\ndescription: bee\n---\nbee body")
	writePluginAgent(t, userRoot, "aplug", "z", "---\nmodel: m-a\nmode: plan\n---\naay body")
	writePluginAgent(t, userRoot, "untrusted", "hidden", "hidden body")

	for _, name := range []string{"bplug", "aplug"} {
		if err := plugin.SetTrusted(root, name, true); err != nil {
			t.Fatal(err)
		}
	}

	defs := ListPlugins(root)
	if len(defs) != 2 {
		t.Fatalf("ListPlugins = %+v, want only trusted plugins", defs)
	}
	if defs[0].Name != "aplug:z" || defs[1].Name != "bplug:a" {
		t.Fatalf("order/namespacing = %q, %q", defs[0].Name, defs[1].Name)
	}

	def, err := LoadAgent(root, "bplug:a")
	if err != nil {
		t.Fatalf("LoadAgent(bplug:a): %v", err)
	}
	if def.Name != "bplug:a" || def.Model != "m-b" || def.Mode != "build" || def.Description != "bee" || def.System != "bee body" {
		t.Fatalf("def = %+v", def)
	}
	if _, err := LoadAgent(root, "untrusted:hidden"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("untrusted plugin err = %v, want ErrNotFound", err)
	}
	if _, err := LoadAgent(root, "aplug:missing"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("missing plugin agent err = %v, want ErrNotFound", err)
	}
}

func TestLoadAgentFileNamesUnchanged(t *testing.T) {
	isolateHome(t)
	root := t.TempDir()
	t.Setenv("CREATECODE_PLUGIN_ROOTS", t.TempDir())
	writeDef(t, root, "rev", "---\nmodel: file-model\n---\nfile body")

	def, err := LoadAgent(root, "rev")
	if err != nil {
		t.Fatalf("LoadAgent(rev): %v", err)
	}
	if def.Name != "rev" || def.Model != "file-model" || def.System != "file body" {
		t.Fatalf("def = %+v", def)
	}
	if _, err := LoadAgent(root, "nope"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("err = %v, want ErrNotFound", err)
	}
	for _, bad := range []string{"../x", "a/b", ""} {
		if _, err := LoadAgent(root, bad); !errors.Is(err, ErrNotFound) {
			t.Fatalf("LoadAgent(%q) err = %v, want ErrNotFound", bad, err)
		}
	}
}

func TestParseTools(t *testing.T) {
	def := Parse("rev", []byte("---\ntools: read, grep ,glob,read\n---\nbody"))
	want := []string{"read", "grep", "glob"}
	if len(def.Tools) != len(want) {
		t.Fatalf("Tools = %v, want %v", def.Tools, want)
	}
	for i := range want {
		if def.Tools[i] != want[i] {
			t.Fatalf("Tools = %v, want %v", def.Tools, want)
		}
	}
}

func TestResolvePrecedence(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	userDir := filepath.Join(home, ".createcode", "agents")
	if err := os.MkdirAll(userDir, 0o755); err != nil {
		t.Fatal(err)
	}
	write := func(dir, name, content string) {
		if err := os.WriteFile(filepath.Join(dir, name+".md"), []byte(content), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	write(userDir, "shared", "---\nmodel: user-model\n---\nuser body")
	write(userDir, "useronly", "user only")
	root := t.TempDir()
	writeDef(t, root, "shared", "---\nmodel: project-model\n---\nproject body")

	def, err := Resolve(root, "shared")
	if err != nil {
		t.Fatalf("Resolve(shared): %v", err)
	}
	if def.Model != "project-model" {
		t.Fatalf("project should win: %+v", def)
	}
	def, err = Resolve(root, "useronly")
	if err != nil {
		t.Fatalf("Resolve(useronly): %v", err)
	}
	if def.Model != "" || def.System != "user only" {
		t.Fatalf("user fallback = %+v", def)
	}
	def, err = Resolve(root, "reviewer")
	if err != nil {
		t.Fatalf("Resolve(reviewer): %v", err)
	}
	if def.Name != "reviewer" {
		t.Fatalf("builtin fallback = %+v", def)
	}
	if _, err := Resolve(root, "missing"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("unknown persona err = %v, want ErrNotFound", err)
	} else if !strings.Contains(err.Error(), "unknown persona") {
		t.Fatalf("unknown persona err = %v", err)
	}
}

func TestBuiltin(t *testing.T) {
	if _, ok := Builtin("nope"); ok {
		t.Fatal("Builtin(nope) = ok, want false")
	}
	rev, ok := Builtin("reviewer")
	if !ok {
		t.Fatal("reviewer preset missing")
	}
	if rev.Mode != "plan" || rev.System == "" || rev.Name != "reviewer" {
		t.Fatalf("reviewer = %+v", rev)
	}
	names := BuiltinNames()
	want := []string{"docs", "reviewer", "tester"}
	if len(names) != 3 || names[0] != want[0] || names[1] != want[1] || names[2] != want[2] {
		t.Fatalf("BuiltinNames = %v, want %v", names, want)
	}
}
