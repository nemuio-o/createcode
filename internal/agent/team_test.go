package agent

import (
	"context"
	"errors"
	"sync/atomic"
	"testing"
	"time"
)

func TestTeamValidate(t *testing.T) {
	if err := (Team{Name: "empty"}).Validate(); err == nil {
		t.Fatal("empty team should be invalid")
	}
	if err := (Team{Name: "t", Members: []TeamMember{{Name: ""}}}).Validate(); err == nil {
		t.Fatal("blank member name should be invalid")
	}
	if err := (Team{Name: "t", Members: []TeamMember{{Name: "a"}, {Name: "a"}}}).Validate(); err == nil {
		t.Fatal("duplicate member name should be invalid")
	}
	if err := (Team{Name: "t", Members: []TeamMember{{Name: "a"}, {Name: "b"}}}).Validate(); err != nil {
		t.Fatalf("valid team rejected: %v", err)
	}
}

func TestRunTeamRunsInOrder(t *testing.T) {
	team := Team{Name: "t", Members: []TeamMember{{Name: "a"}, {Name: "b"}, {Name: "c"}}}
	got, err := RunTeam(context.Background(), team, "go", func(_ context.Context, m TeamMember, _ string) (string, error) {
		return "out-" + m.Name, nil
	}, 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 3 {
		t.Fatalf("results = %d", len(got))
	}
	for i, want := range []string{"out-a", "out-b", "out-c"} {
		if got[i].Member.Name != team.Members[i].Name || got[i].Output != want {
			t.Fatalf("result[%d] = %+v, want %s", i, got[i], want)
		}
	}
}

func TestRunTeamBoundedConcurrency(t *testing.T) {
	team := Team{Name: "t", Members: []TeamMember{{Name: "a"}, {Name: "b"}, {Name: "c"}, {Name: "d"}}}
	var cur, maxSeen int32
	run := func(_ context.Context, m TeamMember, _ string) (string, error) {
		n := atomic.AddInt32(&cur, 1)
		for {
			seen := atomic.LoadInt32(&maxSeen)
			if n <= seen || atomic.CompareAndSwapInt32(&maxSeen, seen, n) {
				break
			}
		}
		time.Sleep(20 * time.Millisecond)
		atomic.AddInt32(&cur, -1)
		return m.Name, nil
	}
	if _, err := RunTeam(context.Background(), team, "go", run, 2); err != nil {
		t.Fatal(err)
	}
	if maxSeen > 2 {
		t.Fatalf("max concurrency = %d, want <= 2", maxSeen)
	}
	if maxSeen < 2 {
		t.Fatalf("max concurrency = %d, want 2 (parallel)", maxSeen)
	}
}

func TestRunTeamMemberErrorIsolated(t *testing.T) {
	team := Team{Name: "t", Members: []TeamMember{{Name: "a"}, {Name: "b"}}}
	boom := errors.New("boom")
	got, err := RunTeam(context.Background(), team, "go", func(_ context.Context, m TeamMember, _ string) (string, error) {
		if m.Name == "b" {
			return "", boom
		}
		return "ok", nil
	}, 2)
	if err != nil {
		t.Fatal(err)
	}
	if got[0].Err != nil || got[0].Output != "ok" {
		t.Fatalf("a = %+v", got[0])
	}
	if !errors.Is(got[1].Err, boom) {
		t.Fatalf("b error = %v, want %v", got[1].Err, boom)
	}
	ok, failed := TeamSummary(got)
	if ok != 1 || failed != 1 {
		t.Fatalf("summary = %d/%d, want 1/1", ok, failed)
	}
}

func TestRunTeamPreCancelled(t *testing.T) {
	team := Team{Name: "t", Members: []TeamMember{{Name: "a"}}}
	called := int32(0)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := RunTeam(ctx, team, "go", func(context.Context, TeamMember, string) (string, error) {
		atomic.AddInt32(&called, 1)
		return "", nil
	}, 2)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
	if atomic.LoadInt32(&called) != 0 {
		t.Fatal("runner called after cancellation")
	}
}

func TestRunTeamInvalidTeam(t *testing.T) {
	if _, err := RunTeam(context.Background(), Team{Name: "empty"}, "go", nil, 0); err == nil {
		t.Fatal("invalid team should error")
	}
}
