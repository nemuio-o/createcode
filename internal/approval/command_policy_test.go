package approval

import (
	"context"
	"encoding/json"
	"path/filepath"
	"testing"
)

func cmdArgs(command string) json.RawMessage {
	b, _ := json.Marshal(map[string]string{"command": command})
	return json.RawMessage(b)
}

func TestMatchCommand(t *testing.T) {
	cases := []struct {
		pattern, cmd string
		want         bool
	}{
		{"go test ./...", "go test ./...", true},
		{"go test ./...", "go vet ./...", false},
		{"go *", "go test ./...", true},
		{"go *", "gofmt .", false},
		{"", "go test", false},
		{"go test", "", false},
	}
	for _, tc := range cases {
		if got := MatchCommand(tc.pattern, tc.cmd); got != tc.want {
			t.Fatalf("MatchCommand(%q, %q) = %v, want %v", tc.pattern, tc.cmd, got, tc.want)
		}
	}
}

func TestMatchCommandNormalization(t *testing.T) {
	cases := []struct {
		name, pattern, cmd string
		want               bool
	}{
		{"exact", "rm -rf /", "rm -rf /", true},
		{"pattern uppercase", "RM -RF /", "rm -rf /", true},
		{"command uppercase", "rm -rf /", "RM -RF /", true},
		{"both mixed case", "Rm -Rf /", "rM -rF /", true},
		{"windows separators", "rm -rf c:/windows", `rm -rf C:\Windows`, true},
		{"windows separators nested", "rm -rf c:/windows/system32", `rm -rf C:\Windows\System32`, true},
		{"double quotes", `rm -rf "C:\Windows"`, "rm -rf c:/windows", true},
		{"single quotes", `rm -rf 'C:\Windows'`, "rm -rf c:/windows", true},
		{"quoted path with spaces", `rm -rf 'c:\program files'`, `rm -rf "C:\Program Files"`, true},
		{"repeated spaces", "rm   -rf /", "rm -rf /", true},
		{"tab whitespace", "rm\t-rf /", "rm -rf /", true},
		{"leading whitespace", "rm -rf /", "   rm -rf /", true},
		{"trailing whitespace", "rm -rf /", "rm -rf /   ", true},
		{"leading dot slash in pattern", "./rm -rf /", "rm -rf /", true},
		{"leading dot slash in command", "rm -rf /", "./rm -rf /", true},
		{"prefix uppercase", "rm -rf *", "RM -RF C:\\Windows", true},
		{"prefix windows path", "rm -rf c:/windows*", `rm -rf C:\Windows\System32`, true},
		{"prefix repeated spaces", "rm    -rf *", "rm -rf /tmp/x", true},
		{"prefix case insensitive", "go *", "GO TEST ./...", true},
		{"prefix no false positive", "go *", "gofmt .", false},
		{"exact does not overmatch suffix", "rm -rf", "rm -rfx", false},
		{"prefix does not overmatch suffix", "rm -rf *", "rm -rfx", false},
		{"exact does not match chain", "go test ./...", "go test ./...; rm -rf /", false},
		{"prefix still catches chain", "go test *", "go test ./...; rm -rf /", true},
		{"env var not expanded", "rm -rf /home/user", "rm -rf $HOME", false},
		{"windows env var not expanded", "rm -rf C:/Users/me", "rm -rf %USERPROFILE%", false},
		{"env var literal case", "rm -rf %userprofile%", "rm -rf %USERPROFILE%", true},
		{"dollar env literal case", "rm -rf $env:Target", "rm -rf $ENV:TARGET", true},
		{"quoted slash", "rm -rf /", `rm -rf "/"`, true},
		{"quoted root uppercase", "rm -rf /", `RM -RF "/"`, true},
		{"empty pattern", "", "rm -rf /", false},
		{"blank pattern", "   ", "rm -rf /", false},
		{"empty command", "rm -rf /", "", false},
		{"blank command", "rm -rf /", "   ", false},
		{"unrelated command", "rm -rf /", "ls -la", false},
		{"unrelated prefix", "rm *", "echo rm", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := MatchCommand(tc.pattern, tc.cmd); got != tc.want {
				t.Fatalf("MatchCommand(%q, %q) = %v, want %v", tc.pattern, tc.cmd, got, tc.want)
			}
		})
	}
}

