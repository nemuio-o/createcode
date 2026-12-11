package tool

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nemuio-o/createcode/internal/policy"
)

// The Go module cache is where dependency sources live. Agents need to read it,
// but a write there would corrupt a shared cache, so the two paths must differ.
func TestToolchainCachesAreReadableButNotWritable(t *testing.T) {
	dirs := policy.DefaultReadOnlyRoots()
	if len(dirs) == 0 {
		t.Skip("no Go toolchain caches on this machine")
	}
	ws, err := NewWorkspace(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	target := ""
	_ = filepath.WalkDir(dirs[0], func(pth string, d os.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(pth, ".go") {
			return nil
		}
		target = pth
		return filepath.SkipAll
	})
	if target == "" {
		t.Skip("no source file in the toolchain cache")
	}
	if _, err := ws.ResolveRead(target); err != nil {
		t.Fatalf("read resolve refused a toolchain cache: %v", err)
	}
	if _, err := ws.Resolve(target); err == nil {
		t.Fatal("write resolve must not accept a read-only cache path")
	}
	if !ws.AllowedReadPath(target) {
		t.Fatal("AllowedReadPath should accept a toolchain cache")
	}
	if ws.AllowedPath(target) {
		t.Fatal("AllowedPath (write allowlist) must not accept a toolchain cache")
	}
}
