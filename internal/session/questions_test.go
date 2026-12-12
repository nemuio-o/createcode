package session

import (
	"context"
	"errors"
	"path/filepath"
	"testing"
)

func questionStore(t *testing.T) *Store {
	t.Helper()
	st, err := Open(filepath.Join(t.TempDir(), "questions.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { st.Close() })
	return st
}

func TestQuestionCreateListAnswer(t *testing.T) {
	st := questionStore(t)
	ctx := context.Background()
	q := Question{
		ID: "q_1", Session: "ses_1", RunID: "run_1",
		Questions: `[{"question":"Proceed?"}]`,
		Status:    QuestionPending, CreatedAt: 100, ExpiresAt: 1000,
	}
	if err := st.CreateQuestion(ctx, q); err != nil {
		t.Fatal(err)
	}
	items, err := st.ListQuestions(ctx, "", "", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 || items[0].ID != "q_1" || items[0].RunID != "run_1" || items[0].Status != QuestionPending {
		t.Fatalf("items = %+v", items)
	}
	if err := st.AnswerQuestion(ctx, "q_1", `[["Yes"]]`, "tester", 500); err != nil {
		t.Fatal(err)
	}
	got, err := st.GetQuestion(ctx, "q_1")
	if err != nil || got == nil {
		t.Fatal(err)
	}
	if got.Status != QuestionAnswered || got.Answers != `[["Yes"]]` || got.AnsweredBy != "tester" || got.AnsweredAt != 500 {
		t.Fatalf("answered = %+v", got)
	}
	pending, err := st.ListQuestions(ctx, "ses_1", QuestionPending, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(pending) != 0 {
		t.Fatalf("pending = %+v", pending)
	}
	answered, err := st.ListQuestions(ctx, "ses_1", QuestionAnswered, 10)
	if err != nil || len(answered) != 1 {
		t.Fatalf("answered list = %+v err = %v", answered, err)
	}
}

func TestQuestionAnswerFirstWriterWins(t *testing.T) {
	st := questionStore(t)
	ctx := context.Background()
	if err := st.CreateQuestion(ctx, Question{
		ID: "q_race", Session: "ses_1", Questions: `[]`,
		Status: QuestionPending, CreatedAt: 10, ExpiresAt: 1000,
	}); err != nil {
		t.Fatal(err)
	}
	if err := st.AnswerQuestion(ctx, "q_race", `[["A"]]`, "first", 100); err != nil {
		t.Fatal(err)
	}
	if err := st.AnswerQuestion(ctx, "q_race", `[["B"]]`, "second", 200); !errors.Is(err, ErrQuestionNotPending) {
		t.Fatalf("second answer err = %v", err)
	}
	got, err := st.GetQuestion(ctx, "q_race")
	if err != nil || got == nil {
		t.Fatal(err)
	}
	if got.Answers != `[["A"]]` || got.AnsweredBy != "first" {
		t.Fatalf("answers = %+v", got)
	}
	if err := st.AnswerQuestion(ctx, "missing", `[["A"]]`, "", 100); !errors.Is(err, ErrQuestionNotPending) {
		t.Fatalf("missing answer err = %v", err)
	}
}

func TestQuestionAnswerRejectsExpired(t *testing.T) {
	st := questionStore(t)
	ctx := context.Background()
	if err := st.CreateQuestion(ctx, Question{
		ID: "q_old", Session: "ses_1", Questions: `[]`,
		Status: QuestionPending, CreatedAt: 10, ExpiresAt: 100,
	}); err != nil {
		t.Fatal(err)
	}
	if err := st.AnswerQuestion(ctx, "q_old", `[["A"]]`, "", 101); !errors.Is(err, ErrQuestionNotPending) {
		t.Fatalf("expired answer err = %v", err)
	}
}

func TestQuestionExpireStaleAndAllPending(t *testing.T) {
	st := questionStore(t)
	ctx := context.Background()
	for _, q := range []Question{
		{ID: "q_fresh", Session: "ses_1", Questions: `[]`, Status: QuestionPending, CreatedAt: 10, ExpiresAt: 1000},
		{ID: "q_stale", Session: "ses_1", Questions: `[]`, Status: QuestionPending, CreatedAt: 10, ExpiresAt: 100},
		{ID: "q_answered", Session: "ses_1", Questions: `[]`, Status: QuestionAnswered, CreatedAt: 10, ExpiresAt: 1000},
	} {
		if err := st.CreateQuestion(ctx, q); err != nil {
			t.Fatal(err)
		}
	}
	n, err := st.ExpireStaleQuestions(ctx, 500)
	if err != nil || n != 1 {
		t.Fatalf("ExpireStaleQuestions = %d, %v", n, err)
	}
	stale, err := st.GetQuestion(ctx, "q_stale")
	if err != nil || stale == nil || stale.Status != QuestionExpired {
		t.Fatalf("stale = %+v err = %v", stale, err)
	}
	fresh, err := st.GetQuestion(ctx, "q_fresh")
	if err != nil || fresh == nil || fresh.Status != QuestionPending {
		t.Fatalf("fresh = %+v err = %v", fresh, err)
	}
	all, err := st.ExpireAllPending(ctx)
	if err != nil || all != 1 {
		t.Fatalf("ExpireAllPending = %d, %v", all, err)
	}
	fresh, err = st.GetQuestion(ctx, "q_fresh")
	if err != nil || fresh == nil || fresh.Status != QuestionExpired {
		t.Fatalf("fresh after all = %+v err = %v", fresh, err)
	}
}

func TestQuestionMarkTerminalAndRestart(t *testing.T) {
	st := questionStore(t)
	ctx := context.Background()
	if err := st.CreateQuestion(ctx, Question{
		ID: "q_mark", Session: "ses_1", Questions: `[]`, Status: QuestionPending, CreatedAt: 10, ExpiresAt: 1000,
	}); err != nil {
		t.Fatal(err)
	}
	if ok, err := st.MarkQuestion(ctx, "q_mark", QuestionCancelled); err != nil || !ok {
		t.Fatalf("MarkQuestion = %v, %v", ok, err)
	}
	if ok, err := st.MarkQuestion(ctx, "q_mark", QuestionExpired); err != nil || ok {
		t.Fatalf("second MarkQuestion = %v, %v", ok, err)
	}
	if _, err := st.MarkQuestion(ctx, "q_mark", QuestionAnswered); err == nil {
		t.Fatal("MarkQuestion accepted an answer status")
	}
}
