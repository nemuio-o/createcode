package agent

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/nemuio-o/createcode/internal/provider"
)

func shortTransientWaits(t *testing.T) {
	old := transientRetryWaits
	transientRetryWaits = [MaxRetriesPerModel]time.Duration{time.Millisecond, time.Millisecond, time.Millisecond}
	t.Cleanup(func() { transientRetryWaits = old })
}

// failing answers with err for the first n calls.
type failing struct {
	err   error
	n     int
	calls int
}

func (f *failing) Chat(context.Context, string, []provider.Message, []provider.Tool) (*provider.ChatResponse, error) {
	f.calls++
	if f.calls <= f.n {
		return nil, f.err
	}
	return &provider.ChatResponse{Choices: []provider.Choice{{Message: provider.Message{Role: provider.RoleAssistant, Content: "ok"}}}}, nil
}

func timeoutError(t *testing.T) error {
	t.Helper()
	err := provider.Transient(provider.ErrTimeout)
	if !provider.IsTransient(err) {
		t.Fatal("not transient")
	}
	return err
}

func TestTransientFailureIsRetriedByDefault(t *testing.T) {
	shortTransientWaits(t)
	f := &failing{err: timeoutError(t), n: 3}
	a := New(f, "m", "", nil, nil)
	a.ApplyStrategy(StrategyFor(SizeSmall))
	var events []RetryEvent
	a.SetRetryObserver(func(e RetryEvent) { events = append(events, e) })
	reply, err := a.Run(context.Background(), "hi")
	if err != nil || reply != "ok" || f.calls != 4 {
		t.Fatalf("reply=%q err=%v calls=%d", reply, err, f.calls)
	}
	if len(events) != 3 || events[2].Attempt != 3 || events[2].Max != 3 || events[0].Error == "" {
		t.Fatalf("events = %+v", events)
	}
}

func TestTransientRetriesEndAsAnError(t *testing.T) {
	shortTransientWaits(t)
	f := &failing{err: timeoutError(t), n: 99}
	a := New(f, "m", "", nil, nil)
	a.ApplyStrategy(StrategyFor(SizeMedium))
	_, err := a.Run(context.Background(), "hi")
	if !errors.Is(err, provider.ErrTimeout) || f.calls != 4 {
		t.Fatalf("err=%v calls=%d", err, f.calls)
	}
	if a.StopReason() != "error" {
		t.Fatalf("stop reason = %q, want error (not cancelled)", a.StopReason())
	}
}

func TestExplicitZeroAndPermanentErrorsAreNotRetried(t *testing.T) {
	shortTransientWaits(t)
	f := &failing{err: timeoutError(t), n: 99}
	a := New(f, "m", "", nil, nil)
	a.ApplyStrategy(StrategyFor(SizeSmall))
	a.SetRetries(0)
	if _, err := a.Run(context.Background(), "hi"); err == nil || f.calls != 1 {
		t.Fatalf("explicit 0: err=%v calls=%d", err, f.calls)
	}
	f = &failing{err: errors.New("provider returned 401"), n: 99}
	a = New(f, "m", "", nil, nil)
	a.ApplyStrategy(StrategyFor(SizeSmall))
	if _, err := a.Run(context.Background(), "hi"); err == nil || f.calls != 1 {
		t.Fatalf("permanent: err=%v calls=%d", err, f.calls)
	}
}

func TestTransientWaits(t *testing.T) {
	for i, want := range []time.Duration{5 * time.Second, 5 * time.Second, 30 * time.Second} {
		if got := retryDelay(i+1, timeoutError(t)); got != want {
			t.Errorf("wait %d = %s, want %s", i+1, got, want)
		}
	}
}
