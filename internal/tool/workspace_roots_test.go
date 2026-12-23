package tool

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nemuio-o/createcode/internal/testenv"
)

func newTestWorkspace(t *testing.T, root string) *Workspace {
	t.Helper()
	testenv.IsolateHome(t)
	t.Setenv("CREATECODE_ALLOW_DIRS", "")
	ws, err := NewWorkspace(root)
	if err != nil {
		t.Fatal(err)
	}
	return ws
}

func TestResolveRelativePathsStayConfined(t *testing.T) {
	ws := newTestWorkspace(t, t.TempDir())
	got, err := ws.Resolve(filepath.Join("a", "b", "c.txt"))
	if err != nil {
		t.Fatalf("Resolve relative path: %v", err)
	}
	if want := filepath.Join(ws.Root, "a", "b", "c.txt"); got != want {
		t.Fatalf("Resolve = %q, want %q", got, want)
	}
	for _, p := range []string{"../escape", "a/../../escape"} {
		if _, err := ws.Resolve(p); err == nil {
			t.Errorf("Resolve(%q) = nil error, want escape error", p)
		}
	}
	if _, err := ws.Resolve(ws.Root); err == nil {
		t.Error("absolute path without extra roots = nil error, want rejection")
	}
}

func TestResolveAbsoluteExtraRoots(t *testing.T) {
	root, ext, outside := t.TempDir(), t.TempDir(), t.TempDir()
	ws := newTestWorkspace(t, root)

	if _, err := ws.Resolve(filepath.Join(ext, "before.txt")); err == nil {
		t.Fatal("absolute path outside the workspace = nil error before AddRoot")
	}
	if err := ws.AddRoot(ext); err != nil {
		t.Fatalf("AddRoot: %v", err)
	}

	for _, tc := range []struct {
		name string
		path string
		ok   bool
	}{
		{"extra root", filepath.Join(ext, "sub", "new.txt"), true},
		{"workspace root", filepath.Join(root, "in.txt"), true},
		{"outside all roots", filepath.Join(outside, "out.txt"), false},
		{"dotdot escape", filepath.Join(ext, "..", "escaped.txt"), false},
		{"existing outside file", filepath.Join(outside, "exists.txt"), false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if !tc.ok {
				if tc.name == "existing outside file" {
					if err := os.WriteFile(tc.path, []byte("x"), 0o644); err != nil {
						t.Fatal(err)
					}
				}
				_, err := ws.Resolve(tc.path)
				if err == nil {
					t.Fatalf("Resolve(%q) = nil error, want rejection", tc.path)
				}
				if !strings.Contains(err.Error(), "absolute paths are not allowed") {
					t.Fatalf("Resolve(%q) error = %q, want the absolute-path rejection", tc.path, err)
				}
				return
			}
			got, err := ws.Resolve(tc.path)
			if err != nil {
				t.Fatalf("Resolve(%q): %v", tc.path, err)
			}
			if want := filepath.Clean(tc.path); got != want {
				t.Fatalf("Resolve(%q) = %q, want %q", tc.path, got, want)
			}
		})
	}
}

