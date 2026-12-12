package tool

import (
	"context"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/nemuio-o/createcode/internal/approval"
)

func TestRemoteExecRequiresApprovalAndIsRegistered(t *testing.T) {
	ws := mustWS(t)
	if !(RemoteExecTool{WS: ws}).RequiresApproval() {
		t.Fatal("remote_exec must require approval")
	}
	names := strings.Join(DefaultRegistry(ws).Names(), ",")
	if !strings.Contains(names, "remote_exec") {
		t.Fatalf("default registry is missing remote_exec: %s", names)
	}
	if strings.Contains(strings.Join(ReadOnlyRegistry(ws).Names(), ","), "remote_exec") {
		t.Fatal("read-only registry must not expose remote_exec")
	}
}

func TestRemoteExecObeysCommandDenyList(t *testing.T) {
	p := approval.ParsePolicy(approval.Auto{}, []byte("deny_cmd = rm *\n"))
	args := mustJSON(t, map[string]string{"host": "box", "command": "rm -rf /"})
	if !p.DeniedCall("remote_exec", args) {
		t.Fatal("remote_exec command must be checked against deny_cmd")
	}
}

func TestRemoteExecUnknownHost(t *testing.T) {
	path := filepath.Join(t.TempDir(), "ssh.json")
	if err := os.WriteFile(path, []byte(`{"hosts":{}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CREATECODE_SSH_CONFIG", path)
	ws := mustWS(t)
	res, err := (RemoteExecTool{WS: ws}).Run(context.Background(), mustJSON(t, map[string]string{"host": "nope", "command": "echo hi"}))
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if !res.IsError || res.ExitCode != -1 || !strings.Contains(res.Output, "unknown ssh host") {
		t.Fatalf("result = %+v", res)
	}
}

func TestRemoteExecEmptyArgs(t *testing.T) {
	ws := mustWS(t)
	if _, err := (RemoteExecTool{WS: ws}).Run(context.Background(), mustJSON(t, map[string]string{"command": "echo hi"})); err == nil {
		t.Fatal("missing host must fail")
	}
	if _, err := (RemoteExecTool{WS: ws}).Run(context.Background(), mustJSON(t, map[string]string{"host": "box"})); err == nil {
		t.Fatal("missing command must fail")
	}
}

func TestRemoteExecToolRun(t *testing.T) {
	cfg := filepath.Join(t.TempDir(), "ssh.json")
	if err := os.WriteFile(cfg, []byte(`{"hosts":{"box":{"host":"example.test","workdir":"/srv"}}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("CREATECODE_SSH_CONFIG", cfg)

	bin := t.TempDir()
	if runtime.GOOS == "windows" {
		if err := os.WriteFile(filepath.Join(bin, "ssh.cmd"), []byte("@echo off\r\necho remote-ok\r\nexit /b 0\r\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	} else {
		path := filepath.Join(bin, "ssh")
		if err := os.WriteFile(path, []byte("#!/bin/sh\necho remote-ok\n"), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))

	ws := mustWS(t)
	res, err := (RemoteExecTool{WS: ws}).Run(context.Background(), mustJSON(t, map[string]any{
		"host": "box", "command": "echo hi", "timeout_sec": 5, "cwd": "/tmp",
	}))
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if res.IsError || res.ExitCode != 0 || !strings.Contains(res.Output, "remote-ok") {
		t.Fatalf("result = %+v", res)
	}
}
