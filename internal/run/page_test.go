package run

import (
	"context"
	"testing"
	"time"
)

func TestListRunsPage(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	ids := make([]string, 3)
	for i := range ids {
		id, _, err := s.Begin(ctx, "ses_1")
		if err != nil {
			t.Fatal(err)
		}
		ids[i] = id
		time.Sleep(2 * time.Millisecond) // distinct time_created for a stable order
	}
	first, err := s.ListRunsPage(ctx, 2, 0)
	if err != nil || len(first) != 2 {
		t.Fatalf("first page = %d, err = %v", len(first), err)
	}
	second, err := s.ListRunsPage(ctx, 2, 2)
	if err != nil || len(second) != 1 {
		t.Fatalf("second page = %d, err = %v", len(second), err)
	}
	// Newest first: page 0 = [3rd, 2nd], page 1 = [1st].
	if first[0].ID != ids[2] || first[1].ID != ids[1] || second[0].ID != ids[0] {
		t.Fatalf("pages = %s,%s | %s", first[0].ID, first[1].ID, second[0].ID)
	}
	if beyond, err := s.ListRunsPage(ctx, 2, 10); err != nil || len(beyond) != 0 {
		t.Fatalf("beyond = %d, err = %v", len(beyond), err)
	}
}

func TestListJobsPage(t *testing.T) {
	s := newStore(t)
	ctx := context.Background()
	var ids []string
	for _, p := range []string{"a", "b", "c"} {
		id, err := s.EnqueueJob(ctx, "ses_1", p, "plan", "")
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, id)
	}
	page, err := s.ListJobsPage(ctx, "", 2, 1)
	if err != nil || len(page) != 2 {
		t.Fatalf("page = %d, err = %v", len(page), err)
	}
	if page[0].ID != ids[1] || page[1].ID != ids[2] {
		t.Fatalf("page ids = %s,%s, want b,c", page[0].ID, page[1].ID)
	}
	if filtered, err := s.ListJobsPage(ctx, JobQueued, 1, 0); err != nil || len(filtered) != 1 || filtered[0].ID != ids[0] {
		t.Fatalf("filtered = %+v, err = %v", filtered, err)
	}
}