func TestAddRoot(t *testing.T) {
	base := t.TempDir()
	ws := newTestWorkspace(t, t.TempDir())
	file := filepath.Join(base, "file.txt")
	if err := os.WriteFile(file, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name string
		dir  string
		want string
	}{
		{"file", file, "not a directory"},
		{"missing", filepath.Join(base, "missing"), "cannot add root"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			err := ws.AddRoot(tc.dir)
			if err == nil {
				t.Fatalf("AddRoot(%q) = nil error, want error", tc.dir)
			}
			if !strings.Contains(err.Error(), tc.dir) {
				t.Fatalf("AddRoot(%q) error = %q, want it to name the directory", tc.dir, err)
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("AddRoot(%q) error = %q, want it to contain %q", tc.dir, err, tc.want)
			}
		})
	}

	ext := filepath.Join(base, "ext")
	if err := os.MkdirAll(ext, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := ws.AddRoot(ext); err != nil {
		t.Fatalf("AddRoot(%q): %v", ext, err)
	}
	wantRoot := ext
	if r, err := filepath.EvalSymlinks(ext); err == nil {
		wantRoot = r
	}
	if len(ws.ExtraRoots) != 1 || ws.ExtraRoots[0] != wantRoot {
		t.Fatalf("ExtraRoots = %v, want [%s]", ws.ExtraRoots, wantRoot)
	}
	if err := ws.AddRoot(ext); err == nil || !strings.Contains(err.Error(), "already") {
		t.Fatalf("duplicate AddRoot error = %v, want already-added error", err)
	}

	ext2 := filepath.Join(base, "ext2")
	if err := os.MkdirAll(ext2, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := ws.AddRoot("  " + ext2 + "  "); err != nil {
		t.Fatalf("AddRoot with surrounding whitespace: %v", err)
	}
	wantRoot2 := ext2
	if r, err := filepath.EvalSymlinks(ext2); err == nil {
		wantRoot2 = r
	}
	if len(ws.ExtraRoots) != 2 || ws.ExtraRoots[1] != wantRoot2 {
		t.Fatalf("ExtraRoots = %v, want second root %s", ws.ExtraRoots, wantRoot2)
	}
}

func TestAllowDirsEnv(t *testing.T) {
	root, ext := t.TempDir(), t.TempDir()
	t.Setenv("CREATECODE_ALLOW_DIRS", ext)

	ws, err := NewWorkspace(root)
	if err != nil {
		t.Fatalf("NewWorkspace: %v", err)
	}
	wantRoot := ext
	if r, err := filepath.EvalSymlinks(ext); err == nil {
		wantRoot = r
	}
	if len(ws.ExtraRoots) != 1 || ws.ExtraRoots[0] != wantRoot {
		t.Fatalf("ExtraRoots = %v, want [%s]", ws.ExtraRoots, wantRoot)
	}
	got, err := ws.Resolve(filepath.Join(ext, "note.txt"))
	if err != nil {
		t.Fatalf("Resolve inside CREATECODE_ALLOW_DIRS root: %v", err)
	}
	if want := filepath.Join(ext, "note.txt"); got != want {
		t.Fatalf("Resolve = %q, want %q", got, want)
	}

	t.Run("invalid entry fails closed", func(t *testing.T) {
		missing := filepath.Join(t.TempDir(), "missing")
		t.Setenv("CREATECODE_ALLOW_DIRS", ext+string(os.PathListSeparator)+missing)
		if _, err := NewWorkspace(t.TempDir()); err == nil || !strings.Contains(err.Error(), "CREATECODE_ALLOW_DIRS") {
			t.Fatalf("NewWorkspace with an invalid CREATECODE_ALLOW_DIRS entry: err = %v, want a fail-closed error", err)
		}
	})
}

func TestResolveExtraRootSymlinkEscape(t *testing.T) {
	root, ext, outside := t.TempDir(), t.TempDir(), t.TempDir()
	ws := newTestWorkspace(t, root)
	if err := ws.AddRoot(ext); err != nil {
		t.Fatalf("AddRoot: %v", err)
	}
	extReal, err := filepath.EvalSymlinks(ext)
	if err != nil {
		t.Fatal(err)
	}
	secret := filepath.Join(outside, "secret.txt")
	if err := os.WriteFile(secret, []byte("TOPSECRET"), 0o644); err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct {
		name   string
		target string
		probe  string
	}{
		{"directory", outside, filepath.Join("link", "new.txt")},
		{"file", secret, "link"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			link := filepath.Join(extReal, "link")
			if err := os.Symlink(tc.target, link); err != nil {
				t.Skipf("cannot create symlink: %v", err)
			}
			defer os.Remove(link)

			probe := filepath.Join(extReal, tc.probe)
			_, err := ws.Resolve(probe)
			if err == nil {
				t.Fatalf("Resolve(%q) = nil error, want symlink escape rejection", probe)
			}
			if !strings.Contains(err.Error(), "symlink") {
				t.Fatalf("Resolve(%q) error = %q, want a symlink escape error", probe, err)
			}
		})
	}
}
