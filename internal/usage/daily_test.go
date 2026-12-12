package usage

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nemuio-o/createcode/internal/session"
)

func openUsageStore(t *testing.T) *session.Store {
	t.Helper()
	st, err := session.Open(filepath.Join(t.TempDir(), "usage.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	return st
}

func writePricing(t *testing.T, doc string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "pricing.json")
	if err := os.WriteFile(path, []byte(doc), 0o644); err != nil {
		t.Fatal(err)
	}
	return path
}

func insertDaily(t *testing.T, st *session.Store, day, sessionID, model string, in, out, unknown int) {
	t.Helper()
	if _, err := st.DB().Exec(
		`INSERT INTO usage_daily(day,session_id,model,input_tokens,output_tokens,unknown) VALUES(?,?,?,?,?,?)`,
		day, sessionID, model, in, out, unknown); err != nil {
		t.Fatal(err)
	}
}

func TestCollectDailyFillsGapsAndStopsAtRecordingSince(t *testing.T) {
	st := openUsageStore(t)
	t.Setenv("CREATECODE_PRICING", writePricing(t, `{"provider/known":{"input":1,"output":2}}`))
	ctx := context.Background()
	id, err := st.CreateSession(ctx, "daily", "/x", "provider/known")
	if err != nil {
		t.Fatal(err)
	}
	insertDaily(t, st, "2026-12-05", id, "provider/known", 1_000_000, 0, 0)
	insertDaily(t, st, "2026-12-07", id, "provider/known", 0, 500_000, 0)
	now := time.Date(2026, 12, 9, 12, 0, 0, 0, time.Local)

	report, err := CollectDaily(ctx, st, Options{}, 7, now)
	if err != nil {
		t.Fatal(err)
	}
	if report.Bucket != "day" {
		t.Fatalf("bucket = %q", report.Bucket)
	}
	if report.RecordingSince != "2026-12-05" {
		t.Fatalf("recording_since = %q", report.RecordingSince)
	}
	if len(report.Days) != 5 {
		t.Fatalf("days = %+v, want 5 from 2026-12-05 through 2026-12-09", report.Days)
	}
	if report.Days[0].Day != "2026-12-05" || report.Days[0].InputTokens != 1_000_000 {
		t.Fatalf("first day = %+v", report.Days[0])
	}
	if report.Days[0].Cost == nil || *report.Days[0].Cost < 1-1e-9 || *report.Days[0].Cost > 1+1e-9 {
		t.Fatalf("first day cost = %v, want 1", report.Days[0].Cost)
	}
	if report.Days[1].Day != "2026-12-06" || report.Days[1].InputTokens != 0 || report.Days[1].OutputTokens != 0 {
		t.Fatalf("gap day = %+v, want zero usage", report.Days[1])
	}
	if report.Days[1].Cost == nil || *report.Days[1].Cost != 0 {
		t.Fatalf("gap day cost = %v, want 0", report.Days[1].Cost)
	}
	if report.Days[2].Day != "2026-12-07" || report.Days[2].OutputTokens != 500_000 {
		t.Fatalf("third day = %+v", report.Days[2])
	}
	if report.Days[2].Cost == nil || *report.Days[2].Cost < 1-1e-9 || *report.Days[2].Cost > 1+1e-9 {
		t.Fatalf("third day cost = %v, want 1", report.Days[2].Cost)
	}
	if report.Days[4].Day != "2026-12-09" {
		t.Fatalf("last day = %+v, want today", report.Days[4])
	}
	if !strings.Contains(report.Days[0].PricingSource, "pricing.json") {
		t.Fatalf("pricing_source = %q", report.Days[0].PricingSource)
	}

	long, err := CollectDaily(ctx, st, Options{}, 90, now)
	if err != nil {
		t.Fatal(err)
	}
	if len(long.Days) != 5 || long.Days[0].Day != "2026-12-05" {
		t.Fatalf("wide window = %+v, want no days before recording_since", long.Days)
	}
}

func TestCollectDailyEmptyReport(t *testing.T) {
	st := openUsageStore(t)
	now := time.Date(2026, 12, 9, 12, 0, 0, 0, time.Local)
	report, err := CollectDaily(context.Background(), st, Options{}, 14, now)
	if err != nil {
		t.Fatal(err)
	}
	if report.Bucket != "day" || report.RecordingSince != "" || len(report.Days) != 0 {
		t.Fatalf("report = %+v, want empty daily report", report)
	}
	raw, err := json.Marshal(report)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"recording_since":""`) || !strings.Contains(string(raw), `"days":[]`) {
		t.Fatalf("JSON = %s", raw)
	}
}

func TestCollectDailyNullCostWhenPriceMissing(t *testing.T) {
	st := openUsageStore(t)
	t.Setenv("CREATECODE_PRICING", writePricing(t, `{"provider/known":{"input":1,"output":2}}`))
	ctx := context.Background()
	id, err := st.CreateSession(ctx, "daily", "/x", "provider/known")
	if err != nil {
		t.Fatal(err)
	}
	insertDaily(t, st, "2026-12-08", id, "provider/missing", 10, 20, 0)
	now := time.Date(2026, 12, 9, 12, 0, 0, 0, time.Local)

	report, err := CollectDaily(ctx, st, Options{}, 2, now)
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Days) != 2 {
		t.Fatalf("days = %+v", report.Days)
	}
	if report.Days[0].Cost != nil {
		t.Fatalf("unpriced day cost = %v, want null", *report.Days[0].Cost)
	}
	if report.Days[1].Cost == nil || *report.Days[1].Cost != 0 {
		t.Fatalf("empty day cost = %v, want 0", report.Days[1].Cost)
	}
}

func TestCollectDailyNoPricingFile(t *testing.T) {
	st := openUsageStore(t)
	t.Setenv("CREATECODE_PRICING", filepath.Join(t.TempDir(), "absent.json"))
	ctx := context.Background()
	id, err := st.CreateSession(ctx, "daily", "/x", "provider/known")
	if err != nil {
		t.Fatal(err)
	}
	insertDaily(t, st, "2026-12-09", id, "provider/known", 10, 20, 0)
	now := time.Date(2026, 12, 9, 12, 0, 0, 0, time.Local)

	report, err := CollectDaily(ctx, st, Options{}, 1, now)
	if err != nil {
		t.Fatal(err)
	}
	if len(report.Days) != 1 || report.Days[0].Cost != nil {
		t.Fatalf("days = %+v, want null cost without prices", report.Days)
	}
	if report.Days[0].PricingSource != "none" {
		t.Fatalf("pricing_source = %q, want none", report.Days[0].PricingSource)
	}
}
