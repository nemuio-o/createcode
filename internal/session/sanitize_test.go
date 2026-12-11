package session

import (
	"strings"
	"testing"

	"github.com/nemuio-o/createcode/internal/provider"
)

func TestRedactKnownTokens(t *testing.T) {
	text := "keys: sk-abcdefghijklmnopqrstuvwxyz AKIAABCDEFGHIJKLMNOP ghp_abcdefghijklmnopqrstuvwxyz0123456789"
	got := Redact(text)
	for _, tok := range []string{"sk-abcdefghijklmnopqrstuvwxyz", "AKIAABCDEFGHIJKLMNOP", "ghp_abcdefghijklmnopqrstuvwxyz0123456789"} {
		if strings.Contains(got, tok) {
			t.Fatalf("token %q not redacted: %s", tok, got)
		}
	}
	if strings.Count(got, redacted) != 3 {
		t.Fatalf("redactions = %d, want 3: %s", strings.Count(got, redacted), got)
	}
}

func TestRedactAssignments(t *testing.T) {
	cases := []struct {
		in, want string
	}{
		{"password=hunter2secret", "password=" + redacted},
		{"API_KEY: \"abcdef123456\"", "API_KEY: \"" + redacted + "\""},
		{"client_secret = abcdef123456", "client_secret = " + redacted},
	}
	for _, tc := range cases {
		if got := Redact(tc.in); got != tc.want {
			t.Fatalf("Redact(%q) = %q, want %q", tc.in, got, tc.want)
		}
	}
}

func TestRedactLeavesNonSecrets(t *testing.T) {
	cases := []string{"token=100", "token_count=abcdef", "the password is hidden", "normal text"}
	for _, in := range cases {
		if got := Redact(in); got != in {
			t.Fatalf("Redact(%q) = %q, want unchanged", in, got)
		}
	}
}

func TestRedactBearer(t *testing.T) {
	got := Redact("Authorization: Bearer eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9")
	if strings.Contains(got, "eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9") || !strings.Contains(got, "Bearer "+redacted) {
		t.Fatalf("bearer not redacted: %s", got)
	}
}

func TestSanitizeExport(t *testing.T) {
	exp := &Export{
		Session: Session{ID: "ses_1", Title: "fix password=supersecret99", CWD: `C:\secret\project`},
		Messages: []provider.Message{
			{Role: provider.RoleUser, Content: "my key is sk-abcdefghijklmnopqrstuvwxyz"},
			{Role: provider.RoleAssistant, ToolCalls: []provider.ToolCall{{Function: provider.FunctionCall{Name: "bash", Arguments: `{"command":"export TOKEN=abcdef123456"}`}}}},
		},
	}
	out := SanitizeExport(exp)
	if out.Session.CWD != "" {
		t.Fatalf("CWD not cleared: %q", out.Session.CWD)
	}
	if strings.Contains(out.Session.Title, "supersecret99") {
		t.Fatalf("title not redacted: %q", out.Session.Title)
	}
	if strings.Contains(out.Messages[0].Content, "sk-abcdefghijklmnopqrstuvwxyz") {
		t.Fatalf("message not redacted: %q", out.Messages[0].Content)
	}
	if strings.Contains(out.Messages[1].ToolCalls[0].Function.Arguments, "abcdef123456") {
		t.Fatalf("tool args not redacted: %q", out.Messages[1].ToolCalls[0].Function.Arguments)
	}
	// The original must be untouched.
	if exp.Session.CWD == "" || !strings.Contains(exp.Session.Title, "supersecret99") {
		t.Fatal("original export was mutated")
	}
}

func TestSanitizeExportNil(t *testing.T) {
	if got := SanitizeExport(nil); got != nil {
		t.Fatalf("SanitizeExport(nil) = %v", got)
	}
}
