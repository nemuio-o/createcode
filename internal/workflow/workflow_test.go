package workflow

import (
	"os"
	"path/filepath"
	"testing"
)

func TestSaveLoadList(t *testing.T) {
	root := t.TempDir()
	path, err := Save(root, Workflow{Name: "build", Steps: []string{"echo a", "echo b"}})
	if err != nil {
		t.Fatalf("Save: %v", err)
	}
	want := filepath.Join(root, ".createcode", "workflows", "build.json")
	if path != want {
		t.Fatalf("path = %q, want %q", path, want)
	}
	names, err := List(root)
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	found := false
	for _, n := range names {
		if n == "build" {
			found = true
		}
	}
	if !found {
		t.Fatalf("List = %v, want to contain build", names)
	}
	wf, err := Load(root, "build")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if wf.Name != "build" {
		t.Fatalf("Name = %q, want build", wf.Name)
	}
	if len(wf.Steps) != 2 || wf.Steps[0] != "echo a" || wf.Steps[1] != "echo b" {
		t.Fatalf("Steps = %v, want [echo a echo b]", wf.Steps)
	}
}

func TestSaveValidation(t *testing.T) {
	root := t.TempDir()
	for _, name := range []string{"../x", "a/b", ""} {
		if _, err := Save(root, Workflow{Name: name, Steps: []string{"echo a"}}); err == nil {
			t.Fatalf("Save(%q) = nil error, want error", name)
		}
	}
	if _, err := Save(root, Workflow{Name: "empty", Steps: nil}); err == nil {
		t.Fatal("Save with no steps = nil error, want error")
	}
}

func TestLoadMissing(t *testing.T) {
	root := t.TempDir()
	if _, err := Load(root, "nope"); err == nil {
		t.Fatal("Load missing = nil error, want error")
	}
}

func TestRemove(t *testing.T) {
	root := t.TempDir()
	if _, err := Save(root, Workflow{Name: "w", Steps: []string{"echo a"}}); err != nil {
		t.Fatalf("Save: %v", err)
	}
	if err := Remove(root, "w"); err != nil {
		t.Fatalf("Remove: %v", err)
	}
	names, err := List(root)
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	for _, n := range names {
		if n == "w" {
			t.Fatalf("List = %v, w should be gone", names)
		}
	}
	if err := Remove(root, "w"); err == nil {
		t.Fatal("Remove missing = nil error, want error")
	}
}

func TestListSorted(t *testing.T) {
	root := t.TempDir()
	for _, name := range []string{"b", "a"} {
		if _, err := Save(root, Workflow{Name: name, Steps: []string{"echo x"}}); err != nil {
			t.Fatalf("Save(%q): %v", name, err)
		}
	}
	names, err := List(root)
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	if len(names) != 2 || names[0] != "a" || names[1] != "b" {
		t.Fatalf("List = %v, want [a b]", names)
	}
}

func TestSaveOverwrites(t *testing.T) {
	root := t.TempDir()
	save := func(steps ...string) {
		if _, err := Save(root, Workflow{Name: "w", Steps: steps}); err != nil {
			t.Fatalf("Save: %v", err)
		}
	}
	save("echo one")
	save("echo two", "echo three")
	wf, err := Load(root, "w")
	if err != nil {
		t.Fatalf("Load: %v", err)
	}
	if len(wf.Steps) != 2 || wf.Steps[0] != "echo two" {
		t.Fatalf("Steps = %v, want overwrite [echo two echo three]", wf.Steps)
	}
}

func TestLoadCorrupt(t *testing.T) {
	root := t.TempDir()
	dir := Dir(root)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "bad.json"), []byte("{not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := Load(root, "bad"); err == nil {
		t.Fatal("Load(corrupt) = nil error, want error")
	}
}
