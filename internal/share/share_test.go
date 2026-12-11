package share

import (
	"context"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nemuio-o/createcode/internal/provider"
	"github.com/nemuio-o/createcode/internal/session"
)

func newFixture(t *testing.T) (*session.Store, string) {
	t.Helper()
	st, err := session.Open(filepath.Join(t.TempDir(), "share.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	ctx := context.Background()
	id, err := st.CreateSession(ctx, "Fix password=supersecret99", t.TempDir(), "test-model")
	if err != nil {
		t.Fatal(err)
	}
	msgs := []provider.Message{
		{Role: provider.RoleUser, Content: "my API_KEY=supersecretvalue and sk-abcdefghijklmnopqrstuvwxyz"},
		{Role: provider.RoleAssistant, Content: "running a tool", ToolCalls: []provider.ToolCall{{
			ID: "call_1", Type: "function",
			Function: provider.FunctionCall{Name: "bash", Arguments: `{"command":"TOKEN=abcdef123456"}`},
		}}},
		{Role: provider.Role("tool"), Name: "bash", Content: "Authorization: Bearer zzzzzzzz"},
	}
	if err := st.AppendMessages(ctx, id, msgs); err != nil {
		t.Fatal(err)
	}
	return st, id
}

func TestCreateAndGet(t *testing.T) {
	st, sessionID := newFixture(t)
	dir := t.TempDir()
	shares := NewStore(dir)

	snap, err := shares.Create(context.Background(), st, sessionID, 0)
	if err != nil {
		t.Fatal(err)
	}
	if !ValidToken(snap.Token) || len(snap.Token) != tokenLen {
		t.Fatalf("token %q is not a 32-byte base32 value", snap.Token)
	}
	if snap.ExpiresAt <= snap.CreatedAt {
		t.Fatalf("expiry %d is not after creation %d", snap.ExpiresAt, snap.CreatedAt)
	}
	if len(snap.Messages) != 3 {
		t.Fatalf("messages = %d, want 3", len(snap.Messages))
	}
	if snap.Messages[0].Role != "user" || !strings.Contains(snap.Messages[0].Text, redacted) {
		t.Fatalf("user message not masked: %+v", snap.Messages[0])
	}
	if strings.Contains(snap.Messages[0].Text, "supersecretvalue") || strings.Contains(snap.Messages[0].Text, "sk-abcdefghijklmnopqrstuvwxyz") {
		t.Fatalf("user message leaked a secret: %q", snap.Messages[0].Text)
	}
	if len(snap.Messages[1].Tools) != 1 || snap.Messages[1].Tools[0] != "bash" {
		t.Fatalf("tool names = %+v", snap.Messages[1].Tools)
	}

	raw, err := os.ReadFile(filepath.Join(dir, snap.Token+".json"))
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{"supersecretvalue", "abcdef123456", "zzzzzzzz", "sk-abcdefghijklmnopqrstuvwxyz"} {
		if strings.Contains(string(raw), secret) {
			t.Fatalf("snapshot file leaked %q: %s", secret, raw)
		}
	}
	if strings.Contains(string(raw), `"arguments"`) {
		t.Fatalf("snapshot stored tool arguments: %s", raw)
	}

	got, err := shares.Get(context.Background(), snap.Token)
	if err != nil {
		t.Fatal(err)
	}
	if got.SessionID != sessionID || got.Title != "Fix password="+redacted {
		t.Fatalf("snapshot = %+v", got)
	}

	md := got.Markdown()
	for _, want := range []string{"# Fix password=" + redacted, "## Conversation", "### user", "### assistant", "_Tools: bash_"} {
		if !strings.Contains(md, want) {
			t.Fatalf("markdown missing %q:\n%s", want, md)
		}
	}
}

func TestExpiredShareIsPruned(t *testing.T) {
	st, sessionID := newFixture(t)
	dir := t.TempDir()
	shares := NewStore(dir)
	snap, err := shares.Create(context.Background(), st, sessionID, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(dir, snap.Token+".json")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var stored Snapshot
	if err := json.Unmarshal(raw, &stored); err != nil {
		t.Fatal(err)
	}
	stored.ExpiresAt = time.Now().Add(-time.Second).UnixMilli()
	raw, err = json.Marshal(&stored)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, raw, 0o600); err != nil {
		t.Fatal(err)
	}

	if _, err := shares.Get(context.Background(), snap.Token); !errors.Is(err, ErrExpired) {
		t.Fatalf("Get(expired) = %v, want ErrExpired", err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("expired file still exists: %v", err)
	}
	list, err := shares.List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 0 {
		t.Fatalf("list = %+v, want empty", list)
	}
}

func TestRevokeAndInvalidToken(t *testing.T) {
	st, sessionID := newFixture(t)
	shares := NewStore(t.TempDir())
	snap, err := shares.Create(context.Background(), st, sessionID, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	if err := shares.Revoke(snap.Token); err != nil {
		t.Fatal(err)
	}
	if _, err := shares.Get(context.Background(), snap.Token); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Get(revoked) = %v, want ErrNotFound", err)
	}
	if err := shares.Revoke(snap.Token); !errors.Is(err, ErrNotFound) {
		t.Fatalf("Revoke(revoked) = %v, want ErrNotFound", err)
	}
	if _, err := shares.Get(context.Background(), "not-a-token"); !errors.Is(err, ErrInvalidToken) {
		t.Fatalf("Get(invalid) = %v, want ErrInvalidToken", err)
	}
	if err := shares.Revoke("not-a-token"); !errors.Is(err, ErrInvalidToken) {
		t.Fatalf("Revoke(invalid) = %v, want ErrInvalidToken", err)
	}
}

func TestList(t *testing.T) {
	st, sessionID := newFixture(t)
	shares := NewStore(t.TempDir())
	first, err := shares.Create(context.Background(), st, sessionID, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	second, err := shares.Create(context.Background(), st, sessionID, time.Hour)
	if err != nil {
		t.Fatal(err)
	}
	list, err := shares.List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 2 {
		t.Fatalf("list = %+v, want 2", list)
	}
	if err := shares.Revoke(first.Token); err != nil {
		t.Fatal(err)
	}
	list, err = shares.List(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != 1 || list[0].Token != second.Token {
		t.Fatalf("list after revoke = %+v", list)
	}
}

func TestMaskText(t *testing.T) {
	cases := []string{
		"API_KEY=supersecretvalue",
		"MY-KEY: abcdef",
		"TOKEN=abcdef",
		"PASSWORD=hunter2secret",
		"client_secret: abcdef",
		"Authorization: Bearer zzzzzzzz",
		`{"api_key":"abcdef","name":"ok"}`,
		"key is sk-abcdefghijklmnopqrstuvwxyz",
	}
	for _, in := range cases {
		got := MaskText(in)
		for _, leaked := range []string{"supersecretvalue", "abcdef", "hunter2secret", "zzzzzzzz", "sk-abcdefghijklmnopqrstuvwxyz"} {
			if strings.Contains(got, leaked) {
				t.Fatalf("MaskText(%q) leaked %q: %q", in, leaked, got)
			}
		}
		if !strings.Contains(got, redacted) {
			t.Fatalf("MaskText(%q) = %q, want %s", in, got, redacted)
		}
	}
}

func TestParseAndNormalizeTTL(t *testing.T) {
	cases := map[string]time.Duration{
		"7d":   7 * 24 * time.Hour,
		"168h": 7 * 24 * time.Hour,
		"30m":  30 * time.Minute,
	}
	for raw, want := range cases {
		got, err := ParseTTL(raw)
		if err != nil || got != want {
			t.Fatalf("ParseTTL(%q) = %v, %v; want %v", raw, got, err, want)
		}
	}
	if _, err := ParseTTL("soon"); !errors.Is(err, ErrInvalidTTL) {
		t.Fatalf("ParseTTL(soon) = %v, want ErrInvalidTTL", err)
	}
	if got, err := NormalizeTTL(0); err != nil || got != DefaultTTL {
		t.Fatalf("NormalizeTTL(0) = %v, %v", got, err)
	}
	if _, err := NormalizeTTL(31 * 24 * time.Hour); !errors.Is(err, ErrTTLTooLong) {
		t.Fatalf("NormalizeTTL(31d) = %v, want ErrTTLTooLong", err)
	}
	if _, err := NormalizeTTL(-time.Hour); !errors.Is(err, ErrInvalidTTL) {
		t.Fatalf("NormalizeTTL(-1h) = %v, want ErrInvalidTTL", err)
	}
}
