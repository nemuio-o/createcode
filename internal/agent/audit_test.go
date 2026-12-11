package agent

import (
	"context"
	"errors"
	"strings"
	"testing"

	"github.com/nemuio-o/createcode/internal/provider"
)

func TestParseVerdict(t *testing.T) {
	cases := []struct {
		name     string
		in       string
		wantDone bool
		wantReas string
		wantOK   bool
	}{
		{"done", "VERDICT: DONE", true, "", true},
		{"done with reason", "VERDICT: DONE\nall tests pass", true, "all tests pass", true},
		{"done inline reason", "VERDICT: DONE - looks good", true, "- looks good", true},
		{"not done", "VERDICT: NOT_DONE", false, "", true},
		{"not done space", "VERDICT: NOT DONE\nmissing case", false, "missing case", true},
		{"lowercase", "verdict: done", true, "", true},
		{"leading text", "Here is my call:\nVERDICT: NOT_DONE\nstill failing", false, "still failing", true},
		{"malformed token rejected", "VERDICT: NOT_DONEX", false, "", false},
		{"no verdict", "looks fine to me", false, "", false},
		{"empty", "", false, "", false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			v, ok := parseVerdict(tc.in)
			if ok != tc.wantOK {
				t.Fatalf("ok = %v, want %v", ok, tc.wantOK)
			}
			if !ok {
				return
			}
			if v.Done != tc.wantDone || v.Reason != tc.wantReas {
				t.Fatalf("verdict = %+v, want done=%v reason=%q", v, tc.wantDone, tc.wantReas)
			}
		})
	}
}

func TestAuditDone(t *testing.T) {
	fake := &fakeCompleter{responses: []provider.ChatResponse{text("VERDICT: DONE\ntests pass")}}
	a := NewAuditor(fake, "auditor-model")
	v, err := a.Audit(context.Background(), "make tests pass", "go test exits 0", "I fixed the bug")
	if err != nil {
		t.Fatal(err)
	}
	if !v.Done || v.Reason != "tests pass" {
		t.Fatalf("verdict = %+v", v)
	}
	if len(fake.lastMsgs) != 1 || !strings.Contains(fake.lastMsgs[0].Content, "make tests pass") {
		t.Fatalf("audit prompt did not include the goal: %+v", fake.lastMsgs)
	}
}

func TestAuditNotDone(t *testing.T) {
	fake := &fakeCompleter{responses: []provider.ChatResponse{text("VERDICT: NOT_DONE\nstill failing")}}
	a := NewAuditor(fake, "m")
	v, err := a.Audit(context.Background(), "g", "c", "w")
	if err != nil {
		t.Fatal(err)
	}
	if v.Done || v.Reason != "still failing" {
		t.Fatalf("verdict = %+v", v)
	}
}

func TestAuditInconclusive(t *testing.T) {
	fake := &fakeCompleter{responses: []provider.ChatResponse{text("I think it is probably fine")}}
	a := NewAuditor(fake, "m")
	if _, err := a.Audit(context.Background(), "g", "", "w"); !errors.Is(err, ErrAuditInconclusive) {
		t.Fatalf("err = %v, want ErrAuditInconclusive", err)
	}
}

func TestAuditClientErrorPropagates(t *testing.T) {
	want := errors.New("boom")
	fake := &fakeCompleter{err: want}
	a := NewAuditor(fake, "m")
	if _, err := a.Audit(context.Background(), "g", "", "w"); !errors.Is(err, want) {
		t.Fatalf("err = %v, want %v", err, want)
	}
}

func TestAuditPreCancelledDoesNotCallChat(t *testing.T) {
	fake := &fakeCompleter{responses: []provider.ChatResponse{text("VERDICT: DONE")}}
	a := NewAuditor(fake, "m")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := a.Audit(ctx, "g", "", "w"); !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v, want context.Canceled", err)
	}
	if fake.invocations != 0 {
		t.Fatalf("Chat called %d times, want 0", fake.invocations)
	}
}

func TestAuditRejectsEmptySubject(t *testing.T) {
	fake := &fakeCompleter{responses: []provider.ChatResponse{text("VERDICT: DONE")}}
	a := NewAuditor(fake, "m")
	if _, err := a.Audit(context.Background(), "  ", "", ""); err == nil {
		t.Fatal("want error for empty subject")
	}
	if fake.invocations != 0 {
		t.Fatalf("Chat called %d times, want 0", fake.invocations)
	}
}

func TestAuditNilClient(t *testing.T) {
	a := NewAuditor(nil, "m")
	if _, err := a.Audit(context.Background(), "g", "", "w"); err == nil {
		t.Fatal("want error for nil client")
	}
}
