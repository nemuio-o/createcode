package mcp

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"testing"
	"time"
)

// TestFakeServerMain acts as a tiny MCP server when re-executed by the test
// binary (see TestClientAgainstFakeServer).
func TestFakeServerMain(t *testing.T) {
	if os.Getenv("CC_MCP_FAKE") != "1" {
		return
	}
	sc := bufio.NewScanner(os.Stdin)
	sc.Buffer(make([]byte, 0, 64*1024), 1<<20)
	for sc.Scan() {
		var req struct {
			ID     *int            `json:"id"`
			Method string          `json:"method"`
			Params json.RawMessage `json:"params"`
		}
		if json.Unmarshal(sc.Bytes(), &req) != nil || req.ID == nil {
			continue // skip notifications / non-JSON noise
		}
		var result string
		switch req.Method {
		case "initialize":
			result = `{"protocolVersion":"2024-11-05","capabilities":{}}`
		case "tools/list":
			result = `{"tools":[{"name":"echo","description":"echo back","inputSchema":{"type":"object"}}]}`
		case "tools/call":
			result = `{"content":[{"type":"text","text":"pong"}]}`
		default:
			result = `{}`
		}
		fmt.Fprintf(os.Stdout, "{\"jsonrpc\":\"2.0\",\"id\":%d,\"result\":%s}\n", *req.ID, result)
	}
	os.Exit(0)
}

func TestClientAgainstFakeServer(t *testing.T) {
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	client, err := Start(context.Background(), ServerConfig{
		Command: exe,
		Args:    []string{"-test.run=TestFakeServerMain"},
		Env:     map[string]string{"CC_MCP_FAKE": "1"},
	})
	if err != nil {
		t.Fatal(err)
	}
	defer client.Close()

	if err := client.Initialize(); err != nil {
		t.Fatal(err)
	}
	tools, err := client.ListTools()
	if err != nil || len(tools) != 1 || tools[0].Name != "echo" {
		t.Fatalf("tools = %+v, err = %v", tools, err)
	}
	out, err := client.CallTool("echo", nil)
	if err != nil || out != "pong" {
		t.Fatalf("call = %q, err = %v", out, err)
	}
}

func TestEntriesResolveLifecycleAndTrust(t *testing.T) {
	cfg := Config{Servers: map[string]ServerConfig{
		"b": {Command: "x", Trusted: true},
		"a": {Command: "y", Disabled: true},
	}}
	es := Entries(cfg)
	if len(es) != 2 || es[0].Name != "a" || es[1].Name != "b" {
		t.Fatalf("Entries = %+v, want sorted a,b", es)
	}
	if es[0].Enabled || !es[1].Enabled {
		t.Fatalf("enabled = %v/%v, want false/true", es[0].Enabled, es[1].Enabled)
	}
	if es[0].Runnable() == nil {
		t.Fatalf("disabled server should not be runnable")
	}
	if err := es[1].Runnable(); err != nil {
		t.Fatalf("trusted+enabled server runnable: %v", err)
	}
	// Trust defaults to false: a server without the flag is not runnable.
	only := Entries(Config{Servers: map[string]ServerConfig{"c": {Command: "z"}}})
	if len(only) != 1 || !only[0].Enabled || only[0].Trusted || only[0].Runnable() == nil {
		t.Fatalf("untrusted default = %+v, want enabled but not runnable", only)
	}
}

