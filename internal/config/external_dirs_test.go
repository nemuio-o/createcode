package config

import (
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
)

func TestExternalDirectoriesRoundTripThroughUserConfig(t *testing.T) {
	root := t.TempDir()
	t.Setenv("CREATECODE_USER_CONFIG", filepath.Join(root, "config"))
	a := filepath.Join(root, "with space", "a")
	b := filepath.Join(root, "b")
	for _, dir := range []string{a, b} {
		if err := os.MkdirAll(dir, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	if err := SetUserConfig("model", "keep-me"); err != nil {
		t.Fatal(err)
	}
	dirs, err := NormalizeExternalDirectories([]string{a, " " + b + " ", b, ""})
	if err != nil {
		t.Fatalf("normalize: %v", err)
	}
	if err := SetUserExternalDirectories(dirs); err != nil {
		t.Fatalf("save: %v", err)
	}
	if got := ExternalDirectoriesInFile(UserConfigPath()); !reflect.DeepEqual(got, []string{a, b}) {
		t.Fatalf("stored = %#v", got)
	}
	if got := ExternalDirectories(root, ""); !reflect.DeepEqual(got, []string{a, b}) {
		t.Fatalf("merged allowlist = %#v", got)
	}
	if err := SetUserExternalDirectories(nil); err != nil {
		t.Fatalf("clear: %v", err)
	}
	if got := ExternalDirectoriesInFile(UserConfigPath()); len(got) != 0 {
		t.Fatalf("after clear = %#v", got)
	}
	data, _ := os.ReadFile(UserConfigPath())
	if !strings.Contains(string(data), "model = keep-me") {
		t.Fatalf("unrelated key lost: %q", data)
	}
}

func TestNormalizeExternalDirectoriesRejectsUnsafeEntries(t *testing.T) {
	root := t.TempDir()
	file := filepath.Join(root, "file.txt")
	if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	cases := map[string]string{
		"relative":  "relative/dir",
		"missing":   filepath.Join(root, "missing"),
		"file":      file,
		"root":      filepath.VolumeName(root) + string(filepath.Separator),
		"linebreak": root + "\nother",
	}
	for name, dir := range cases {
		if _, err := NormalizeExternalDirectories([]string{dir}); err == nil {
			t.Errorf("%s: %q was accepted", name, dir)
		}
	}
}
