package main

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nemuio-o/createcode/internal/provider"
	"github.com/nemuio-o/createcode/internal/session"
)

func TestParseSearchArgs(t *testing.T) {
	now := time.Date(2026, 10, 12, 12, 0, 0, 0, time.UTC)

	q, opts, jsonOut, err := parseSearchArgs([]string{"hello", "world"}, now)
	if err != nil || q != "hello world" || jsonOut {
		t.Fatalf("plain: q=%q opts=%+v json=%v err=%v", q, opts, jsonOut, err)
	}
	if opts.SessionID != "" || opts.Role != "" || opts.Since != 0 || opts.Limit != 0 {
		t.Fatalf("plain opts = %+v", opts)
	}

	q, opts, jsonOut, err = parseSearchArgs([]string{"--session", "ses_1", "--role", "user", "--limit", "5", "--json", "q"}, now)
	if err != nil || q != "q" || !jsonOut {
		t.Fatalf("flags: q=%q opts=%+v json=%v err=%v", q, opts, jsonOut, err)
	}
	if opts.SessionID != "ses_1" || opts.Role != "user" || opts.Limit != 5 {
		t.Fatalf("flags opts = %+v", opts)
	}

	_, opts, _, err = parseSearchArgs([]string{"q", "--since", "7d"}, now)
	if err != nil {
		t.Fatalf("since 7d: %v", err)
	}
	want := now.Add(-7 * 24 * time.Hour).UnixMilli()
	if opts.Since != want {
		t.Fatalf("since 7d = %d, want %d", opts.Since, want)
	}

	_, opts, _, err = parseSearchArgs([]string{"q", "--since", "2020-01-01"}, now)
	if err != nil {
		t.Fatalf("since date: %v", err)
	}
	d, _ := time.Parse("2006-01-02", "2020-01-01")
	if opts.Since != d.UnixMilli() {
		t.Fatalf("since date = %d, want %d", opts.Since, d.UnixMilli())
	}

	if _, _, _, err := parseSearchArgs([]string{"q", "--nope"}, now); err == nil {
		t.Fatal("expected error for unknown flag")
	}
	if _, _, _, err := parseSearchArgs([]string{"q", "--limit", "0"}, now); err == nil {
		t.Fatal("expected error for --limit 0")
	}
	if _, _, _, err := parseSearchArgs([]string{"q", "--session"}, now); err == nil {
		t.Fatal("expected error for missing --session value")
	}
	if _, _, _, err := parseSearchArgs([]string{"--json"}, now); err == nil {
		t.Fatal("expected error for empty query")
	}
	if _, _, _, err := parseSearchArgs([]string{"q", "--session="}, now); err == nil {
		t.Fatal("expected error for empty --session=")
	}
	if _, _, _, err := parseSearchArgs([]string{"q", "--role="}, now); err == nil {
		t.Fatal("expected error for empty --role=")
	}
	_, opts, _, err = parseSearchArgs([]string{"q", "--since=90m"}, now)
	if err != nil || opts.Since != now.Add(-90*time.Minute).UnixMilli() {
		t.Fatalf("since=90m = %d, err=%v", opts.Since, err)
	}
	for _, bad := range []string{"d", "-1d", "nope"} {
		if _, _, _, err := parseSearchArgs([]string{"q", "--since", bad}, now); err == nil {
			t.Fatalf("expected error for --since %q", bad)
		}
	}
}

func TestSearchCmdFiltered(t *testing.T) {
	db := filepath.Join(t.TempDir(), "cc.db")
	t.Setenv("CREATECODE_DB", db)

	st, err := session.Open(db)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	a, err := st.CreateSession(ctx, "a", "/", "m")
	if err != nil {
		t.Fatal(err)
	}
	b, err := st.CreateSession(ctx, "b", "/", "m")
	if err != nil {
		t.Fatal(err)
	}
	if err := st.AppendMessages(ctx, a, []provider.Message{
		{Role: provider.RoleUser, Content: "needle one"},
		{Role: provider.RoleAssistant, Content: "needle two"},
	}); err != nil {
		t.Fatal(err)
	}
	if err := st.AppendMessages(ctx, b, []provider.Message{
		{Role: provider.RoleUser, Content: "needle three"},
	}); err != nil {
		t.Fatal(err)
	}
	st.Close()

	out := captureStdout(t, func() {
		if err := searchCmd([]string{"needle", "--session", b}); err != nil {
			t.Fatalf("searchCmd: %v", err)
		}
	})
	if !strings.Contains(out, b) || strings.Contains(out, a) {
		t.Fatalf("session filter out = %q", out)
	}

	out = captureStdout(t, func() {
		if err := searchCmd([]string{"needle", "--role", "assistant"}); err != nil {
			t.Fatalf("searchCmd: %v", err)
		}
	})
	if strings.Count(out, "\n") != 1 || !strings.Contains(out, "assistant") {
		t.Fatalf("role filter out = %q", out)
	}

	out = captureStdout(t, func() {
		if err := searchCmd([]string{"needle", "--json"}); err != nil {
			t.Fatalf("searchCmd: %v", err)
		}
	})
	if !strings.Contains(out, `"session_id"`) || !strings.Contains(out, `"snippet"`) {
		t.Fatalf("json out = %q", out)
	}

	out = captureStdout(t, func() {
		if err := searchCmd([]string{"needle", "--limit", "1"}); err != nil {
			t.Fatalf("searchCmd: %v", err)
		}
	})
	if strings.Count(out, "\n") != 1 {
		t.Fatalf("limit out = %q", out)
	}

	out = captureStdout(t, func() {
		if err := searchCmd([]string{"needle", "--since", "2999-01-01"}); err != nil {
			t.Fatalf("searchCmd: %v", err)
		}
	})
	if strings.TrimSpace(out) != "" {
		t.Fatalf("future since out = %q, want empty", out)
	}

	out = captureStdout(t, func() {
		if err := searchCmd([]string{"needle", "--since=2000-01-01"}); err != nil {
			t.Fatalf("searchCmd: %v", err)
		}
	})
	if strings.Count(out, "\n") != 3 {
		t.Fatalf("past since out = %q, want 3 lines", out)
	}
}
