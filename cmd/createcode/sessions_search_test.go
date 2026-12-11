package main

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nemuio-o/createcode/internal/provider"
	"github.com/nemuio-o/createcode/internal/session"
)

func TestSessionsSearchCmd(t *testing.T) {
	db := filepath.Join(t.TempDir(), "cc.db")
	t.Setenv("CREATECODE_DB", db)
	st, err := session.Open(db)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	id, err := st.CreateSession(ctx, "needle title", "/repo", "m")
	if err != nil {
		t.Fatal(err)
	}
	if err := st.AppendMessages(ctx, id, []provider.Message{{Role: provider.RoleUser, Content: "body needle"}}); err != nil {
		t.Fatal(err)
	}
	hidden, err := st.CreateSession(ctx, "hidden", "/repo", "m")
	if err != nil {
		t.Fatal(err)
	}
	if err := st.AppendMessages(ctx, hidden, []provider.Message{{Role: provider.RoleUser, Content: "hidden needle"}}); err != nil {
		t.Fatal(err)
	}
	if err := st.SetArchived(ctx, hidden, true); err != nil {
		t.Fatal(err)
	}
	st.Close()

	out := captureStdout(t, func() {
		if err := sessionsCmd([]string{"search", "needle", "--json"}); err != nil {
			t.Fatalf("sessions search: %v", err)
		}
	})
	var hits []session.SessionSearchHit
	if err := json.Unmarshal([]byte(out), &hits); err != nil {
		t.Fatalf("json out %q: %v", out, err)
	}
	if len(hits) != 1 || hits[0].SessionID != id || hits[0].Role != "user" {
		t.Fatalf("hits = %+v", hits)
	}

	out = captureStdout(t, func() {
		if err := sessionsCmd([]string{"search", "needle", "--all", "--limit=5"}); err != nil {
			t.Fatalf("sessions search all: %v", err)
		}
	})
	if !strings.Contains(out, id) || !strings.Contains(out, hidden) {
		t.Fatalf("all out = %q", out)
	}
	if err := sessionsCmd([]string{"search"}); err == nil {
		t.Fatal("empty query should fail")
	}
	if err := sessionsCmd([]string{"search", "q", "--limit", "0"}); err == nil {
		t.Fatal("invalid limit should fail")
	}
	if err := sessionsCmd([]string{"bogus"}); err == nil {
		t.Fatal("unknown subcommand should fail")
	}
}
