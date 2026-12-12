package update

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

type tarEntry struct {
	Name       string
	Body       string
	Type       byte
	Linkname   string
	Size       int64
	Mode       int64
	HeaderOnly bool
}

func writeTarGz(t *testing.T, entries []tarEntry) (string, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "release.tar.gz")
	f, err := os.Create(path)
	if err != nil {
		t.Fatal(err)
	}
	gz := gzip.NewWriter(f)
	tw := tar.NewWriter(gz)
	closeTar := true
	for _, entry := range entries {
		typ := entry.Type
		if typ == 0 {
			typ = tar.TypeReg
		}
		size := entry.Size
		if size == 0 {
			size = int64(len(entry.Body))
		}
		mode := entry.Mode
		if mode == 0 {
			mode = 0o644
		}
		hdr := &tar.Header{
			Name:     entry.Name,
			Mode:     mode,
			Size:     size,
			Typeflag: typ,
			Linkname: entry.Linkname,
		}
		if err := tw.WriteHeader(hdr); err != nil {
			t.Fatal(err)
		}
		if entry.HeaderOnly {
			closeTar = false
			continue
		}
		if typ == tar.TypeReg || typ == tar.TypeRegA {
			if _, err := io.WriteString(tw, entry.Body); err != nil {
				t.Fatal(err)
			}
		}
	}
	if closeTar {
		if err := tw.Close(); err != nil {
			t.Fatal(err)
		}
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	return path, fileSHA(t, path)
}

