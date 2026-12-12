package plugin

import (
	"archive/zip"
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeMarketPlugin(t *testing.T, dir, id, entry string) {
	t.Helper()
	writeClaudeFile(t, filepath.Join(dir, "plugin.json"),
		fmt.Sprintf(`{"id":%q,"name":%q,"version":"1.0.0","entry":%q,"description":"test plugin"}`, id, strings.ToUpper(id), entry))
}

func marketTestCatalogs(t *testing.T) string {
	t.Helper()
	isolateConfig(t)
	t.Setenv(catalogURLEnv, "")
	root, err := MarketRoot()
	if err != nil {
		t.Fatal(err)
	}
	return root
}

func TestCatalogLocalAndRemote(t *testing.T) {
	root := marketTestCatalogs(t)
	localDir := filepath.Join(root, catalogDirName, "local")
	writeMarketPlugin(t, localDir, "local", "plugin.json")
	writeClaudeFile(t, filepath.Join(root, catalogDirName, "broken", "plugin.json"), `{`)

	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/catalog.json" {
			http.NotFound(w, r)
			return
		}
		fmt.Fprint(w, `{"plugins":[{"id":"remote","name":"Remote","version":"2.0.0","entry":"plugin.json","source":"remote.zip"}]}`)
	}))
	defer ts.Close()
	t.Setenv(catalogURLEnv, ts.URL+"/catalog.json")

	entries, err := Catalog()
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 2 {
		t.Fatalf("catalog = %+v", entries)
	}
	if entries[0].ID != "local" || entries[1].ID != "remote" {
		t.Fatalf("catalog order = %+v", entries)
	}
	if entries[0].Source != localDir {
		t.Fatalf("local source = %q, want %q", entries[0].Source, localDir)
	}
	if want := ts.URL + "/remote.zip"; entries[1].Source != want {
		t.Fatalf("remote source = %q, want %q", entries[1].Source, want)
	}
}

func TestCatalogRemoteArray(t *testing.T) {
	marketTestCatalogs(t)
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `[{"id":"arrayed","name":"Arrayed","version":"1.0.0","entry":"plugin.json","source":"https://example.com/a.zip"}]`)
	}))
	defer ts.Close()
	t.Setenv(catalogURLEnv, ts.URL)

	entries, err := Catalog()
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].ID != "arrayed" {
		t.Fatalf("catalog = %+v", entries)
	}
}

func TestCatalogRemoteInvalidJSON(t *testing.T) {
	marketTestCatalogs(t)
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, "{")
	}))
	defer ts.Close()
	t.Setenv(catalogURLEnv, ts.URL)

	if _, err := Catalog(); err == nil {
		t.Fatal("expected an error for an invalid catalog document")
	}
}

func TestCatalogRemoteTooLarge(t *testing.T) {
	marketTestCatalogs(t)
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, strings.Repeat("a", maxCatalogBytes+1))
	}))
	defer ts.Close()
	t.Setenv(catalogURLEnv, ts.URL)

	if _, err := Catalog(); !errors.Is(err, errCatalogTooLarge) {
		t.Fatalf("err = %v, want %v", err, errCatalogTooLarge)
	}
}

func TestCatalogRemoteSourceEscape(t *testing.T) {
	marketTestCatalogs(t)
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		fmt.Fprint(w, `{"plugins":[{"id":"evil","name":"Evil","version":"1.0.0","entry":"plugin.json","source":"../evil.zip"}]}`)
	}))
	defer ts.Close()
	t.Setenv(catalogURLEnv, ts.URL)

	if _, err := Catalog(); err == nil {
		t.Fatal("expected an error for a source escaping the catalog")
	}
}

func TestCatalogOffline(t *testing.T) {
	marketTestCatalogs(t)
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
	url := ts.URL
	ts.Close()
	t.Setenv(catalogURLEnv, url)

	if _, err := Catalog(); err == nil {
		t.Fatal("expected an error when the catalog is unreachable")
	}
}

