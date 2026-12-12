package session

import (
	"context"
	"database/sql"
	"errors"
	"testing"
	"time"

	"github.com/nemuio-o/createcode/internal/run"
)

func TestUsageTotalsAggregatesModelsAndSeparatesUnknown(t *testing.T) {
	st := openTemp(t)
	defer st.Close()
	ctx := context.Background()
	first, err := st.CreateSession(ctx, "first", "/x", "provider/a")
	if err != nil {
		t.Fatal(err)
	}
	second, err := st.CreateSession(ctx, "second", "/y", "provider/a")
	if err != nil {
		t.Fatal(err)
	}
	third, err := st.CreateSession(ctx, "third", "/z", "provider/b")
	if err != nil {
		t.Fatal(err)
	}
	if err := st.AddUsage(ctx, first, 10, 5); err != nil {
		t.Fatal(err)
	}
	if err := st.AddUsageUnknown(ctx, first); err != nil {
		t.Fatal(err)
	}
	if err := st.AddUsage(ctx, second, 2, 3); err != nil {
		t.Fatal(err)
	}
	if err := st.AddUsageUnknown(ctx, second); err != nil {
		t.Fatal(err)
	}
	if err := st.AddUsageUnknown(ctx, second); err != nil {
		t.Fatal(err)
	}
	if err := st.AddUsage(ctx, third, 1, 1); err != nil {
		t.Fatal(err)
	}

	all, err := st.UsageTotals(ctx, "", 0)
	if err != nil {
		t.Fatal(err)
	}
	if all.InputTokens != 13 || all.OutputTokens != 9 || all.Unknown != 3 {
		t.Fatalf("all totals = %+v, want in=13 out=9 unknown=3", all)
	}
	if len(all.Models) != 2 {
		t.Fatalf("models = %+v", all.Models)
	}
	if all.Models[0].Model != "provider/a" || all.Models[0].InputTokens != 12 || all.Models[0].OutputTokens != 8 || all.Models[0].Unknown != 3 {
		t.Fatalf("provider/a = %+v", all.Models[0])
	}
	if all.Models[1].Model != "provider/b" || all.Models[1].InputTokens != 1 || all.Models[1].OutputTokens != 1 {
		t.Fatalf("provider/b = %+v", all.Models[1])
	}

	one, err := st.UsageTotals(ctx, first, 0)
	if err != nil {
		t.Fatal(err)
	}
	if one.InputTokens != 10 || one.OutputTokens != 5 || one.Unknown != 1 || len(one.Models) != 1 {
		t.Fatalf("first totals = %+v", one)
	}
	if n, err := st.UsageUnknown(ctx, first); err != nil || n != 1 {
		t.Fatalf("UsageUnknown = %d, %v", n, err)
	}
	if _, err := st.UsageTotals(ctx, "missing", 0); !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("missing session err = %v, want sql.ErrNoRows", err)
	}
}

func TestUsageTotalsPeriodFiltersSessionsAndRuns(t *testing.T) {
	st := openTemp(t)
	defer st.Close()
	ctx := context.Background()
	old, err := st.CreateSession(ctx, "old", "/x", "provider/a")
	if err != nil {
		t.Fatal(err)
	}
	recent, err := st.CreateSession(ctx, "recent", "/y", "provider/a")
	if err != nil {
		t.Fatal(err)
	}
	if err := st.AddUsage(ctx, old, 100, 50); err != nil {
		t.Fatal(err)
	}
	if err := st.AddUsage(ctx, recent, 1, 2); err != nil {
		t.Fatal(err)
	}
	ledger, err := run.New(st.DB())
	if err != nil {
		t.Fatal(err)
	}
	oldRun, _, err := ledger.Begin(ctx, old)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := ledger.Begin(ctx, recent); err != nil {
		t.Fatal(err)
	}
	cutoff := time.Now().Add(-24 * time.Hour).UnixMilli()
	if _, err := st.DB().Exec(`UPDATE sessions SET updated_at=? WHERE id=?`, cutoff-1000, old); err != nil {
		t.Fatal(err)
	}
	if _, err := st.DB().Exec(`UPDATE run SET time_created=? WHERE id=?`, cutoff-1000, oldRun); err != nil {
		t.Fatal(err)
	}

	all, err := st.UsageTotals(ctx, "", 0)
	if err != nil {
		t.Fatal(err)
	}
	if all.InputTokens != 101 || all.OutputTokens != 52 || all.Runs != 2 {
		t.Fatalf("all = %+v", all)
	}

	since, err := st.UsageTotals(ctx, "", cutoff)
	if err != nil {
		t.Fatal(err)
	}
	if since.InputTokens != 1 || since.OutputTokens != 2 || since.Runs != 1 {
		t.Fatalf("since = %+v, want recent usage and one run", since)
	}
	if len(since.Models) != 1 || since.Models[0].Model != "provider/a" || since.Models[0].Runs != 1 {
		t.Fatalf("since models = %+v", since.Models)
	}
}
