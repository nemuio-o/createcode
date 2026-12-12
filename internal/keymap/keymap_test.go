package keymap

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func isolateKeymap(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "keymap.json")
	t.Setenv("CREATECODE_KEYMAP", path)
	return path
}

func TestNormalizeKey(t *testing.T) {
	valid := []struct{ in, want string }{
		{"ctrl+shift+p", "ctrl+shift+p"},
		{"Ctrl+Shift+P", "ctrl+shift+p"},
		{"Shift+Alt+Ctrl+P", "ctrl+alt+shift+p"},
		{"Cmd+Option+P", "alt+meta+p"},
		{"esc", "escape"},
		{"Ctrl+Return", "ctrl+enter"},
		{"ctrl+.", "ctrl+."},
		{"f12", "f12"},
		{"ctrl++", "ctrl++"},
	}
	for _, tc := range valid {
		got, err := NormalizeKey(tc.in)
		if err != nil {
			t.Errorf("NormalizeKey(%q) error: %v", tc.in, err)
			continue
		}
		if got != tc.want {
			t.Errorf("NormalizeKey(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}

	invalid := []string{
		"",
		"ctrl+",
		"ctrl+ctrl+p",
		"hyper+p",
		"ctrl+alt+shift+meta+p",
		"f25",
		"ctrl+nope",
	}
	for _, in := range invalid {
		if _, err := NormalizeKey(in); err == nil {
			t.Errorf("NormalizeKey(%q) = nil error, want error", in)
		}
	}
}

func TestNormalizeWhen(t *testing.T) {
	valid := map[string]string{
		"":                       "",
		`mode == "build"`:        `mode == "build"`,
		`  mode=="build"  `:      `mode == "build"`,
		`mode != "plan"`:         `mode != "plan"`,
		`session.kind == "chat"`: `session.kind == "chat"`,
	}
	for in, want := range valid {
		got, err := NormalizeWhen(in)
		if err != nil {
			t.Errorf("NormalizeWhen(%q) error: %v", in, err)
			continue
		}
		if got != want {
			t.Errorf("NormalizeWhen(%q) = %q, want %q", in, got, want)
		}
	}

	for _, in := range []string{
		`mode == "build" && plan == true`,
		`(mode == "build")`,
		`mode`,
		`mode == build`,
	} {
		if _, err := NormalizeWhen(in); !errors.Is(err, ErrComplexWhen) {
			t.Errorf("NormalizeWhen(%q) error = %v, want ErrComplexWhen", in, err)
		}
	}
}

func TestValidate(t *testing.T) {
	if err := DefaultConfig().Validate(); err != nil {
		t.Fatalf("default config invalid: %v", err)
	}

	unknown := Config{Version: 1, Bindings: []Binding{
		{ID: "x", Key: "ctrl+x", Command: "nope"},
	}}
	if err := unknown.Validate(); err == nil || !strings.Contains(err.Error(), "unknown command") {
		t.Fatalf("unknown command error = %v", err)
	}

	duplicate := Config{Version: 1, Bindings: []Binding{
		{ID: "a", Key: "ctrl+x", Command: "settings.open"},
		{ID: "b", Key: "Ctrl+X", Command: "session.new"},
	}}
	if err := duplicate.Validate(); !errors.Is(err, ErrDuplicateKey) {
		t.Fatalf("duplicate error = %v, want ErrDuplicateKey", err)
	}

	differentScope := Config{Version: 1, Bindings: []Binding{
		{ID: "a", Key: "ctrl+x", When: `mode == "build"`, Command: "settings.open"},
		{ID: "b", Key: "ctrl+x", When: `mode == "plan"`, Command: "session.new"},
	}}
	if err := differentScope.Validate(); err != nil {
		t.Fatalf("different scopes rejected: %v", err)
	}

	complexWhen := Config{Version: 1, Bindings: []Binding{
		{ID: "a", Key: "ctrl+x", When: `mode == "build" && x`, Command: "settings.open"},
	}}
	if err := complexWhen.Validate(); !errors.Is(err, ErrComplexWhen) {
		t.Fatalf("complex when error = %v, want ErrComplexWhen", err)
	}

	badVersion := Config{Version: 2, Bindings: []Binding{}}
	if err := badVersion.Validate(); err == nil {
		t.Fatal("version 2 accepted")
	}
}

func TestValidateArgs(t *testing.T) {
	ok := Config{Version: 1, Bindings: []Binding{
		{ID: "share", Key: "ctrl+x", Command: "session.share", Args: map[string]any{"format": "json"}},
		{ID: "compact", Key: "ctrl+y", Command: "session.compact", Args: map[string]any{"keep": 5}},
	}}
	if err := ok.Validate(); err != nil {
		t.Fatalf("valid args rejected: %v", err)
	}

	badType := Config{Version: 1, Bindings: []Binding{
		{ID: "share", Key: "ctrl+x", Command: "session.share", Args: map[string]any{"format": true}},
	}}
	if err := badType.Validate(); err == nil {
		t.Fatal("bad arg type accepted")
	}

	unknown := Config{Version: 1, Bindings: []Binding{
		{ID: "share", Key: "ctrl+x", Command: "session.share", Args: map[string]any{"nope": "x"}},
	}}
	if err := unknown.Validate(); err == nil {
		t.Fatal("unknown arg accepted")
	}
}

func TestResolvePrecedence(t *testing.T) {
	userPath := isolateKeymap(t)
	root := t.TempDir()

	project := Config{Version: 1, Bindings: []Binding{
		{ID: "palette.open", Key: "alt+p", Command: "palette.open"},
		{ID: "project.file", Key: "ctrl+alt+o", Command: "search.file"},
	}}
	if err := SaveFile(ProjectPath(root), project); err != nil {
		t.Fatal(err)
	}
	user := Config{Version: 1, Bindings: []Binding{
		{ID: "palette.open", Key: "meta+p", Command: "palette.open"},
		{ID: "user.settings", Key: "ctrl+alt+u", Command: "settings.open"},
	}}
	if err := SaveFile(userPath, user); err != nil {
		t.Fatal(err)
	}

	res, err := Resolve(root)
	if err != nil {
		t.Fatal(err)
	}
	byID := map[string]Binding{}
	for _, b := range res.Bindings {
		byID[b.ID] = b
	}
	if got := byID["palette.open"].Key; got != "meta+p" {
		t.Fatalf("palette.open = %q, want meta+p", got)
	}
	if _, ok := byID["project.file"]; !ok {
		t.Fatal("project binding missing")
	}
	if _, ok := byID["user.settings"]; !ok {
		t.Fatal("user binding missing")
	}
	if _, ok := byID["session.new"]; !ok {
		t.Fatal("default binding missing")
	}
	if len(res.Defaults) != 10 {
		t.Fatalf("defaults = %d, want 10", len(res.Defaults))
	}
	if res.Paths.User != userPath || res.Paths.Project != ProjectPath(root) {
		t.Fatalf("paths = %+v", res.Paths)
	}
}

func TestResolveHigherLayerShadowsKey(t *testing.T) {
	userPath := isolateKeymap(t)
	root := t.TempDir()
	user := Config{Version: 1, Bindings: []Binding{
		{ID: "my.new", Key: "ctrl+n", Command: "session.new"},
	}}
	if err := SaveFile(userPath, user); err != nil {
		t.Fatal(err)
	}
	res, err := Resolve(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, b := range res.Bindings {
		if b.ID == "session.new" {
			t.Fatal("default session.new should be shadowed by the user binding")
		}
		if b.ID == "my.new" && b.Key != "ctrl+n" {
			t.Fatalf("my.new key = %q", b.Key)
		}
	}
}

func TestResolveRejectsMalformedFile(t *testing.T) {
	userPath := isolateKeymap(t)
	if err := os.MkdirAll(filepath.Dir(userPath), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(userPath, []byte(`{"version":1,"bindings":[],"extra":true}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Resolve(t.TempDir()); err == nil {
		t.Fatal("unknown top-level field accepted")
	}
}

func TestAtomicSave(t *testing.T) {
	path := filepath.Join(t.TempDir(), "nested", "keymap.json")
	cfg := Config{Version: 1, Bindings: []Binding{
		{ID: "palette.open", Key: "Ctrl+Shift+K", Command: "palette.open"},
	}}
	if err := SaveFile(path, cfg); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.HasPrefix(data, []byte{0xEF, 0xBB, 0xBF}) {
		t.Fatal("saved file has a BOM")
	}
	if bytes.Contains(data, []byte("\r\n")) {
		t.Fatal("saved file has CRLF line endings")
	}
	if !bytes.HasSuffix(data, []byte("\n")) {
		t.Fatal("saved file does not end with a newline")
	}
	if !bytes.Contains(data, []byte(`"key": "ctrl+shift+k"`)) {
		t.Fatalf("key was not normalized: %s", data)
	}

	cfg.Bindings[0].Key = "ctrl+shift+j"
	if err := SaveFile(path, cfg); err != nil {
		t.Fatal(err)
	}
	data, err = os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(data, []byte(`"key": "ctrl+shift+j"`)) {
		t.Fatalf("existing file was not replaced: %s", data)
	}
	leftovers, err := filepath.Glob(filepath.Join(filepath.Dir(path), ".keymap-*.tmp"))
	if err != nil {
		t.Fatal(err)
	}
	if len(leftovers) != 0 {
		t.Fatalf("temporary files left behind: %v", leftovers)
	}
}

func TestSetUserBindingAndReset(t *testing.T) {
	path := isolateKeymap(t)
	root := t.TempDir()

	if _, err := SetUserBinding(root, "palette.open", "Shift+Ctrl+K"); err != nil {
		t.Fatal(err)
	}
	user, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(user.Bindings) != 1 || user.Bindings[0].Key != "ctrl+shift+k" {
		t.Fatalf("user config = %+v", user)
	}

	if _, err := SetUserBinding(root, "session.new", "ctrl+n"); err != nil {
		t.Fatal(err)
	}
	res, err := Resolve(root)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, b := range res.Bindings {
		if b.ID == "session.new" && b.Key == "ctrl+n" {
			found = true
		}
	}
	if !found {
		t.Fatal("session.new override missing")
	}

	if _, err := SetUserBinding(root, "nope", "ctrl+y"); err == nil {
		t.Fatal("unknown binding id accepted")
	}
	if _, err := SetUserBinding(root, "palette.open", "hyper+k"); err == nil {
		t.Fatal("invalid key accepted")
	}
	if _, err := SetUserBinding(root, "session.new", "ctrl+shift+k"); !errors.Is(err, ErrDuplicateKey) {
		t.Fatalf("duplicate error = %v, want ErrDuplicateKey", err)
	}

	if _, err := ResetUser(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("user keymap still exists: %v", err)
	}
	res, err = Resolve(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, b := range res.Bindings {
		if b.ID == "palette.open" && b.Key != "ctrl+shift+p" {
			t.Fatalf("palette.open after reset = %q", b.Key)
		}
	}
}

func TestCatalogUnique(t *testing.T) {
	ids := map[string]bool{}
	for _, cmd := range Catalog() {
		if cmd.ID == "" || cmd.Title == "" || cmd.Category == "" {
			t.Fatalf("incomplete command: %+v", cmd)
		}
		if ids[cmd.ID] {
			t.Fatalf("duplicate command id %q", cmd.ID)
		}
		ids[cmd.ID] = true
	}
	for _, b := range DefaultConfig().Bindings {
		if _, ok := CommandByID(b.Command); !ok {
			t.Fatalf("default binding %q references unknown command %q", b.ID, b.Command)
		}
	}
}
