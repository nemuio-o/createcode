package core

import (
	"context"
	"database/sql"
	"path/filepath"
	"testing"

	"github.com/nemuio-o/createcode/internal/approval"
	"github.com/nemuio-o/createcode/internal/provider"
	"github.com/nemuio-o/createcode/internal/run"
	"github.com/nemuio-o/createcode/internal/tool"

	_ "modernc.org/sqlite"
)

type fakeCompleter struct{}

func (fakeCompleter) Chat(context.Context, string, []provider.Message, []provider.Tool) (*provider.ChatResponse, error) {
	return &provider.ChatResponse{Choices: []provider.Choice{{Message: provider.Message{Role: provider.RoleAssistant, Content: "pong"}}}}, nil
}

func TestNewAgentRuns(t *testing.T) {
	ag := NewAgent(AgentOptions{
		Client:   fakeCompleter{},
		Model:    "m",
		System:   "s",
		Registry: tool.NewRegistry(),
		Approver: approval.Auto{},
	})
	if ag == nil {
		t.Fatal("NewAgent returned nil")
	}
	reply, err := ag.Run(context.Background(), "ping")
	if err != nil || reply != "pong" {
		t.Fatalf("reply=%q err=%v", reply, err)
	}
}

func TestNewAgentRecordsRun(t *testing.T) {
	db, err := sql.Open("sqlite", filepath.Join(t.TempDir(), "run.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	ledger, err := run.New(db)
	if err != nil {
		t.Fatal(err)
	}
	began := ""
	ag := NewAgent(AgentOptions{
		Client:    fakeCompleter{},
		Model:     "m",
		System:    "s",
		Registry:  tool.NewRegistry(),
		Approver:  approval.Auto{},
		SessionID: "ses_1",
		Ledger:    ledger,
		Live:      run.Live(),
		OnBegin:   func(id, _ string) { began = id },
	})
	if _, err := ag.Run(context.Background(), "ping"); err != nil {
		t.Fatal(err)
	}
	if began == "" {
		t.Fatal("OnBegin was not called for a ledger-backed run")
	}
	runs, err := ledger.ListRuns(context.Background(), 10)
	if err != nil || len(runs) != 1 || runs[0].ID != began {
		t.Fatalf("runs = %+v, err = %v", runs, err)
	}
}
