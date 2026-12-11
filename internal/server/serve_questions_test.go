package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nemuio-o/createcode/internal/core"
	"github.com/nemuio-o/createcode/internal/session"
	"github.com/nemuio-o/createcode/internal/tool"
)

func pendingID(t *testing.T, b *askBroker) string {
	t.Helper()
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		if items := b.List(); len(items) == 1 {
			return items[0].id
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("question did not become pending")
	return ""
}

func TestAskBrokerDeliversAnswer(t *testing.T) {
	b := newAskBroker()
	questions := []tool.Question{{
		Question: "Proceed?",
		Options:  []tool.QuestionOption{{Label: "Yes"}, {Label: "No"}},
	}}
	result := make(chan [][]string, 1)
	errs := make(chan error, 1)
	go func() {
		answers, err := b.Ask(context.Background(), "s1", questions)
		result <- answers
		errs <- err
	}()
	id := pendingID(t, b)
	if err := b.Answer(id, [][]string{{"Yes"}}, ""); err != nil {
		t.Fatalf("Answer: %v", err)
	}
	if err := <-errs; err != nil {
		t.Fatalf("Ask: %v", err)
	}
	answers := <-result
	if len(answers) != 1 || answers[0][0] != "Yes" {
		t.Fatalf("answers = %v", answers)
	}
	if items := b.List(); len(items) != 0 {
		t.Fatalf("pending = %d", len(items))
	}
}

func TestAskBrokerRejectsInvalidAndCancelRemoves(t *testing.T) {
	b := newAskBroker()
	ctx, cancel := context.WithCancel(context.Background())
	errs := make(chan error, 1)
	go func() {
		_, err := b.Ask(ctx, "s1", []tool.Question{{
			Question: "Proceed?",
			Options:  []tool.QuestionOption{{Label: "Yes"}, {Label: "No"}},
		}})
		errs <- err
	}()
	id := pendingID(t, b)
	if err := b.Answer(id, [][]string{{"Maybe"}}, ""); err == nil {
		t.Fatal("expected invalid answer to be rejected")
	}
	cancel()
	if err := <-errs; !errors.Is(err, context.Canceled) {
		t.Fatalf("Ask: %v", err)
	}
	deadline := time.Now().Add(time.Second)
	for time.Now().Before(deadline) {
		if len(b.List()) == 0 {
			return
		}
		time.Sleep(time.Millisecond)
	}
	t.Fatal("cancelled question stayed pending")
}

func TestAskBrokerPersistsEventsAndAnswers(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	sess, err := s.st.CreateSession(context.Background(), "q", t.TempDir(), "model")
	if err != nil {
		t.Fatal(err)
	}
	ctx := core.ContextWithRunID(context.Background(), "run_q")
	errs := make(chan error, 1)
	go func() {
		_, err := s.asks.Ask(ctx, sess, []tool.Question{{
			Question: "Proceed?",
			Options:  []tool.QuestionOption{{Label: "Yes"}, {Label: "No"}},
		}})
		errs <- err
	}()
	id := pendingID(t, s.asks)
	row, err := s.st.GetQuestion(context.Background(), id)
	if err != nil || row == nil {
		t.Fatalf("row = %+v err = %v", row, err)
	}
	if row.Status != session.QuestionPending || row.RunID != "run_q" || row.Session != sess || row.ExpiresAt <= row.CreatedAt {
		t.Fatalf("row = %+v", row)
	}
	if err := s.asks.Answer(id, [][]string{{"Yes"}}, "tester"); err != nil {
		t.Fatal(err)
	}
	if err := <-errs; err != nil {
		t.Fatal(err)
	}
	row, err = s.st.GetQuestion(context.Background(), id)
	if err != nil || row == nil {
		t.Fatal(err)
	}
	if row.Status != session.QuestionAnswered || row.AnsweredBy != "tester" || row.AnsweredAt == 0 || row.Answers != `[["Yes"]]` {
		t.Fatalf("answered row = %+v", row)
	}
	events, err := s.st.EventsSince(context.Background(), sess, 0, 50)
	if err != nil {
		t.Fatal(err)
	}
	var statuses []string
	for _, ev := range events {
		if ev.Type != "question" {
			continue
		}
		var payload map[string]string
		if err := json.Unmarshal([]byte(ev.Payload), &payload); err != nil {
			t.Fatalf("event payload %q: %v", ev.Payload, err)
		}
		if payload["id"] != id {
			continue
		}
		statuses = append(statuses, payload["status"])
	}
	if strings.Join(statuses, ",") != "pending,answered" {
		t.Fatalf("question events = %v", statuses)
	}
}

func TestQuestionListReportsPersistedFields(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	s.token = ""
	sess, err := s.st.CreateSession(context.Background(), "q", t.TempDir(), "model")
	if err != nil {
		t.Fatal(err)
	}
	payload, _ := json.Marshal([]tool.Question{{Question: "Proceed?", Options: []tool.QuestionOption{{Label: "Yes"}, {Label: "No"}}}})
	if err := s.st.CreateQuestion(context.Background(), session.Question{
		ID: "q_list", Session: sess, RunID: "run_list", Questions: string(payload),
		Status: session.QuestionPending, CreatedAt: 1000, ExpiresAt: 2000,
	}); err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	s.handleQuestions(rec, httptest.NewRequest(http.MethodGet, "/api/v1/questions", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d %s", rec.Code, rec.Body.String())
	}
	var out struct {
		Items []questionItem `json:"items"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if len(out.Items) != 1 {
		t.Fatalf("items = %+v", out.Items)
	}
	item := out.Items[0]
	if item.ID != "q_list" || item.RunID != "run_list" || item.Status != session.QuestionPending || item.ExpiresAt != 2000 {
		t.Fatalf("item = %+v", item)
	}

	answered := httptest.NewRecorder()
	s.handleQuestions(answered, httptest.NewRequest(http.MethodGet, "/api/v1/questions?status=answered", nil))
	if answered.Code != http.StatusOK || strings.Contains(answered.Body.String(), "q_list") {
		t.Fatalf("answered list = %d %s", answered.Code, answered.Body.String())
	}
}

func TestQuestionAnswerNotPendingReturnsConflict(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	s.token = ""
	sess, err := s.st.CreateSession(context.Background(), "q", t.TempDir(), "model")
	if err != nil {
		t.Fatal(err)
	}
	payload, _ := json.Marshal([]tool.Question{{Question: "Proceed?", Options: []tool.QuestionOption{{Label: "Yes"}, {Label: "No"}}}})
	// A persisted row with no waiting tool call (the restart case).
	if err := s.st.CreateQuestion(context.Background(), session.Question{
		ID: "q_gone", Session: sess, Questions: string(payload),
		Status: session.QuestionPending, CreatedAt: time.Now().UnixMilli(), ExpiresAt: time.Now().Add(time.Minute).UnixMilli(),
	}); err != nil {
		t.Fatal(err)
	}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/questions/q_gone/answer", strings.NewReader(`{"answers":[["Yes"]]}`))
	req.SetPathValue("id", "q_gone")
	s.handleQuestionAnswer(rec, req)
	if rec.Code != http.StatusConflict {
		t.Fatalf("status = %d %s", rec.Code, rec.Body.String())
	}

	// A row that is already answered and still has a waiting broker entry is
	// rejected by the conditional update.
	row, err := s.st.GetQuestion(context.Background(), "q_gone")
	if err != nil || row == nil {
		t.Fatal(err)
	}
	if err := s.st.AnswerQuestion(context.Background(), "q_gone", `[["Yes"]]`, "tester", time.Now().UnixMilli()); err != nil {
		t.Fatal(err)
	}
	s.asks.mu.Lock()
	s.asks.pending["q_gone"] = &pendingAsk{
		id: "q_gone", session: sess,
		questions: []tool.Question{{Question: "Proceed?", Options: []tool.QuestionOption{{Label: "Yes"}, {Label: "No"}}}},
		createdAt: time.Now().UnixMilli(), answer: make(chan [][]string, 1),
	}
	s.asks.mu.Unlock()
	rec = httptest.NewRecorder()
	req = httptest.NewRequest(http.MethodPost, "/api/v1/questions/q_gone/answer", strings.NewReader(`{"answers":[["Yes"]]}`))
	req.SetPathValue("id", "q_gone")
	s.handleQuestionAnswer(rec, req)
	if rec.Code != http.StatusConflict {
		t.Fatalf("answered status = %d %s", rec.Code, rec.Body.String())
	}
}

func TestQuestionRestartExpiresPending(t *testing.T) {
	dbPath := filepath.Join(t.TempDir(), "restart.db")
	first := newTestServerAt(t, dbPath, 2, time.Second)
	sess, err := first.st.CreateSession(context.Background(), "q", t.TempDir(), "model")
	if err != nil {
		t.Fatal(err)
	}
	payload, _ := json.Marshal([]tool.Question{{Question: "Proceed?", Options: []tool.QuestionOption{{Label: "Yes"}, {Label: "No"}}}})
	if err := first.st.CreateQuestion(context.Background(), session.Question{
		ID: "q_restart", Session: sess, Questions: string(payload),
		Status: session.QuestionPending, CreatedAt: time.Now().UnixMilli(), ExpiresAt: time.Now().Add(time.Hour).UnixMilli(),
	}); err != nil {
		t.Fatal(err)
	}

	// A restart creates a new store over the same file and sweeps pending rows
	// because no tool call can still be waiting.
	second := newTestServerAt(t, dbPath, 2, time.Second)
	second.token = ""
	if n, err := second.st.ExpireAllPending(context.Background()); err != nil || n != 1 {
		t.Fatalf("ExpireAllPending = %d, %v", n, err)
	}
	listed := httptest.NewRecorder()
	second.handleQuestions(listed, httptest.NewRequest(http.MethodGet, "/api/v1/questions", nil))
	if listed.Code != http.StatusOK || strings.Contains(listed.Body.String(), "q_restart") {
		t.Fatalf("pending list after restart = %d %s", listed.Code, listed.Body.String())
	}
	expired := httptest.NewRecorder()
	second.handleQuestions(expired, httptest.NewRequest(http.MethodGet, "/api/v1/questions?status=expired&session="+sess, nil))
	if expired.Code != http.StatusOK || !strings.Contains(expired.Body.String(), `"id":"q_restart"`) || !strings.Contains(expired.Body.String(), `"status":"expired"`) {
		t.Fatalf("expired list after restart = %d %s", expired.Code, expired.Body.String())
	}
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodPost, "/api/v1/questions/q_restart/answer", strings.NewReader(`{"answers":[["Yes"]]}`))
	req.SetPathValue("id", "q_restart")
	second.handleQuestionAnswer(rec, req)
	if rec.Code != http.StatusConflict {
		t.Fatalf("answer after restart = %d %s", rec.Code, rec.Body.String())
	}
}

func TestAskBrokerTimeoutExpiresRow(t *testing.T) {
	b := newAskBroker()
	b.st = newTestServer(t, 2, time.Second).st
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	_, err := b.Ask(ctx, "s1", []tool.Question{{
		Question: "Proceed?",
		Options:  []tool.QuestionOption{{Label: "Yes"}, {Label: "No"}},
	}})
	if err == nil {
		t.Fatal("expected a timeout error")
	}
	id := "q_" // find the single row by listing
	rows, listErr := b.st.ListQuestions(context.Background(), "s1", session.QuestionExpired, 10)
	if listErr != nil || len(rows) != 1 {
		t.Fatalf("expired rows = %+v err = %v", rows, listErr)
	}
	if !strings.HasPrefix(rows[0].ID, id) {
		t.Fatalf("row id = %q", rows[0].ID)
	}
}

func TestQuestionMultiSelectValidation(t *testing.T) {
	single := tool.Question{Question: "One?", Options: []tool.QuestionOption{{Label: "A"}, {Label: "B"}}}
	if err := tool.ValidateAnswers([]tool.Question{single}, [][]string{{"A", "B"}}); err == nil {
		t.Fatal("single-select accepted two labels")
	}
	multi := tool.Question{Question: "Many?", MultiSelect: true, Options: []tool.QuestionOption{{Label: "A"}, {Label: "B"}}}
	if err := tool.ValidateAnswers([]tool.Question{multi}, [][]string{{"A", "B"}}); err != nil {
		t.Fatalf("multi-select rejected two labels: %v", err)
	}
	custom := tool.Question{Question: "Free?", AllowCustom: true, Options: []tool.QuestionOption{{Label: "A"}}}
	if err := tool.ValidateAnswers([]tool.Question{custom}, [][]string{{"custom text"}}); err != nil {
		t.Fatalf("custom single answer rejected: %v", err)
	}
}

func TestQuestionSchemaExposesMultiSelect(t *testing.T) {
	var schema struct {
		Properties struct {
			Questions struct {
				Items struct {
					Properties map[string]any `json:"properties"`
				} `json:"items"`
			} `json:"questions"`
		} `json:"properties"`
	}
	if err := json.Unmarshal(tool.AskTool{}.Parameters(), &schema); err != nil {
		t.Fatal(err)
	}
	if _, ok := schema.Properties.Questions.Items.Properties["multi_select"]; !ok {
		t.Fatalf("multi_select missing from schema: %s", tool.AskTool{}.Parameters())
	}
}