func TestMatchAllowCommandNormalization(t *testing.T) {
	cases := []struct {
		name, pattern, cmd string
		want               bool
	}{
		{"prefix case", "go test *", "GO TEST ./...", true},
		{"prefix repeated spaces", "go test *", "go   test ./...", true},
		{"prefix leading dot slash", "go test *", "./go test ./...", true},
		{"exact quote normalization", `go test "a b"`, "go test 'a b'", true},
		{"exact windows separators", "cat c:/windows/win.ini", `cat C:\Windows\Win.ini`, true},
		{"semicolon rejects prefix", "go test *", "go test ./...; rm -rf /", false},
		{"ampersand rejects prefix", "go test *", "go test ./... && rm -rf /", false},
		{"pipe rejects prefix", "go test *", "go test ./... | tee x", false},
		{"backtick rejects prefix", "go test *", "go test ./... `whoami`", false},
		{"subshell rejects prefix", "go test *", "go test ./... $(whoami)", false},
		{"redirect out rejects prefix", "go test *", "go test ./... > x", false},
		{"redirect in rejects prefix", "go test *", "go test ./... < x", false},
		{"newline rejects prefix", "go test *", "go test ./...\nrm -rf /", false},
		{"background rejects prefix", "go test *", "go test ./... & rm", false},
		{"uppercase chained rejects", "go test *", "go test ./...; RM -RF /", false},
		{"prefix still no match", "go test *", "go test", false},
		{"unrelated", "go test *", "gofmt .", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := MatchAllowCommand(tc.pattern, tc.cmd); got != tc.want {
				t.Fatalf("MatchAllowCommand(%q, %q) = %v, want %v", tc.pattern, tc.cmd, got, tc.want)
			}
		})
	}
}

func TestDenyCommandNormalizedSegments(t *testing.T) {
	p := ParsePolicy(Auto{}, []byte("deny_cmd = rm -rf /\n"))
	for _, cmd := range []string{
		"echo hi; RM -RF /",
		"echo hi && rm   -rf /",
		"echo hi|rm\t-rf /",
		"echo hi\nRM -RF /",
		`echo hi; "rm -rf /"`,
		"./rm -rf /; echo hi",
	} {
		if !p.DeniedCall("bash", cmdArgs(cmd)) {
			t.Fatalf("normalized deny missed a chained segment: %q", cmd)
		}
	}
	if p.DeniedCall("bash", cmdArgs("echo hi; rm -rfx")) {
		t.Fatal("normalized deny overmatched an unrelated command")
	}
	if p.DeniedCall("bash", cmdArgs("echo hi; rm -rf /tmp/x")) {
		t.Fatal("exact deny overmatched a longer path")
	}
}

func TestDenyCommandWindowsPathNormalization(t *testing.T) {
	p := ParsePolicy(Auto{}, []byte("deny_cmd = rm -rf c:/windows\n"))
	if !p.DeniedCall("bash", cmdArgs(`RM -RF "C:\Windows"`)) {
		t.Fatal("case/quotes/backslashes bypassed a deny_cmd")
	}
	if p.DeniedCall("bash", cmdArgs(`rm -rf C:\Windows\System32`)) {
		t.Fatal("exact deny overmatched a nested path")
	}
}

func TestParsePolicyCommands(t *testing.T) {
	data := []byte("allow_cmd = go test ./..., git status\n# comment\ndeny_cmd = rm -rf *\n")
	p := ParsePolicy(Deny{}, data)
	if len(p.allowCMDs) != 2 || p.allowCMDs[0] != "go test ./..." || p.allowCMDs[1] != "git status" {
		t.Fatalf("allowCMDs = %v", p.allowCMDs)
	}
	if len(p.denyCMDs) != 1 || p.denyCMDs[0] != "rm -rf *" {
		t.Fatalf("denyCMDs = %v", p.denyCMDs)
	}
}

func TestApproveCommandAllow(t *testing.T) {
	p := ParsePolicy(Deny{}, []byte("allow_cmd = go test *\n"))
	if ok, err := p.Approve(context.Background(), "bash", cmdArgs("go test ./...")); err != nil || !ok {
		t.Fatalf("allowed command = %v, %v", ok, err)
	}
	if ok, _ := p.Approve(context.Background(), "bash", cmdArgs("go vet ./...")); ok {
		t.Fatal("non-matching command was allowed")
	}
}