func TestSetEnabledTrustedPersist(t *testing.T) {
	root := t.TempDir()
	isolateHome(t)
	if err := os.MkdirAll(filepath.Join(root, ".createcode"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".createcode", "mcp.json"),
		[]byte(`{"servers":{"s":{"command":"echo","args":["hi"]}}}`), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := SetTrusted(root, SourceCreateCode, "s", true); err != nil {
		t.Fatalf("SetTrusted: %v", err)
	}
	if !LoadTrust(root).Has(SourceCreateCode, "s") {
		t.Fatal("project trust must be recorded in the user allowlist, not the repository")
	}
	if err := SetEnabled(root, SourceCreateCode, "s", false); err != nil {
		t.Fatalf("SetEnabled: %v", err)
	}
	got := LoadConfig(root).Servers["s"]
	if got.Trusted || !got.Disabled || got.Command != "echo" || len(got.Args) != 1 {
		t.Fatalf("persisted server = %+v, want inline trust untouched and disabled", got)
	}
	if e, _ := Resolve(root).Config.Lookup("s"); !e.Trusted {
		t.Fatalf("resolved entry = %+v, want the allowlist to grant trust", e)
	}
	if err := SetTrusted(root, SourceCreateCode, "s", false); err != nil {
		t.Fatalf("untrust: %v", err)
	}
	if LoadTrust(root).Has(SourceCreateCode, "s") {
		t.Fatal("untrust must drop the allowlist entry")
	}
	e, ok := LoadConfig(root).Lookup("s")
	if !ok || e.Runnable() == nil {
		t.Fatalf("entry = %+v, ok=%v: want disabled (not runnable)", e, ok)
	}
	if err := SetEnabled(root, SourceCreateCode, "missing", true); err == nil {
		t.Fatalf("SetEnabled unknown server: err = nil, want error")
	}
	if err := SetTrusted(root, SourceCreateCode, "missing", true); err == nil {
		t.Fatalf("SetTrusted unknown server: err = nil, want error")
	}
	if _, ok := LoadConfig(root).Lookup("missing"); ok {
		t.Fatalf("Lookup(missing) = ok, want false")
	}
}

func TestDefinitionDigestCoversExecutionFields(t *testing.T) {
	base := ServerConfig{
		Type: "stdio", Command: "x", Args: []string{"a"},
		Env: map[string]string{"A": "1"}, URL: "u",
		Headers: map[string]string{"H": "v"}, TimeoutSeconds: 5, Approval: "ask",
	}
	want := DefinitionDigest(base)
	changes := []struct {
		name   string
		mutate func(*ServerConfig)
	}{
		{"type", func(sc *ServerConfig) { sc.Type = "http" }},
		{"command", func(sc *ServerConfig) { sc.Command = "y" }},
		{"raw command", func(sc *ServerConfig) { sc.RawCommand = "y" }},
		{"args", func(sc *ServerConfig) { sc.Args = []string{"b"} }},
		{"raw args", func(sc *ServerConfig) { sc.RawArgs = []string{"${SECRET}"} }},
		{"env", func(sc *ServerConfig) { sc.Env = map[string]string{"A": "2"} }},
		{"url", func(sc *ServerConfig) { sc.URL = "v" }},
		{"raw url", func(sc *ServerConfig) { sc.RawURL = "w" }},
		{"headers", func(sc *ServerConfig) { sc.Headers = map[string]string{"H": "w"} }},
		{"timeout", func(sc *ServerConfig) { sc.TimeoutSeconds = 6 }},
		{"approval", func(sc *ServerConfig) { sc.Approval = "never" }},
	}
	for _, tc := range changes {
		sc := base
		tc.mutate(&sc)
		if DefinitionDigest(sc) == want {
			t.Fatalf("%s did not change the digest", tc.name)
		}
	}
	for _, tc := range []struct {
		name   string
		mutate func(*ServerConfig)
	}{
		{"trusted", func(sc *ServerConfig) { sc.Trusted = true }},
		{"disabled", func(sc *ServerConfig) { sc.Disabled = true }},
		{"source", func(sc *ServerConfig) { sc.Source = SourceClaudeUser }},
	} {
		sc := base
		tc.mutate(&sc)
		if DefinitionDigest(sc) != want {
			t.Fatalf("%s must not change the digest", tc.name)
		}
	}
}

func TestSetTrustedRefusesCorruptTrustFile(t *testing.T) {
	isolateHome(t)
	root := t.TempDir()
	writeFile(t, filepath.Join(root, ".createcode", "mcp.json"), `{"servers":{"s":{"command":"x"}}}`)
	path, err := trustPath(root)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := SetTrusted(root, SourceCreateCode, "s", true); err == nil {
		t.Fatal("a corrupt trust file must abort the write")
	}
	if data, err := os.ReadFile(path); err != nil || string(data) != "{" {
		t.Fatalf("corrupt file was overwritten: %q, %v", data, err)
	}
}

func TestConcurrentTrustWritesKeepEveryEntry(t *testing.T) {
	isolateHome(t)
	root := t.TempDir()
	writeFile(t, filepath.Join(root, ".createcode", "mcp.json"),
		`{"servers":{"a":{"command":"x"},"b":{"command":"y"}}}`)
	var wg sync.WaitGroup
	for _, name := range []string{"a", "b", "a", "b"} {
		wg.Add(1)
		go func(name string) {
			defer wg.Done()
			if err := SetTrusted(root, SourceCreateCode, name, true); err != nil {
				t.Errorf("SetTrusted(%s): %v", name, err)
			}
		}(name)
	}
	wg.Wait()
	for _, name := range []string{"a", "b"} {
		if !LoadTrust(root).Has(SourceCreateCode, name) {
			t.Fatalf("concurrent grant dropped %q", name)
		}
	}
}

func TestConcurrentUserConfigWritesFromDifferentRootsKeepEveryEntry(t *testing.T) {
	home := isolateHome(t)
	writeFile(t, filepath.Join(home, ".createcode", "mcp.json"),
		`{"servers":{"a":{"command":"x"},"b":{"command":"y"}}}`)
	roots := []string{t.TempDir(), t.TempDir()}
	var wg sync.WaitGroup
	for i, name := range []string{"a", "b", "a", "b"} {
		wg.Add(1)
		go func(root, name string) {
			defer wg.Done()
			if err := SetEnabled(root, SourceCreateCodeGen, name, false); err != nil {
				t.Errorf("SetEnabled(%s): %v", name, err)
			}
		}(roots[i%len(roots)], name)
	}
	wg.Wait()
	cfg := loadConfigFile(filepath.Join(home, ".createcode", "mcp.json"))
	for _, name := range []string{"a", "b"} {
		sc, ok := cfg.Servers[name]
		if !ok || !sc.Disabled {
			t.Fatalf("concurrent user-config write dropped %q: %+v", name, cfg.Servers)
		}
	}
}

func TestUserConfigLockIsSharedAcrossWorkspaces(t *testing.T) {
	if os.Getenv("MCP_LOCK_HELPER") == "1" {
		unlock, err := acquireFileLock(os.Getenv("MCP_LOCK_PATH"), 0o755)
		if err != nil {
			t.Fatal(err)
		}
		defer unlock()
		if err := os.WriteFile(os.Getenv("MCP_LOCK_READY"), []byte("ready"), 0o644); err != nil {
			t.Fatal(err)
		}
		deadline := time.Now().Add(30 * time.Second)
		for time.Now().Before(deadline) {
			if _, err := os.Stat(os.Getenv("MCP_LOCK_RELEASE")); err == nil {
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatal("release marker was not written")
	}

	home := isolateHome(t)
	path := filepath.Join(home, ".createcode", "mcp.json")
	writeFile(t, path, `{"servers":{"b":{"command":"x"}}}`)
	root := t.TempDir()
	ready := filepath.Join(t.TempDir(), "ready")
	release := filepath.Join(t.TempDir(), "release")
	cmd := exec.Command(os.Args[0], "-test.run=^TestUserConfigLockIsSharedAcrossWorkspaces$", "-test.timeout=60s")
	cmd.Env = append(os.Environ(),
		"MCP_LOCK_HELPER=1", "MCP_LOCK_PATH="+path,
		"MCP_LOCK_READY="+ready, "MCP_LOCK_RELEASE="+release,
	)
	var out bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &out
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	defer func() {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	}()
	deadline := time.Now().Add(30 * time.Second)
	for {
		if _, err := os.Stat(ready); err == nil {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("helper did not take the lock: %v\n%s", cmd.ProcessState, out.String())
		}
		time.Sleep(10 * time.Millisecond)
	}

	done := make(chan error, 1)
	go func() { done <- SetEnabled(root, SourceCreateCodeGen, "b", false) }()
	select {
	case err := <-done:
		t.Fatalf("another workspace wrote while the user config lock was held: %v", err)
	case <-time.After(300 * time.Millisecond):
	}
	if err := os.WriteFile(release, []byte("go"), 0o644); err != nil {
		t.Fatal(err)
	}
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("write did not resume after the lock was released: %v", err)
		}
	case <-time.After(10 * time.Second):
		t.Fatal("write did not resume after the lock was released")
	}
	if err := cmd.Wait(); err != nil {
		t.Fatalf("helper failed: %v\n%s", err, out.String())
	}
}

func TestFileLockDoesNotRemoveAnotherOwnersLock(t *testing.T) {
	path := filepath.Join(t.TempDir(), "mcp.json")
	unlock, err := acquireFileLock(path, 0o755)
	if err != nil {
		t.Fatal(err)
	}
	lock := path + ".lock"
	if err := os.Remove(lock); err != nil {
		t.Fatal(err)
	}
	writeFile(t, lock, "another-owner")
	unlock()
	if _, err := os.Stat(lock); err != nil {
		t.Fatal("unlock removed a lock owned by another process")
	}
}

func TestConfigLockReleasedOnPanic(t *testing.T) {
	isolateHome(t)
	root := t.TempDir()
	func() {
		defer func() {
			if recover() == nil {
				t.Fatal("withConfigLock did not propagate the panic")
			}
		}()
		_ = withConfigLock(root, nil, func() error { panic("boom") })
	}()
	unlock, err := acquireTrustLock(root)
	if err != nil {
		t.Fatalf("trust lock leaked after panic: %v", err)
	}
	unlock()
}

func TestRevokeDropsInlineTrustForAnySource(t *testing.T) {
	home := isolateHome(t)
	root := t.TempDir()
	inline := filepath.Join(home, ".createcode", "mcp.json")
	writeFile(t, inline, `{"servers":{"s":{"command":"x","trusted":true}}}`)
	writeFile(t, filepath.Join(root, ".mcp.json"), `{"mcpServers":{"s":{"command":"x"}}}`)
	if err := SetTrusted(root, SourceClaudeProject, "s", true); err != nil {
		t.Fatal(err)
	}
	if err := SetTrusted(root, SourceClaudeProject, "s", false); err != nil {
		t.Fatal(err)
	}
	if LoadTrust(root).Has(SourceClaudeProject, "s") {
		t.Fatal("untrust must drop the allowlist entry")
	}
	data, err := os.ReadFile(inline)
	if err != nil {
		t.Fatal(err)
	}
	var doc struct {
		Servers map[string]struct {
			Trusted bool `json:"trusted"`
		} `json:"servers"`
	}
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatal(err)
	}
	if doc.Servers["s"].Trusted {
		t.Fatalf("inline trust survived revoke: %s", data)
	}
}