func fileSHA(t *testing.T, path string) string {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

func tarArchiveURL(ts string) string {
	return ts + "/createcode_1.2.3_" + runtime.GOOS + "_" + runtime.GOARCH + ".tar.gz"
}

func TestInstallTarGzReplacesBinaries(t *testing.T) {
	cli := exeName("createcode")
	server := exeName("createcode-server")
	archive, sum := writeTarGz(t, []tarEntry{
		{Name: cli, Body: "new cli"},
		{Name: server, Body: "new server"},
		{Name: "README.md", Body: "docs"},
	})
	ts := serveFile(t, archive)
	dir := t.TempDir()
	target := filepath.Join(dir, cli)
	if err := os.WriteFile(target, []byte("old cli"), 0o755); err != nil {
		t.Fatal(err)
	}
	result, err := Install(context.Background(), InstallOptions{
		Manifest:   Manifest{Version: "1.2.3", URL: tarArchiveURL(ts.URL), Sha256: sum},
		Dir:        dir,
		Executable: func() (string, error) { return target, nil },
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Files) != 2 || !result.RestartRequired {
		t.Fatalf("result = %+v", result)
	}
	for name, want := range map[string]string{cli: "new cli", server: "new server"} {
		data, err := os.ReadFile(filepath.Join(dir, name))
		if err != nil {
			t.Fatal(err)
		}
		if string(data) != want {
			t.Fatalf("%s = %q, want %q", name, data, want)
		}
	}
	if runtime.GOOS != "windows" {
		info, err := os.Stat(target)
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm()&0o111 == 0 {
			t.Fatalf("%s is not executable: %v", target, info.Mode())
		}
	}
}

func TestInstallTarGzRejectsMaliciousEntries(t *testing.T) {
	cli := exeName("createcode")
	cases := []struct {
		name    string
		entries []tarEntry
		wantErr string
	}{
		{
			name:    "parent path",
			entries: []tarEntry{{Name: "../evil", Body: "x"}},
			wantErr: "parent path",
		},
		{
			name:    "absolute path",
			entries: []tarEntry{{Name: "/etc/evil", Body: "x"}},
			wantErr: "absolute path",
		},
		{
			name:    "symlink",
			entries: []tarEntry{{Name: cli, Type: tar.TypeSymlink, Linkname: "/etc/passwd"}},
			wantErr: "unsupported entry",
		},
		{
			name:    "hardlink",
			entries: []tarEntry{{Name: cli, Type: tar.TypeLink, Linkname: "target"}},
			wantErr: "unsupported entry",
		},
		{
			name:    "device",
			entries: []tarEntry{{Name: cli, Type: tar.TypeChar}},
			wantErr: "unsupported entry",
		},
		{
			name:    "oversized binary",
			entries: []tarEntry{{Name: cli, Size: maxBinaryBytes + 1, HeaderOnly: true}},
			wantErr: "too large",
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			archive, sum := writeTarGz(t, c.entries)
			ts := serveFile(t, archive)
			dir := t.TempDir()
			target := filepath.Join(dir, cli)
			if err := os.WriteFile(target, []byte("old"), 0o755); err != nil {
				t.Fatal(err)
			}
			_, err := Install(context.Background(), InstallOptions{
				Manifest:   Manifest{Version: "1.2.3", URL: tarArchiveURL(ts.URL), Sha256: sum},
				Dir:        dir,
				Executable: func() (string, error) { return target, nil },
			})
			if err == nil || !strings.Contains(err.Error(), c.wantErr) {
				t.Fatalf("error = %v, want %q", err, c.wantErr)
			}
			data, readErr := os.ReadFile(target)
			if readErr != nil {
				t.Fatal(readErr)
			}
			if string(data) != "old" {
				t.Fatalf("target changed after a rejected archive: %q", data)
			}
		})
	}
}

func TestInstallTarGzWebReplacement(t *testing.T) {
	cli := exeName("createcode")
	archive, sum := writeTarGz(t, []tarEntry{
		{Name: cli, Body: "new cli"},
		{Name: "web/index.html", Body: "<!doctype html>"},
		{Name: "web/assets/app.js", Body: "console.log('new')"},
	})
	ts := serveFile(t, archive)
	dir := t.TempDir()
	target := filepath.Join(dir, cli)
	if err := os.WriteFile(target, []byte("old cli"), 0o755); err != nil {
		t.Fatal(err)
	}
	web := filepath.Join(dir, "web")
	if err := os.MkdirAll(filepath.Join(web, "assets"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(web, "index.html"), []byte("old index"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(web, "stale.txt"), []byte("stale"), 0o644); err != nil {
		t.Fatal(err)
	}

	if _, err := Install(context.Background(), InstallOptions{
		Manifest:   Manifest{Version: "1.2.3", URL: tarArchiveURL(ts.URL), Sha256: sum},
		Dir:        dir,
		Executable: func() (string, error) { return target, nil },
	}); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(web, "index.html"))
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "<!doctype html>" {
		t.Fatalf("index.html = %q", data)
	}
	data, err = os.ReadFile(filepath.Join(web, "assets", "app.js"))
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "console.log('new')" {
		t.Fatalf("app.js = %q", data)
	}
	if _, err := os.Stat(filepath.Join(web, "stale.txt")); !os.IsNotExist(err) {
		t.Fatalf("old web file survived replacement: %v", err)
	}
	if _, err := os.Stat(filepath.Join(dir, webNewName)); !os.IsNotExist(err) {
		t.Fatalf("staging directory survived: %v", err)
	}
}

func TestInstallTarGzLeavesWebWithoutArchiveTree(t *testing.T) {
	cli := exeName("createcode")
	archive, sum := writeTarGz(t, []tarEntry{{Name: cli, Body: "new cli"}})
	ts := serveFile(t, archive)
	dir := t.TempDir()
	target := filepath.Join(dir, cli)
	if err := os.WriteFile(target, []byte("old cli"), 0o755); err != nil {
		t.Fatal(err)
	}
	web := filepath.Join(dir, "web")
	if err := os.MkdirAll(web, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(web, "index.html"), []byte("old index"), 0o644); err != nil {
		t.Fatal(err)
	}

	if _, err := Install(context.Background(), InstallOptions{
		Manifest:   Manifest{Version: "1.2.3", URL: tarArchiveURL(ts.URL), Sha256: sum},
		Dir:        dir,
		Executable: func() (string, error) { return target, nil },
	}); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(web, "index.html"))
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "old index" {
		t.Fatalf("web was replaced without an archive tree: %q", data)
	}
}

func TestInstallTarGzRejectsWebTraversal(t *testing.T) {
	cli := exeName("createcode")
	cases := []struct {
		name    string
		entry   string
		wantErr string
	}{
		{"parent under web", "web/../evil.txt", "parent path"},
		{"absolute under web", "/web/evil.txt", "absolute path"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			archive, sum := writeTarGz(t, []tarEntry{
				{Name: cli, Body: "new cli"},
				{Name: c.entry, Body: "evil"},
			})
			ts := serveFile(t, archive)
			dir := t.TempDir()
			target := filepath.Join(dir, cli)
			if err := os.WriteFile(target, []byte("old cli"), 0o755); err != nil {
				t.Fatal(err)
			}
			web := filepath.Join(dir, "web")
			if err := os.MkdirAll(web, 0o755); err != nil {
				t.Fatal(err)
			}
			_, err := Install(context.Background(), InstallOptions{
				Manifest:   Manifest{Version: "1.2.3", URL: tarArchiveURL(ts.URL), Sha256: sum},
				Dir:        dir,
				Executable: func() (string, error) { return target, nil },
			})
			if err == nil || !strings.Contains(err.Error(), c.wantErr) {
				t.Fatalf("error = %v, want %q", err, c.wantErr)
			}
			data, readErr := os.ReadFile(target)
			if readErr != nil {
				t.Fatal(readErr)
			}
			if string(data) != "old cli" {
				t.Fatalf("target changed after traversal: %q", data)
			}
		})
	}
}

func TestInstallZipWebReplacement(t *testing.T) {
	cli := exeName("createcode")
	archive, sum := writeZip(t, map[string]string{
		cli:                 "new cli",
		"web/index.html":    "<!doctype html>",
		"web/assets/app.js": "console.log('new')",
	})
	ts := serveFile(t, archive)
	dir := t.TempDir()
	target := filepath.Join(dir, cli)
	if err := os.WriteFile(target, []byte("old cli"), 0o755); err != nil {
		t.Fatal(err)
	}
	web := filepath.Join(dir, "web")
	if err := os.MkdirAll(web, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(web, "index.html"), []byte("old index"), 0o644); err != nil {
		t.Fatal(err)
	}

	if _, err := Install(context.Background(), InstallOptions{
		Manifest:   Manifest{Version: "1.2.3", URL: ts.URL + "/release.zip", Sha256: sum},
		Dir:        dir,
		Executable: func() (string, error) { return target, nil },
	}); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(web, "index.html"))
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "<!doctype html>" {
		t.Fatalf("index.html = %q", data)
	}
	if _, err := os.Stat(filepath.Join(web, "assets", "app.js")); err != nil {
		t.Fatalf("app.js missing: %v", err)
	}
}