func TestInstallLocalPlugin(t *testing.T) {
	root := marketTestCatalogs(t)
	src := filepath.Join(root, catalogDirName, "demo")
	writeMarketPlugin(t, src, "demo", "data.txt")
	writeClaudeFile(t, filepath.Join(src, "data.txt"), "v1")

	if err := Install("demo", false); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(root, "demo")
	data, err := os.ReadFile(filepath.Join(target, "data.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "v1" {
		t.Fatalf("installed data = %q", data)
	}
	list, err := List()
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0].ID != "demo" || list[0].Enabled || list[0].Dir != target {
		t.Fatalf("list = %+v", list)
	}

	if err := Install("demo", false); err == nil {
		t.Fatal("expected an error when the plugin is already installed")
	}

	writeClaudeFile(t, filepath.Join(src, "data.txt"), "v2")
	if err := Install("demo", true); err != nil {
		t.Fatal(err)
	}
	data, err = os.ReadFile(filepath.Join(target, "data.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "v2" {
		t.Fatalf("forced install data = %q", data)
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), ".install-") || strings.Contains(e.Name(), ".old-") {
			t.Fatalf("leftover install artifact %q", e.Name())
		}
	}
}

func TestInstallFromURLZip(t *testing.T) {
	root := marketTestCatalogs(t)
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	add := func(name, content string) {
		t.Helper()
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	add("plugin.json", `{"id":"zipped","name":"Zipped","version":"3.0.0","entry":"plugin.json"}`)
	add("bin/run.txt", "payload")
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	archive := buf.Bytes()

	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/catalog.json":
			fmt.Fprint(w, `{"plugins":[{"id":"zipped","name":"Zipped","version":"3.0.0","entry":"plugin.json","source":"zipped.zip"}]}`)
		case "/zipped.zip":
			w.Write(archive)
		default:
			http.NotFound(w, r)
		}
	}))
	defer ts.Close()
	t.Setenv(catalogURLEnv, ts.URL+"/catalog.json")

	if err := Install("zipped", false); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(root, "zipped", "bin", "run.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != "payload" {
		t.Fatalf("installed payload = %q", data)
	}
}

