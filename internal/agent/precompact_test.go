package agent

import (
	"context"
	"fmt"
	"testing"

	"github.com/nemuio-o/createcode/internal/provider"
)

func TestPreCompactRunsBeforeAutomaticCompaction(t *testing.T) {
	fake := &fakeCompleter{responses: []provider.ChatResponse{
		text("summary of earlier work"),
		text("done"),
	}}
	a := New(fake, "m", "", nil, nil)
	hooks := &fakeHooks{}
	a.SetHooks(hooks)
	a.SetCompact(5)
	history := make([]provider.Message, 0, 20)
	for i := 0; i < 20; i++ {
		role := provider.RoleAssistant
		if i%2 == 0 {
			role = provider.RoleUser
		}
		history = append(history, provider.Message{Role: role, Content: fmt.Sprintf("message %d", i)})
	}
	a.SetHistory(history)

	if _, err := a.Run(context.Background(), "continue"); err != nil {
		t.Fatal(err)
	}
	if hooks.compacts != 1 || hooks.trigger != "auto" {
		t.Fatalf("precompact calls = %d trigger = %q", hooks.compacts, hooks.trigger)
	}
	if len(a.History()) >= len(history) {
		t.Fatalf("history was not compacted: %d messages", len(a.History()))
	}
}
