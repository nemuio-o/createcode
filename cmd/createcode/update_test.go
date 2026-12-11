package main

import (
	"archive/zip"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/nemuio-o/createcode/internal/buildinfo"
	"github.com/nemuio-o/createcode/internal/update"
)

func cliBinaryName() string {
	if runtime.GOOS == "windows" {
		return "createcode.exe"
	}
	return "createcode"
}

func updateFixture(t *testing.T, version string) (string, string, string) {
	t.Helper()
	dir := t.TempDir()
	zipPath := filepath.Join(dir, "release.zip")
	f, err := os.Create(zipPath)
	if err != nil {
		t.Fatal(err)
	}
	zw := zip.NewWriter(f)
	w, err := zw.Create(cliBinaryName())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.WriteString(w, "next binary"); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(zipPath)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(data)
	digest := hex.EncodeToString(sum[:])

	archive := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.ServeFile(w, r, zipPath)
	}))
	t.Cleanup(archive.Close)
	manifest := update.Manifest{
		Version: version,
		URL:     archive.URL + "/release.zip",
		Sha256:  digest,
		Notes:   "test release",
	}
	payload, err := json.Marshal(manifest)
	if err != nil {
		t.Fatal(err)
	}
	manifestServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write(payload)
	}))
	t.Cleanup(manifestServer.Close)
	return manifestServer.URL, digest, filepath.Join(dir, "install")
}

func TestUpdateCmdInstalls(t *testing.T) {
	manifestURL, _, installDir := updateFixture(t, "9.9.9")
	if err := updateCmd([]string{"--url", manifestURL, "--dir", installDir, "--yes"}); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(installDir, cliBinaryName()))
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "next binary" {
		t.Fatalf("installed binary = %q", data)
	}
}

func TestUpdateCmdCheckDoesNotInstall(t *testing.T) {
	manifestURL, _, installDir := updateFixture(t, "9.9.9")
	if err := updateCmd([]string{"--url", manifestURL, "--dir", installDir, "--check"}); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(installDir, cliBinaryName())); !os.IsNotExist(err) {
		t.Fatalf("check installed a binary: %v", err)
	}
}

func TestUpdateCmdHelpIsNotAnError(t *testing.T) {
	if err := updateCmd([]string{"--help"}); err != nil {
		t.Fatalf("updateCmd(--help) = %v", err)
	}
}

func TestCurrentUpdateVersionFallsBackToBuildInfo(t *testing.T) {
	original := buildVersion
	defer func() { buildVersion = original }()
	buildVersion = "dev"
	if got := currentUpdateVersion(); got != buildinfo.Version {
		t.Fatalf("currentUpdateVersion() = %q, want %q", got, buildinfo.Version)
	}
	buildVersion = "v1.2.3"
	if got := currentUpdateVersion(); got != "v1.2.3" {
		t.Fatalf("currentUpdateVersion() = %q", got)
	}
}
