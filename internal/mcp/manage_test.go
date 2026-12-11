package mcp

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func readDocument(t *testing.T, path string) (map[string]json.RawMessage, map[string]json.RawMessage) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var top map[string]json.RawMessage
	if err := json.Unmarshal(data, &top); err != nil {
		t.Fatalf("parse %s: %v", path, err)
	}
	servers := map[string]json.RawMessage{}
	if raw, ok := top["servers"]; ok {
		if err := json.Unmarshal(raw, &servers); err != nil {
			t.Fatalf("parse servers in %s: %v", path, err)
		}
	}
	return top, servers
}

func decodeServer(t *testing.T, raw json.RawMessage) ServerConfig {
	t.Helper()
	var sc ServerConfig
	if err := json.Unmarshal(raw, &sc); err != nil {
		t.Fatalf("decode server: %v", err)
	}
	return sc
}

func TestAddServerLocalProject(t *testing.T) {
	isolateHome(t)
	root := t.TempDir()

	res, err := AddServer(root, AddOptions{
		Name:    "local",
		Command: "node",
		Args:    []string{"server.js", "--flag"},
		Env:     map[string]string{"TOKEN": "abc"},
		Scope:   ScopeProject,
	})
	if err != nil {
		t.Fatalf("AddServer: %v", err)
	}
	wantPath := filepath.Join(root, ".createcode", "mcp.json")
	if res.Path != wantPath || res.Scope != ScopeProject || res.Name != "local" {
		t.Fatalf("result = %+v, want path %s", res, wantPath)
	}

	_, servers := readDocument(t, wantPath)
	sc := decodeServer(t, servers["local"])
	if sc.Command != "node" || len(sc.Args) != 2 || sc.Args[0] != "server.js" || sc.Args[1] != "--flag" {
		t.Fatalf("stored command/args = %+v", sc)
	}
	if sc.Env["TOKEN"] != "abc" {
		t.Fatalf("stored env = %+v", sc.Env)
	}
	if sc.URL != "" || sc.Type != "" {
		t.Fatalf("local server must be stdio: %+v", sc)
	}

	entry, ok := Resolve(root).Config.Lookup("local")
	if !ok || entry.Source != SourceCreateCode || entry.Config.Command != "node" {
		t.Fatalf("list resolution = %+v, ok=%v", entry, ok)
	}
}

func TestAddServerRemote(t *testing.T) {
	isolateHome(t)
	root := t.TempDir()

	if _, err := AddServer(root, AddOptions{Name: "remote", URL: "https://example.test/mcp", Scope: ScopeProject}); err != nil {
		t.Fatalf("AddServer: %v", err)
	}
	_, servers := readDocument(t, filepath.Join(root, ".createcode", "mcp.json"))
	sc := decodeServer(t, servers["remote"])
	if sc.Type != "http" || sc.URL != "https://example.test/mcp" || sc.Command != "" {
		t.Fatalf("stored remote = %+v", sc)
	}
	entry, ok := Resolve(root).Config.Lookup("remote")
	if !ok || entry.Transport() != "http" {
		t.Fatalf("remote transport = %q, ok=%v", entry.Transport(), ok)
	}
}

func TestAddServerValidation(t *testing.T) {
	isolateHome(t)
	root := t.TempDir()
	cases := []struct {
		name string
		opt  AddOptions
		want string
	}{
		{"empty name", AddOptions{Command: "node"}, "name is required"},
		{"both", AddOptions{Name: "x", Command: "node", URL: "https://example.test"}, "mutually exclusive"},
		{"neither", AddOptions{Name: "x"}, "one of --command or --url"},
		{"arg with url", AddOptions{Name: "x", URL: "https://example.test", Args: []string{"a"}}, "require --command"},
		{"env with url", AddOptions{Name: "x", URL: "https://example.test", Env: map[string]string{"A": "b"}}, "require --command"},
		{"bad env", AddOptions{Name: "x", Command: "node", Env: map[string]string{"A=B": "c"}}, "invalid environment variable"},
		{"bad scope", AddOptions{Name: "x", Command: "node", Scope: Scope("global")}, "invalid scope"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			_, err := AddServer(root, tc.opt)
			if err == nil || !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("err = %v, want %q", err, tc.want)
			}
		})
	}
	if _, err := os.Stat(filepath.Join(root, ".createcode", "mcp.json")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("validation failure must not create a config: %v", err)
	}
}

func TestAddServerPreservesExistingSettings(t *testing.T) {
	isolateHome(t)
	root := t.TempDir()
	path := filepath.Join(root, ".createcode", "mcp.json")
	writeFile(t, path, `{"servers":{"old":{"command":"old","args":["x"],"custom":{"keep":true}}},"theme":"dark"}`)

	if _, err := AddServer(root, AddOptions{Name: "new", Command: "node", Scope: ScopeProject}); err != nil {
		t.Fatalf("AddServer: %v", err)
	}
	top, servers := readDocument(t, path)
	if string(top["theme"]) != `"dark"` {
		t.Fatalf("unrelated top-level key lost: %s", top["theme"])
	}
	old := decodeServer(t, servers["old"])
	if old.Command != "old" || len(old.Args) != 1 || old.Args[0] != "x" {
		t.Fatalf("existing server changed: %+v", old)
	}
	if !strings.Contains(string(servers["old"]), `"custom"`) {
		t.Fatalf("unknown field in existing server lost: %s", servers["old"])
	}
	if _, ok := servers["new"]; !ok {
		t.Fatal("new server was not added")
	}
}