func TestDenyCommandWins(t *testing.T) {
	p := ParsePolicy(Auto{}, []byte("allow = bash\ndeny_cmd = rm *\n"))
	if ok, _ := p.Approve(context.Background(), "bash", cmdArgs("rm -rf /tmp/x")); ok {
		t.Fatal("denied command was approved")
	}
	if !p.DeniedCall("bash", cmdArgs("rm -rf /tmp/x")) {
		t.Fatal("DeniedCall should flag a denied command")
	}
	if ok, _ := p.Approve(context.Background(), "bash", cmdArgs("ls")); !ok {
		t.Fatal("unlisted command should fall through to allow/auto")
	}
}

func TestAllowCommandPrefixRejectsChaining(t *testing.T) {
	p := ParsePolicy(Deny{}, []byte("allow_cmd = go test *\n"))
	if ok, _ := p.Approve(context.Background(), "bash", cmdArgs("go test ./...")); !ok {
		t.Fatal("plain matching command should be allowed")
	}
	for _, cmd := range []string{
		"go test ./...; rm -rf /",
		"go test ./... && rm -rf /",
		"go test ./... | tee /etc/passwd",
		"go test ./... `whoami`",
		"go test ./... $(rm -rf /)",
		"go test ./... > /etc/passwd",
	} {
		if ok, _ := p.Approve(context.Background(), "bash", cmdArgs(cmd)); ok {
			t.Fatalf("chained command auto-approved by prefix allow: %q", cmd)
		}
	}
}

func TestDenyCommandPrefixStillCatchesChaining(t *testing.T) {
	p := ParsePolicy(Auto{}, []byte("deny_cmd = rm *\n"))
	if !p.DeniedCall("bash", cmdArgs("rm -rf /; echo done")) {
		t.Fatal("prefix deny must still catch a chained command")
	}
}

func TestDenyCommandCatchesChainedSegment(t *testing.T) {
	p := ParsePolicy(Auto{}, []byte("deny_cmd = rm *\n"))
	for _, cmd := range []string{
		"echo hi; rm -rf /",
		"echo hi && rm -rf /",
		"true | rm -rf /",
		"echo ok || rm -rf /",
		"echo $(rm -rf /)",
		"echo `rm -rf /`",
		"cd /tmp\nrm -rf /",
	} {
		if !p.DeniedCall("bash", cmdArgs(cmd)) {
			t.Fatalf("deny_cmd missed a denied command after a separator: %q", cmd)
		}
		if ok, _ := p.Approve(context.Background(), "bash", cmdArgs(cmd)); ok {
			t.Fatalf("chained denied command was approved: %q", cmd)
		}
	}
	if p.DeniedCall("bash", cmdArgs("echo hi; ls -la")) {
		t.Fatal("benign chained command was denied")
	}
}

func TestDenyCommandExactCatchesChainedSegment(t *testing.T) {
	p := ParsePolicy(Auto{}, []byte("deny_cmd = rm -rf /\n"))
	if !p.DeniedCall("bash", cmdArgs("echo hi; rm -rf /")) {
		t.Fatal("exact deny_cmd did not catch a chained segment")
	}
}

func TestMatchAllowCommand(t *testing.T) {
	cases := []struct {
		pattern, cmd string
		want         bool
	}{
		{"go test *", "go test ./...", true},
		{"go test *", "go test ./... && rm -rf /", false},
		{"go test ./...", "go test ./...", true},
		{"go test ./...", "go test ./...; rm", false}, // exact cannot match a longer string anyway
	}
	for _, tc := range cases {
		if got := MatchAllowCommand(tc.pattern, tc.cmd); got != tc.want {
			t.Fatalf("MatchAllowCommand(%q,%q) = %v, want %v", tc.pattern, tc.cmd, got, tc.want)
		}
	}
}

func TestLoadPolicyCommandsEnv(t *testing.T) {
	t.Setenv("CREATECODE_ALLOW_CMDS", "go test ./...")
	t.Setenv("CREATECODE_DENY_CMDS", "rm -rf *")
	p := LoadPolicy(Deny{}, filepath.Join(t.TempDir(), "root"))
	if ok, _ := p.Approve(context.Background(), "bash", cmdArgs("go test ./...")); !ok {
		t.Fatal("env allow_cmd not applied")
	}
	if p.DeniedCall("bash", cmdArgs("rm -rf /")) != true {
		t.Fatal("env deny_cmd not applied")
	}
	if len(p.DenyCommands()) != 1 {
		t.Fatalf("DenyCommands = %v", p.DenyCommands())
	}
}
