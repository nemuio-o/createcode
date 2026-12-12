package testenv

import (
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"testing"
	"time"
)

func isolate(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	t.Setenv("APPDATA", filepath.Join(home, "appdata"))
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, "config"))
	return home
}

func listFiles(t *testing.T, root string) []string {
	t.Helper()
	var files []string
	err := filepath.WalkDir(root, func(path string, d os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if !d.IsDir() {
			rel, _ := filepath.Rel(root, path)
			files = append(files, filepath.ToSlash(rel))
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	sort.Strings(files)
	return files
}

func TestGoCommandWritesNothingMoreAfterTelemetryIsOff(t *testing.T) {
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("go command not on PATH")
	}
	home := isolate(t)
	DisableGoTelemetry(t)
	dir, err := os.UserConfigDir()
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(dir, modeFile))
	if err != nil {
		t.Fatalf("mode file not written: %v", err)
	}
	if !strings.HasPrefix(string(data), "off") {
		t.Fatalf("mode file = %q, want off", data)
	}
	before := listFiles(t, home)
	if out, err := exec.Command("go", "version").CombinedOutput(); err != nil {
		t.Fatalf("go version: %v\n%s", err, out)
	}

	time.Sleep(2 * time.Second)
	if after := listFiles(t, home); strings.Join(after, "\n") != strings.Join(before, "\n") {
		t.Fatalf("go version wrote under the isolated home with telemetry off:\nbefore %v\nafter  %v", before, after)
	}
}

func TestInsideTempDir(t *testing.T) {
	tmp := t.TempDir()
	if !insideTempDir(tmp) {
		t.Fatalf("t.TempDir() %q is not reported inside the temp directory", tmp)
	}
	if !insideTempDir(filepath.Join(tmp, "missing", "config")) {
		t.Fatal("a not yet created folder under t.TempDir() is not reported inside it")
	}
	if insideTempDir(os.TempDir()) {
		t.Fatal("the temp directory itself is reported as inside it")
	}
	if insideTempDir(filepath.Dir(os.TempDir())) {
		t.Fatal("the temp directory's parent is reported as inside it")
	}
}