func TestInstallFromURLManifest(t *testing.T) {
	root := marketTestCatalogs(t)
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/catalog.json":
			fmt.Fprint(w, `{"plugins":[{"id":"single","name":"Single","version":"1.0.0","entry":"plugin.json","source":"plugin.json"}]}`)
		case "/plugin.json":
			fmt.Fprint(w, `{"id":"single","name":"Single","version":"1.0.0","entry":"plugin.json"}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer ts.Close()
	t.Setenv(catalogURLEnv, ts.URL+"/catalog.json")

	if err := Install("single", false); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "single", "plugin.json")); err != nil {
		t.Fatal(err)
	}
}

func TestInstallRejectsArchiveEscape(t *testing.T) {
	root := marketTestCatalogs(t)
	var buf bytes.Buffer
	zw := zip.NewWriter(&buf)
	for name, content := range map[string]string{
		"plugin.json":   `{"id":"evil","name":"Evil","version":"1.0.0","entry":"plugin.json"}`,
		"../escape.txt": "escaped",
	} {
		w, err := zw.Create(name)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := w.Write([]byte(content)); err != nil {
			t.Fatal(err)
		}
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	archive := buf.Bytes()

	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/catalog.json":
			fmt.Fprint(w, `{"plugins":[{"id":"evil","name":"Evil","version":"1.0.0","entry":"plugin.json","source":"evil.zip"}]}`)
		case "/evil.zip":
			w.Write(archive)
		default:
			http.NotFound(w, r)
		}
	}))
	defer ts.Close()
	t.Setenv(catalogURLEnv, ts.URL+"/catalog.json")

	if err := Install("evil", false); err == nil {
		t.Fatal("expected an error for an escaping archive member")
	}
	if _, err := os.Stat(filepath.Join(root, "escape.txt")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("archive member escaped the plugin directory: %v", err)
	}
}

func TestInstallRejectsOversizedPlugin(t *testing.T) {
	root := marketTestCatalogs(t)
	src := filepath.Join(root, catalogDirName, "big")
	writeMarketPlugin(t, src, "big", "plugin.json")
	blob, err := os.Create(filepath.Join(src, "blob.bin"))
	if err != nil {
		t.Fatal(err)
	}
	if err := blob.Truncate(maxPluginBytes + 1); err != nil {
		blob.Close()
		t.Fatal(err)
	}
	if err := blob.Close(); err != nil {
		t.Fatal(err)
	}

	err = Install("big", false)
	if !errors.Is(err, errPluginTooLarge) {
		t.Fatalf("err = %v, want %v", err, errPluginTooLarge)
	}
	if _, statErr := os.Stat(filepath.Join(root, "big")); !errors.Is(statErr, os.ErrNotExist) {
		t.Fatalf("failed install left a target directory: %v", statErr)
	}
}

func TestInstallRejectsUnsafeID(t *testing.T) {
	marketTestCatalogs(t)
	for _, id := range []string{"../escape", "Upper", ".hidden", "a b"} {
		if err := Install(id, false); err == nil {
			t.Fatalf("Install(%q) succeeded", id)
		}
	}
}

func TestEnableDisableRemove(t *testing.T) {
	root := marketTestCatalogs(t)
	src := filepath.Join(root, catalogDirName, "demo")
	writeMarketPlugin(t, src, "demo", "plugin.json")
	if err := Install("demo", false); err != nil {
		t.Fatal(err)
	}

	if err := Enable("demo"); err != nil {
		t.Fatal(err)
	}
	list, err := List()
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || !list[0].Enabled {
		t.Fatalf("list after enable = %+v", list)
	}
	state, err := readState(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(state.Enabled) != 1 || state.Enabled[0] != "demo" {
		t.Fatalf("state = %+v", state)
	}

	if err := Enable("demo"); err != nil {
		t.Fatal(err)
	}
	state, err = readState(root)
	if err != nil {
		t.Fatal(err)
	}
	if len(state.Enabled) != 1 {
		t.Fatalf("enable must be idempotent: %+v", state)
	}

	if err := Disable("demo"); err != nil {
		t.Fatal(err)
	}
	list, err = List()
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0].Enabled {
		t.Fatalf("list after disable = %+v", list)
	}

	if err := Enable("missing"); err == nil {
		t.Fatal("expected an error when enabling an unknown plugin")
	}
	if err := Enable("../demo"); err == nil {
		t.Fatal("expected an error for an unsafe id")
	}

	if err := Remove("demo"); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "demo")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("plugin directory still exists: %v", err)
	}
	list, err = List()
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 0 {
		t.Fatalf("list after remove = %+v", list)
	}
	if err := Remove("demo"); err == nil {
		t.Fatal("expected an error when removing a missing plugin")
	}
}

func TestValidateManifest(t *testing.T) {
	valid := Manifest{ID: "ok.plugin-1", Name: "OK", Version: "1.0.0", Entry: "plugin.json"}
	if err := ValidateManifest(valid); err != nil {
		t.Fatalf("valid manifest rejected: %v", err)
	}
	bad := []Manifest{
		{ID: "", Name: "x", Version: "1", Entry: "plugin.json"},
		{ID: "Upper", Name: "x", Version: "1", Entry: "plugin.json"},
		{ID: "../x", Name: "x", Version: "1", Entry: "plugin.json"},
		{ID: "ok", Name: "", Version: "1", Entry: "plugin.json"},
		{ID: "ok", Name: "x", Version: "", Entry: "plugin.json"},
		{ID: "ok", Name: "x", Version: "1", Entry: "../plugin.json"},
		{ID: "ok", Name: "x", Version: "1", Entry: "/abs/plugin.json"},
		{ID: "ok", Name: "x", Version: "1", Entry: `C:\plugin.json`},
		{ID: "ok", Name: "x", Version: "1", Entry: ""},
	}
	for i, m := range bad {
		if err := ValidateManifest(m); err == nil {
			t.Fatalf("bad manifest %d accepted: %+v", i, m)
		}
	}
}

func TestStateFileIsValidJSON(t *testing.T) {
	root := marketTestCatalogs(t)
	src := filepath.Join(root, catalogDirName, "demo")
	writeMarketPlugin(t, src, "demo", "plugin.json")
	if err := Install("demo", false); err != nil {
		t.Fatal(err)
	}
	if err := Enable("demo"); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(root, stateFileName))
	if err != nil {
		t.Fatal(err)
	}
	var state stateDoc
	if err := json.Unmarshal(data, &state); err != nil {
		t.Fatalf("state.json is not valid JSON: %v", err)
	}
	if len(state.Enabled) != 1 || state.Enabled[0] != "demo" {
		t.Fatalf("state = %+v", state)
	}
}