func TestAddServerDuplicateForce(t *testing.T) {
	isolateHome(t)
	root := t.TempDir()
	path := filepath.Join(root, ".createcode", "mcp.json")
	writeFile(t, path, `{"servers":{"dup":{"command":"old"},"other":{"command":"keep"}}}`)
	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}

	if _, err := AddServer(root, AddOptions{Name: "dup", Command: "new", Scope: ScopeProject}); err == nil {
		t.Fatal("duplicate without force must fail")
	}
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(after) != string(before) {
		t.Fatalf("failed add changed the config:\n%s", after)
	}

	if _, err := AddServer(root, AddOptions{Name: "dup", Command: "new", Args: []string{"--x"}, Scope: ScopeProject, Force: true}); err != nil {
		t.Fatalf("force add: %v", err)
	}
	_, servers := readDocument(t, path)
	dup := decodeServer(t, servers["dup"])
	if dup.Command != "new" || len(dup.Args) != 1 || dup.Args[0] != "--x" {
		t.Fatalf("forced replacement = %+v", dup)
	}
	if other := decodeServer(t, servers["other"]); other.Command != "keep" {
		t.Fatalf("other server changed: %+v", other)
	}

	if _, err := AddServer(root, AddOptions{Name: "dup", URL: "https://example.test/mcp", Scope: ScopeProject, Force: true}); err != nil {
		t.Fatalf("force remote add: %v", err)
	}
	_, servers = readDocument(t, path)
	dup = decodeServer(t, servers["dup"])
	if dup.Type != "http" || dup.URL != "https://example.test/mcp" || dup.Command != "" || dup.Args != nil {
		t.Fatalf("forced remote replacement = %+v", dup)
	}
}

func TestRemoveServer(t *testing.T) {
	isolateHome(t)
	root := t.TempDir()
	path := filepath.Join(root, ".createcode", "mcp.json")
	writeFile(t, path, `{"servers":{"a":{"command":"a"},"b":{"command":"b"}},"theme":"dark"}`)

	res, err := RemoveServer(root, "a", ScopeProject)
	if err != nil {
		t.Fatalf("RemoveServer: %v", err)
	}
	if !res.Removed || res.Path != path {
		t.Fatalf("result = %+v", res)
	}
	top, servers := readDocument(t, path)
	if _, ok := servers["a"]; ok {
		t.Fatal("removed server is still present")
	}
	if b := decodeServer(t, servers["b"]); b.Command != "b" {
		t.Fatalf("unrelated server changed: %+v", b)
	}
	if string(top["theme"]) != `"dark"` {
		t.Fatalf("unrelated top-level key lost: %s", top["theme"])
	}

	before, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := RemoveServer(root, "missing", ScopeProject); err == nil {
		t.Fatal("removing an unknown server must fail")
	}
	after, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(after) != string(before) {
		t.Fatalf("failed remove changed the config:\n%s", after)
	}
	if _, err := RemoveServer(root, "x", ScopeProject); err == nil {
		t.Fatal("removing from a missing config must fail")
	}
}

func TestManageCorruptConfigLeavesFileUntouched(t *testing.T) {
	isolateHome(t)
	root := t.TempDir()
	path := filepath.Join(root, ".createcode", "mcp.json")
	for _, body := range []string{`{"servers":`, `{"servers":[]}`, `null`} {
		writeFile(t, path, body)
		if _, err := AddServer(root, AddOptions{Name: "x", Command: "node", Scope: ScopeProject}); err == nil {
			t.Fatalf("add must fail for %q", body)
		}
		after, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if string(after) != body {
			t.Fatalf("add changed corrupt config %q to %q", body, after)
		}
		if _, err := RemoveServer(root, "x", ScopeProject); err == nil {
			t.Fatalf("remove must fail for %q", body)
		}
		after, err = os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if string(after) != body {
			t.Fatalf("remove changed corrupt config %q to %q", body, after)
		}
	}
}

func TestManageScopeUser(t *testing.T) {
	home := isolateHome(t)
	root := t.TempDir()

	res, err := AddServer(root, AddOptions{Name: "user-level", Command: "node", Scope: ScopeUser})
	if err != nil {
		t.Fatalf("AddServer user scope: %v", err)
	}
	want := filepath.Join(home, ".createcode", "mcp.json")
	if res.Path != want {
		t.Fatalf("user path = %s, want %s", res.Path, want)
	}
	if _, err := os.Stat(filepath.Join(root, ".createcode", "mcp.json")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("user scope must not write the project config: %v", err)
	}
	entry, ok := Resolve(root).Config.Lookup("user-level")
	if !ok || entry.Source != SourceCreateCodeGen {
		t.Fatalf("user definition = %+v, ok=%v", entry, ok)
	}

	if _, err := RemoveServer(root, "user-level", ScopeUser); err != nil {
		t.Fatalf("RemoveServer user scope: %v", err)
	}
	if _, ok := Resolve(root).Config.Lookup("user-level"); ok {
		t.Fatal("removed user definition still resolves")
	}
}

func TestAtomicWriteKeepsOriginalOnRenameFailure(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "mcp.json")
	if err := os.WriteFile(path, []byte("original"), 0o644); err != nil {
		t.Fatal(err)
	}
	err := writeFileAtomicWith(path, []byte("replacement"), func(string, string) error {
		return errors.New("rename failed")
	})
	if err == nil {
		t.Fatal("writeFileAtomicWith: want rename error")
	}
	got, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "original" {
		t.Fatalf("original changed to %q", got)
	}
	temps, err := filepath.Glob(filepath.Join(dir, "mcp-*.tmp"))
	if err != nil {
		t.Fatal(err)
	}
	if len(temps) != 0 {
		t.Fatalf("temporary files left behind: %v", temps)
	}
}
