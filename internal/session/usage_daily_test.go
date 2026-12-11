package session

import (
	"context"
	"testing"
	"time"
)

func insertDailyUsage(t *testing.T, st *Store, day, sessionID, model string, in, out, unknown int) {
	t.Helper()
	if _, err := st.DB().Exec(
		`INSERT INTO usage_daily(day,session_id,model,input_tokens,output_tokens,unknown) VALUES(?,?,?,?,?,?)`,
		day, sessionID, model, in, out, unknown); err != nil {
		t.Fatal(err)
	}
}

func TestAddUsageWritesDailyBucket(t *testing.T) {
	st := openTemp(t)
	defer st.Close()
	ctx := context.Background()
	id, err := st.CreateSession(ctx, "daily", "/x", "provider/a")
	if err != nil {
		t.Fatal(err)
	}
	if err := st.AddUsage(ctx, id, 10, 5); err != nil {
		t.Fatal(err)
	}
	if err := st.AddUsage(ctx, id, 1, 2); err != nil {
		t.Fatal(err)
	}
	if err := st.AddUsageUnknown(ctx, id); err != nil {
		t.Fatal(err)
	}

	today := time.Now().Format("2006-01-02")
	rows, err := st.DailyUsage(ctx, "", "", false)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 {
		t.Fatalf("rows = %+v, want one day/model bucket", rows)
	}
	got := rows[0]
	if got.Day != today || got.Model != "provider/a" || got.InputTokens != 11 || got.OutputTokens != 7 || got.Unknown != 1 {
		t.Fatalf("row = %+v, want %s provider/a in=11 out=7 unknown=1", got, today)
	}
	since, err := st.RecordingSince(ctx, "", false)
	if err != nil {
		t.Fatal(err)
	}
	if since != today {
		t.Fatalf("recording since = %q, want %q", since, today)
	}
}

func TestDailyUsageGroupsPerDayAndModel(t *testing.T) {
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
	insertDailyUsage(t, st, "2026-12-01", first, "provider/a", 10, 5, 1)
	insertDailyUsage(t, st, "2026-12-01", second, "provider/a", 2, 3, 0)
	insertDailyUsage(t, st, "2026-12-03", first, "provider/b", 4, 6, 0)

	rows, err := st.DailyUsage(ctx, "", "", false)
	if err != nil {
		t.Fatal(err)
	}
	want := []DailyUsageRow{
		{Day: "2026-12-01", Model: "provider/a", InputTokens: 12, OutputTokens: 8, Unknown: 1},
		{Day: "2026-12-03", Model: "provider/b", InputTokens: 4, OutputTokens: 6, Unknown: 0},
	}
	if len(rows) != len(want) {
		t.Fatalf("rows = %+v, want %+v", rows, want)
	}
	for i := range want {
		if rows[i] != want[i] {
			t.Fatalf("rows[%d] = %+v, want %+v", i, rows[i], want[i])
		}
	}
	since, err := st.RecordingSince(ctx, "", false)
	if err != nil {
		t.Fatal(err)
	}
	if since != "2026-12-01" {
		t.Fatalf("recording since = %q", since)
	}
	filtered, err := st.DailyUsage(ctx, "2026-12-02", "", false)
	if err != nil {
		t.Fatal(err)
	}
	if len(filtered) != 1 || filtered[0].Day != "2026-12-03" {
		t.Fatalf("since filter = %+v, want only 2026-12-03", filtered)
	}
}

func TestDailyUsageSubjectScoping(t *testing.T) {
	st := openTemp(t)
	defer st.Close()
	ctx := context.Background()
	ownedA, err := st.CreateTemporarySession(ctx, "op-a", "req-a", t.TempDir(), "private-a", "model-a", "owner-a")
	if err != nil {
		t.Fatal(err)
	}
	ownedB, err := st.CreateTemporarySession(ctx, "op-b", "req-b", t.TempDir(), "private-b", "model-b", "owner-b")
	if err != nil {
		t.Fatal(err)
	}
	shared, err := st.CreateSession(ctx, "shared", "", "model-shared")
	if err != nil {
		t.Fatal(err)
	}
	for _, usage := range []struct {
		id    string
		model string
		in    int
	}{
		{ownedA.ID, "model-a", 100},
		{ownedB.ID, "model-b", 200},
		{shared, "model-shared", 1},
	} {
		if err := st.AddUsage(ctx, usage.id, usage.in, 0); err != nil {
			t.Fatal(err)
		}
	}

	scopedA, err := st.DailyUsage(ctx, "", "owner-a", true)
	if err != nil {
		t.Fatal(err)
	}
	if len(scopedA) != 2 {
		t.Fatalf("owner-a rows = %+v, want own temporary session and shared session", scopedA)
	}
	for _, row := range scopedA {
		if row.Model == "model-b" {
			t.Fatalf("owner-a saw another subject's temporary session: %+v", scopedA)
		}
	}

	all, err := st.DailyUsage(ctx, "", "", false)
	if err != nil {
		t.Fatal(err)
	}
	if len(all) != 3 {
		t.Fatalf("unscoped rows = %+v, want all three sessions", all)
	}
}

func TestRecordingSinceEmpty(t *testing.T) {
	st := openTemp(t)
	defer st.Close()
	since, err := st.RecordingSince(context.Background(), "", false)
	if err != nil {
		t.Fatal(err)
	}
	if since != "" {
		t.Fatalf("recording since = %q, want empty", since)
	}
	rows, err := st.DailyUsage(context.Background(), "", "", false)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 0 {
		t.Fatalf("rows = %+v, want none", rows)
	}
}
