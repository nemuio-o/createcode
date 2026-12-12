package server

import (
	"context"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/nemuio-o/createcode/internal/agent"
	"github.com/nemuio-o/createcode/internal/provider"
)

type blockingCompleter struct{ started chan<- struct{} }

func (b blockingCompleter) Chat(ctx context.Context, _ string, _ []provider.Message, _ []provider.Tool) (*provider.ChatResponse, error) {
	select {
	case b.started <- struct{}{}:
	default:
	}
	<-ctx.Done()
	return nil, ctx.Err()
}

func TestInjectListEmptyWhenNoActiveRun(t *testing.T) {
	s := newTestServer(t, 1, time.Second)
	ctx := context.Background()
	sessionID, err := s.st.CreateSession(ctx, "inject list", t.TempDir(), "m")
	if err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(s.handler())
	defer ts.Close()
	out := getJSON(t, ts.URL+"/api/v1/inject?session="+sessionID)
	if out["runID"] != "" || out["session"] != sessionID {
		t.Fatalf("inject list = %+v", out)
	}
	pending, ok := out["pending"].([]any)
	if !ok || len(pending) != 0 {
		t.Fatalf("pending = %#v, want []", out["pending"])
	}
}

func TestInjectListReturnsQueuedTextsInOrder(t *testing.T) {
	s := newTestServer(t, 1, time.Second)
	ctx := context.Background()
	sessionID, err := s.st.CreateSession(ctx, "inject list", t.TempDir(), "m")
	if err != nil {
		t.Fatal(err)
	}
	runID, _, err := s.ledger.Begin(ctx, sessionID)
	if err != nil {
		t.Fatal(err)
	}
	started := make(chan struct{}, 1)
	ag := agent.New(blockingCompleter{started: started}, "m", "", nil, nil)
	s.agents.add(sessionID, ag)
	runCtx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() {
		defer close(done)
		_, _ = ag.RunMessage(runCtx, provider.Message{Role: provider.RoleUser, Content: "go"})
	}()
	select {
	case <-started:
	case <-time.After(3 * time.Second):
		cancel()
		t.Fatal("agent did not start")
	}
	s.live.Add(runID, sessionID, cancel)
	defer s.live.Remove(runID)
	if !ag.Inject("first") {
		t.Fatal("agent rejected the first instruction")
	}
	if !ag.Inject("second") {
		t.Fatal("agent rejected the second instruction")
	}

	ts := httptest.NewServer(s.handler())
	defer ts.Close()
	out := getJSON(t, ts.URL+"/api/v1/inject?session="+sessionID+"&runID="+runID)
	if out["runID"] != runID || out["session"] != sessionID {
		t.Fatalf("inject list = %+v", out)
	}
	pending, ok := out["pending"].([]any)
	if !ok || len(pending) != 2 || pending[0] != "first" || pending[1] != "second" {
		t.Fatalf("pending = %#v, want [first second]", out["pending"])
	}
	cancel()
	<-done
}
