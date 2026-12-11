package tool

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"

	"github.com/nemuio-o/createcode/internal/workspacetrust"
)

func TestBashToolInjectsProjectEnv(t *testing.T) {
	t.Setenv("CREATECODE_USER_CONFIG", filepath.Join(t.TempDir(), "none.conf"))
	dir := t.TempDir()
	workspacetrust.TrustForTest(t, dir)
	os.MkdirAll(filepath.Join(dir, ".createcode"), 0o755)
	if err := os.WriteFile(filepath.Join(dir, ".createcode", "config"), []byte("env.CC_TEST_PROJECT = injected\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	bt := BashTool{WS: &Workspace{Root: dir}}
	echo := "echo $CC_TEST_PROJECT"
	if runtime.GOOS == "windows" {
		echo = "echo %CC_TEST_PROJECT%"
	}
	res, err := bt.Run(context.Background(), json.RawMessage(`{"command":"`+echo+`"}`))
	if err != nil {
		t.Fatal(err)
	}
	if res.IsError || !strings.Contains(res.Output, "injected") {
		t.Fatalf("project env not injected, output = %q isErr=%v", res.Output, res.IsError)
	}
	// Existing process variables win over the project setting.
	t.Setenv("CC_TEST_PROJECT", "process-wins")
	res2, err := bt.Run(context.Background(), json.RawMessage(`{"command":"`+echo+`"}`))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(res2.Output, "injected") || !strings.Contains(res2.Output, "process-wins") {
		t.Fatalf("process env should win, output = %q", res2.Output)
	}
}

func TestBashToolInjectsProfileEnv(t *testing.T) {
	t.Setenv("CREATECODE_USER_CONFIG", filepath.Join(t.TempDir(), "none.conf"))
	dir := t.TempDir()
	workspacetrust.TrustForTest(t, dir)
	os.MkdirAll(filepath.Join(dir, ".createcode"), 0o755)
	if err := os.WriteFile(filepath.Join(dir, ".createcode", "config"), []byte("env.CC_TEST_PROFILE = base\nprofile.work.env.CC_TEST_PROFILE = work-only\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	bt := BashTool{WS: &Workspace{Root: dir, Profile: "work"}}
	echo := "echo %CC_TEST_PROFILE%"
	if runtime.GOOS != "windows" {
		echo = "echo $CC_TEST_PROFILE"
	}
	res, err := bt.Run(context.Background(), json.RawMessage(`{"command":"`+echo+`"}`))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(res.Output, "base") || !strings.Contains(res.Output, "work-only") {
		t.Fatalf("profile env should be injected and win, output = %q", res.Output)
	}
	// Without a profile the top-level value applies (and profile-only is absent).
	bt.WS.Profile = ""
	res2, err := bt.Run(context.Background(), json.RawMessage(`{"command":"`+echo+`"}`))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(res2.Output, "base") || strings.Contains(res2.Output, "work-only") {
		t.Fatalf("profile env must not apply without a profile, output = %q", res2.Output)
	}
}

func TestMergeEnvProcessWinsCaseInsensitiveOnWindows(t *testing.T) {
	t.Setenv("CC_CASE_TEST", "proc")
	got := mergeEnv(map[string]string{"cc_case_test": "file"})
	present := false
	for _, kv := range got {
		if kv == "cc_case_test=file" {
			present = true
		}
	}
	if runtime.GOOS == "windows" && present {
		t.Fatal("windows must treat env keys case-insensitively so the process value wins")
	}
	if runtime.GOOS != "windows" && !present {
		t.Fatal("unix env keys are case-sensitive; the extra var should be added")
	}
}

func TestIsSecretKey(t *testing.T) {
	secret := []string{"GITHUB_TOKEN", "db_password", "MY_SECRET", "OPENAI_API_KEY", "AWS_ACCESS_KEY_ID", "apiKey", "CLIENT_CREDENTIAL"}
	for _, k := range secret {
		if !isSecretKey(k) {
			t.Fatalf("%q should be secret", k)
		}
	}
	plain := []string{"PATH", "HOME", "LANG", "GOPATH", "NODE_ENV", "USER",
		"SSH_AUTH_SOCK", "GIT_AUTHOR_NAME", "GIT_AUTHOR_EMAIL", "TOKENIZERS_PARALLELISM"}
	for _, k := range plain {
		if isSecretKey(k) {
			t.Fatalf("%q should not be secret", k)
		}
	}
}

func TestSanitizeEnv(t *testing.T) {
	in := []string{"PATH=/usr/bin", "GITHUB_TOKEN=abc", "HOME=/home/x", "MY_SECRET=s3cr3t", "LANG=C"}
	out := SanitizeEnv(in)
	joined := strings.Join(out, ",")
	for _, want := range []string{"PATH=/usr/bin", "HOME=/home/x", "LANG=C"} {
		if !strings.Contains(joined, want) {
			t.Fatalf("sanitized env %v missing %q", out, want)
		}
	}
	for _, bad := range []string{"GITHUB_TOKEN", "MY_SECRET"} {
		if strings.Contains(joined, bad) {
			t.Fatalf("sanitized env %v should not contain %q", out, bad)
		}
	}
}

func TestRunShellWithEnvUsesGivenEnv(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("uses sh syntax")
	}
	res, err := RunShellWithEnv(context.Background(), t.TempDir(), "echo $ONLYVAR", []string{"ONLYVAR=hello", "PATH=/usr/bin:/bin"})
	if err != nil {
		t.Fatal(err)
	}
	if res.IsError || strings.TrimSpace(res.Output) != "hello" {
		t.Fatalf("res = %+v", res)
	}
}
