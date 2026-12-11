package main

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nemuio-o/createcode/internal/session"
	usagepkg "github.com/nemuio-o/createcode/internal/usage"
)

func TestParseUsageArgs(t *testing.T) {
	now := time.Unix(1_700_000_000, 0)
	opts, jsonOut, err := parseUsageArgs([]string{"--session", "ses_1", "--since", "7d", "--json"}, now)
	if err != nil {
		t.Fatal(err)
	}
	if !jsonOut || opts.SessionID != "ses_1" || opts.Since != now.Add(-7*24*time.Hour).UnixMilli() {
		t.Fatalf("opts = %+v json=%v", opts, jsonOut)
	}
	opts, _, err = parseUsageArgs([]string{"ses_legacy"}, now)
	if err != nil || opts.SessionID != "ses_legacy" {
		t.Fatalf("legacy opts = %+v err=%v", opts, err)
	}
	for _, args := range [][]string{
		{"--session"},
		{"--session="},
		{"--since", "nope"},
		{"--nope"},
		{"one", "two"},
	} {
		if _, _, err := parseUsageArgs(args, now); err == nil {
			t.Fatalf("parseUsageArgs(%v) = nil error", args)
		}
	}
}

func TestUsageCmdJSONIncludesCostAndUnknown(t *testing.T) {
	home := isolateHomeDir(t)
	pricingPath := filepath.Join(home, ".createcode", "pricing.json")
	writeServeFile(t, pricingPath, `{"provider/model":{"input":0.15,"output":0.60}}`)
	t.Setenv("CREATECODE_PRICING", pricingPath)
	dbPath := filepath.Join(t.TempDir(), "usage.db")
	t.Setenv("CREATECODE_DB", dbPath)

	st, err := session.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	id, err := st.CreateSession(ctx, "costed", "/x", "provider/model")
	if err != nil {
		t.Fatal(err)
	}
	if err := st.AddUsage(ctx, id, 1_000_000, 500_000); err != nil {
		t.Fatal(err)
	}
	if err := st.AddUsageUnknown(ctx, id); err != nil {
		t.Fatal(err)
	}
	st.Close()

	out := captureStdout(t, func() {
		if err := usageCmd([]string{"--session", id, "--json"}); err != nil {
			t.Fatalf("usageCmd: %v", err)
		}
	})
	var report usagepkg.Report
	if err := json.Unmarshal([]byte(out), &report); err != nil {
		t.Fatalf("JSON output = %q: %v", out, err)
	}
	if report.SessionID != id || report.InputTokens != 1_000_000 || report.OutputTokens != 500_000 {
		t.Fatalf("report = %+v", report)
	}
	if report.Unknown != 1 {
		t.Fatalf("unknown = %d, want 1", report.Unknown)
	}
	if report.Cost == nil || *report.Cost < 0.45-1e-9 || *report.Cost > 0.45+1e-9 {
		t.Fatalf("cost = %v, want 0.45", report.Cost)
	}
	if !strings.Contains(report.PricingSource, "pricing.json") {
		t.Fatalf("pricing source = %q", report.PricingSource)
	}
	if len(report.UnknownPricing) != 0 {
		t.Fatalf("unknown pricing = %v", report.UnknownPricing)
	}
}

func TestUsageCmdSinceAndBrokenPricing(t *testing.T) {
	home := isolateHomeDir(t)
	pricingPath := filepath.Join(home, ".createcode", "pricing.json")
	writeServeFile(t, pricingPath, `{"provider/model":`)
	t.Setenv("CREATECODE_PRICING", pricingPath)
	dbPath := filepath.Join(t.TempDir(), "usage.db")
	t.Setenv("CREATECODE_DB", dbPath)

	st, err := session.Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	old, err := st.CreateSession(ctx, "old", "/x", "provider/model")
	if err != nil {
		t.Fatal(err)
	}
	recent, err := st.CreateSession(ctx, "recent", "/y", "provider/model")
	if err != nil {
		t.Fatal(err)
	}
	if err := st.AddUsage(ctx, old, 100, 50); err != nil {
		t.Fatal(err)
	}
	if err := st.AddUsage(ctx, recent, 1, 2); err != nil {
		t.Fatal(err)
	}
	if err := st.AddUsageUnknown(ctx, recent); err != nil {
		t.Fatal(err)
	}
	if _, err := st.DB().Exec(`UPDATE sessions SET updated_at=? WHERE id=?`, time.Now().Add(-10*24*time.Hour).UnixMilli(), old); err != nil {
		t.Fatal(err)
	}
	st.Close()

	out := captureStdout(t, func() {
		if err := usageCmd([]string{"--json", "--since", "7d"}); err != nil {
			t.Fatalf("usageCmd: %v", err)
		}
	})
	var report usagepkg.Report
	if err := json.Unmarshal([]byte(out), &report); err != nil {
		t.Fatalf("JSON output = %q: %v", out, err)
	}
	if report.InputTokens != 1 || report.OutputTokens != 2 || report.Unknown != 1 {
		t.Fatalf("report = %+v, want only the recent session", report)
	}
	if report.Cost != nil {
		t.Fatalf("cost = %v, want null for a broken pricing file", *report.Cost)
	}
	if report.PricingError == "" {
		t.Fatal("pricing_error is empty")
	}
	if len(report.UnknownPricing) != 1 || report.UnknownPricing[0] != "provider/model" {
		t.Fatalf("unknown pricing = %v", report.UnknownPricing)
	}
}
