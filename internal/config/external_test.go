package config

import (
	"os"
	"path/filepath"
	"testing"
)

func TestExternalDirectoriesMergesUserProjectAndProfile(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	userCfg := filepath.Join(t.TempDir(), "config")
	userBody := "permissions.external_directory = " + filepath.Join(home, "user-one") + ", " + filepath.Join(home, "user-two") + "\n" +
		"profile.work.permissions.external_directory = " + filepath.Join(home, "profile") + "\n"
	if err := os.WriteFile(userCfg, []byte(userBody), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CREATECODE_USER_CONFIG", userCfg)
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, ".createcode"), 0o755); err != nil {
		t.Fatal(err)
	}
	projectBody := "permissions.external_directory = " + filepath.Join(home, "project") + "\n" +
		"permissions.external_directory = \"" + filepath.Join(home, "quoted path") + "\"\n"
	if err := os.WriteFile(filepath.Join(dir, ".createcode", "config"), []byte(projectBody), 0o644); err != nil {
		t.Fatal(err)
	}

	got := ExternalDirectories(dir, "work")
	want := []string{
		filepath.Join(home, "user-one"),
		filepath.Join(home, "user-two"),
		filepath.Join(home, "project"),
		filepath.Join(home, "quoted path"),
		filepath.Join(home, "profile"),
	}
	if len(got) != len(want) {
		t.Fatalf("ExternalDirectories = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("ExternalDirectories[%d] = %q, want %q (all: %v)", i, got[i], want[i], got)
		}
	}
}

func TestExternalDirectoriesJSONArray(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", t.TempDir())
	userCfg := filepath.Join(t.TempDir(), "config")
	body := `permissions.external_directory = ["C:\\one", "C:\\two path"]` + "\n"
	if err := os.WriteFile(userCfg, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CREATECODE_USER_CONFIG", userCfg)
	got := ExternalDirectories(t.TempDir(), "")
	if len(got) != 2 || got[0] != `C:\one` || got[1] != `C:\two path` {
		t.Fatalf("ExternalDirectories = %v, want [C:\\one C:\\two path]", got)
	}
}

func TestExternalDirectoriesSemicolonList(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("USERPROFILE", t.TempDir())
	userCfg := filepath.Join(t.TempDir(), "config")
	if err := os.WriteFile(userCfg, []byte("permissions.external_directory = one;two\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CREATECODE_USER_CONFIG", userCfg)
	got := ExternalDirectories(t.TempDir(), "")
	if len(got) != 2 || got[0] != "one" || got[1] != "two" {
		t.Fatalf("ExternalDirectories = %v, want [one two]", got)
	}
}
