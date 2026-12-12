package agent

import (
	"context"
	"testing"

	"github.com/nemuio-o/createcode/internal/provider"
)

func TestRunMessageCarriesContentParts(t *testing.T) {
	fake := &fakeCompleter{responses: []provider.ChatResponse{{
		Choices: []provider.Choice{{Message: provider.Message{Role: provider.RoleAssistant, Content: "ok"}}},
	}}}
	a := New(fake, "m", "", nil, nil)
	msg := provider.Message{Role: provider.RoleUser, Parts: []provider.ContentPart{
		provider.TextPart("look"),
		provider.Base64ImagePart("image/png", "aGVsbG8="),
	}}
	if reply, err := a.RunMessage(context.Background(), msg); err != nil || reply != "ok" {
		t.Fatalf("reply=%q err=%v", reply, err)
	}
	if len(fake.lastMsgs) != 1 || len(fake.lastMsgs[0].Parts) != 2 {
		t.Fatalf("messages = %+v", fake.lastMsgs)
	}
	if !fake.lastMsgs[0].HasImages() {
		t.Fatal("image part was not forwarded to the provider")
	}
}
