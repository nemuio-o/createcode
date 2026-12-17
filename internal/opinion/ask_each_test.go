package opinion

import (
	"context"
	"errors"
	"testing"

	"github.com/nemuio-o/createcode/internal/provider"
)

type namedCompleter struct{ name string }

func (c namedCompleter) Chat(_ context.Context, model string, _ []provider.Message, _ []provider.Tool) (*provider.ChatResponse, error) {
	resp := &provider.ChatResponse{}
	resp.Choices = append(resp.Choices, provider.Choice{Message: provider.Message{Role: provider.RoleAssistant, Content: c.name + ":" + model}})
	return resp, nil
}

func TestAskEachUsesTheClientOfEachModel(t *testing.T) {
	results := AskEach(context.Background(), func(name string) (provider.Completer, string, error) {
		switch name {
		case "a::m":
			return namedCompleter{"a"}, "m", nil
		case "m":
			return namedCompleter{"in-use"}, "m", nil
		}
		return nil, "", errors.New("not connected")
	}, []string{"m", "a::m", "gone::m"}, "q", "")
	if len(results) != 3 || results[0].Content != "in-use:m" || results[1].Content != "a:m" || results[1].Model != "a::m" {
		t.Fatalf("results = %+v", results)
	}
	if results[2].Error == "" {
		t.Fatal("the unconnected model did not report an error")
	}
}
