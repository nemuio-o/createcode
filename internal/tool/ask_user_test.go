package tool

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"
)

type stubAsker struct {
	session   string
	questions []Question
	answers   [][]string
	err       error
}

func (s *stubAsker) Ask(ctx context.Context, session string, questions []Question) ([][]string, error) {
	s.session = session
	s.questions = questions
	return s.answers, s.err
}

type blockingAsker struct{}

func (blockingAsker) Ask(ctx context.Context, _ string, _ []Question) ([][]string, error) {
	<-ctx.Done()
	return nil, ctx.Err()
}

func askArgs(t *testing.T, questions ...Question) json.RawMessage {
	t.Helper()
	raw, err := json.Marshal(map[string]any{"questions": questions})
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func decodeAnswers(t *testing.T, res Result) [][]string {
	t.Helper()
	var out struct {
		Answers [][]string `json:"answers"`
	}
	if err := json.Unmarshal([]byte(res.Output), &out); err != nil {
		t.Fatalf("output %q: %v", res.Output, err)
	}
	return out.Answers
}

func TestAskUserSingleQuestion(t *testing.T) {
	asker := &stubAsker{answers: [][]string{{"Postgres"}}}
	tool := AskTool{Asker: asker, Session: "s1"}
	res, err := tool.Run(context.Background(), askArgs(t, Question{
		Question: "Which database?",
		Header:   "Storage",
		Options:  []QuestionOption{{Label: "Postgres"}, {Label: "SQLite"}},
	}))
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if res.Title != "ask_user" {
		t.Fatalf("title = %q", res.Title)
	}
	answers := decodeAnswers(t, res)
	if len(answers) != 1 || len(answers[0]) != 1 || answers[0][0] != "Postgres" {
		t.Fatalf("answers = %v", answers)
	}
	if asker.session != "s1" || len(asker.questions) != 1 {
		t.Fatalf("asker got session=%q questions=%d", asker.session, len(asker.questions))
	}
}

func TestAskUserMultipleQuestions(t *testing.T) {
	asker := &stubAsker{answers: [][]string{{"Yes", "Fast"}, {"anything"}}}
	tool := AskTool{Asker: asker}
	res, err := tool.Run(context.Background(), askArgs(t,
		Question{Question: "Proceed?", MultiSelect: true, Options: []QuestionOption{{Label: "Yes"}, {Label: "No"}, {Label: "Fast"}}},
		Question{Question: "Notes?", AllowCustom: true},
	))
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	answers := decodeAnswers(t, res)
	if len(answers) != 2 || strings.Join(answers[0], ",") != "Yes,Fast" || answers[1][0] != "anything" {
		t.Fatalf("answers = %v", answers)
	}
}

func TestAskUserTimeout(t *testing.T) {
	tool := AskTool{Asker: blockingAsker{}, Timeout: 20 * time.Millisecond}
	start := time.Now()
	_, err := tool.Run(context.Background(), askArgs(t, Question{
		Question: "Proceed?",
		Options:  []QuestionOption{{Label: "Yes"}, {Label: "No"}},
	}))
	if !errors.Is(err, ErrAskTimeout) {
		t.Fatalf("err = %v", err)
	}
	if elapsed := time.Since(start); elapsed > time.Second {
		t.Fatalf("timeout took %s", elapsed)
	}
}

func TestAskUserUnavailable(t *testing.T) {
	_, err := (AskTool{}).Run(context.Background(), askArgs(t, Question{
		Question: "Proceed?",
		Options:  []QuestionOption{{Label: "Yes"}, {Label: "No"}},
	}))
	if !errors.Is(err, ErrAskUnavailable) {
		t.Fatalf("err = %v", err)
	}
	if !strings.Contains(err.Error(), "/api/v1/questions") ||
		!strings.Contains(err.Error(), "scheduled, parallel and CLI queue") {
		t.Fatalf("unavailable error must explain why: %v", err)
	}
}

func TestAskUserAborted(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err := (AskTool{Asker: blockingAsker{}}).Run(ctx, askArgs(t, Question{
		Question: "Proceed?",
		Options:  []QuestionOption{{Label: "Yes"}, {Label: "No"}},
	}))
	if err == nil || !strings.Contains(err.Error(), "aborted") || !errors.Is(err, context.Canceled) {
		t.Fatalf("err = %v", err)
	}
}

func TestAskUserFromContext(t *testing.T) {
	asker := &stubAsker{answers: [][]string{{"No"}}}
	ctx := WithAsk(context.Background(), AskOptions{Asker: asker, Session: "ctx-session"})
	res, err := (AskTool{}).Run(ctx, askArgs(t, Question{
		Question: "Proceed?",
		Options:  []QuestionOption{{Label: "Yes"}, {Label: "No"}},
	}))
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if decodeAnswers(t, res)[0][0] != "No" || asker.session != "ctx-session" {
		t.Fatalf("answers = %v session = %q", decodeAnswers(t, res), asker.session)
	}
}

func TestAskUserValidation(t *testing.T) {
	for _, tc := range []struct {
		name      string
		questions []Question
	}{
		{"no questions", nil},
		{"empty prompt", []Question{{Question: " ", Options: []QuestionOption{{Label: "A"}, {Label: "B"}}}}},
		{"no options", []Question{{Question: "Q?"}}},
		{"empty label", []Question{{Question: "Q?", Options: []QuestionOption{{Label: " "}}}}},
		{"duplicate label", []Question{{Question: "Q?", Options: []QuestionOption{{Label: "A"}, {Label: "a"}}}}},
		{"too many", []Question{
			{Question: "1?", Options: []QuestionOption{{Label: "A"}}},
			{Question: "2?", Options: []QuestionOption{{Label: "A"}}},
			{Question: "3?", Options: []QuestionOption{{Label: "A"}}},
			{Question: "4?", Options: []QuestionOption{{Label: "A"}}},
			{Question: "5?", Options: []QuestionOption{{Label: "A"}}},
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := (AskTool{Asker: &stubAsker{}}).Run(context.Background(), askArgs(t, tc.questions...)); err == nil {
				t.Fatal("expected an error")
			}
		})
	}
}

func TestAskUserRejectsUnknownAnswer(t *testing.T) {
	asker := &stubAsker{answers: [][]string{{"Maybe"}}}
	_, err := (AskTool{Asker: asker}).Run(context.Background(), askArgs(t, Question{
		Question: "Proceed?",
		Options:  []QuestionOption{{Label: "Yes"}, {Label: "No"}},
	}))
	if err == nil || !strings.Contains(err.Error(), "Maybe") {
		t.Fatalf("err = %v", err)
	}
}

func TestCLIAsker(t *testing.T) {
	var out strings.Builder
	asker := &CLIAsker{In: strings.NewReader("2\ncustom text\n"), Out: &out}
	answers, err := asker.Ask(context.Background(), "", []Question{
		{Question: "Proceed?", Options: []QuestionOption{{Label: "Yes"}, {Label: "No"}}},
		{Question: "Notes?", AllowCustom: true},
	})
	if err != nil {
		t.Fatalf("Ask: %v", err)
	}
	if len(answers) != 2 || answers[0][0] != "No" || answers[1][0] != "custom text" {
		t.Fatalf("answers = %v", answers)
	}
	if !strings.Contains(out.String(), "1) Yes") || !strings.Contains(out.String(), "2) No") {
		t.Fatalf("prompt = %q", out.String())
	}
}

func TestAskUserRegistration(t *testing.T) {
	ws := mustWS(t)
	for _, reg := range []*Registry{DefaultRegistry(ws), ReadOnlyRegistry(ws)} {
		if _, ok := reg.Get("ask_user"); !ok {
			t.Fatalf("ask_user is missing from %v", reg.Names())
		}
	}
}
