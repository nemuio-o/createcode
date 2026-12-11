package server

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"os"
	"sort"
	"strconv"
	"sync"
	"time"

	"github.com/nemuio-o/createcode/internal/core"
	"github.com/nemuio-o/createcode/internal/session"
	"github.com/nemuio-o/createcode/internal/tool"
)

// askTimeout is the pending-question wait, from CREATECODE_ASK_TIMEOUT seconds
// (default 300).
func askTimeout() time.Duration {
	if v := os.Getenv("CREATECODE_ASK_TIMEOUT"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 && n <= 30*24*60*60 {
			return time.Duration(n) * time.Second
		}
	}
	return 300 * time.Second
}

var errAskNotFound = errors.New("no pending question")

type pendingAsk struct {
	id        string
	session   string
	runID     string
	questions []tool.Question
	createdAt int64
	answer    chan [][]string
}

// askBroker keeps in-flight ask_user requests for this serve process and
// persists them through st so a restart does not lose the record. Answers
// arrive over HTTP; a timeout or cancelled run marks the row and removes the
// entry.
type askBroker struct {
	mu      sync.Mutex
	pending map[string]*pendingAsk
	st      *session.Store
	emit    func(session, typ string, v any)
}

func newAskBroker() *askBroker {
	return &askBroker{pending: make(map[string]*pendingAsk)}
}

func (b *askBroker) emitQuestion(sessionID, id, status string) {
	if b != nil && b.emit != nil {
		b.emit(sessionID, "question", map[string]string{"id": id, "status": status})
	}
}

func (b *askBroker) Ask(ctx context.Context, sessionID string, questions []tool.Question) ([][]string, error) {
	if b == nil {
		return nil, tool.ErrAskUnavailable
	}
	now := time.Now().UnixMilli()
	expires := now + askTimeout().Milliseconds()
	if deadline, ok := ctx.Deadline(); ok {
		expires = deadline.UnixMilli()
	}
	runID := core.RunIDFromContext(ctx)
	if runID == "" {
		runID = core.StopRunIDFromContext(ctx)
	}
	p := &pendingAsk{
		id:        "q_" + newRequestID(),
		session:   sessionID,
		runID:     runID,
		questions: questions,
		createdAt: now,
		answer:    make(chan [][]string, 1),
	}
	if b.st != nil {
		payload, err := json.Marshal(questions)
		if err != nil {
			return nil, err
		}
		if err := b.st.CreateQuestion(ctx, session.Question{
			ID:        p.id,
			Session:   sessionID,
			RunID:     runID,
			Questions: string(payload),
			Status:    session.QuestionPending,
			CreatedAt: now,
			ExpiresAt: expires,
		}); err != nil {
			return nil, err
		}
	}
	b.mu.Lock()
	b.pending[p.id] = p
	b.mu.Unlock()
	b.emitQuestion(sessionID, p.id, session.QuestionPending)
	defer b.remove(p.id)
	select {
	case answers := <-p.answer:
		return answers, nil
	case <-ctx.Done():
		status := session.QuestionCancelled
		if errors.Is(ctx.Err(), context.DeadlineExceeded) {
			status = session.QuestionExpired
		}
		if b.st != nil {
			if ok, err := b.st.MarkQuestion(context.Background(), p.id, status); err == nil && ok {
				b.emitQuestion(sessionID, p.id, status)
			}
		}
		return nil, ctx.Err()
	}
}

func (b *askBroker) remove(id string) {
	b.mu.Lock()
	delete(b.pending, id)
	b.mu.Unlock()
}

func (b *askBroker) get(id string) *pendingAsk {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.pending[id]
}

// Answer records the first answer and delivers it to the waiting tool call. It
// returns session.ErrQuestionNotPending when the row was already decided or
// expired, and errAskNotFound when no tool call is waiting here any more.
func (b *askBroker) Answer(id string, answers [][]string, by string) error {
	b.mu.Lock()
	p := b.pending[id]
	if p == nil {
		b.mu.Unlock()
		return errAskNotFound
	}
	if err := tool.ValidateAnswers(p.questions, answers); err != nil {
		b.mu.Unlock()
		return err
	}
	b.mu.Unlock()
	payload, err := json.Marshal(answers)
	if err != nil {
		return err
	}
	if b.st != nil {
		if err := b.st.AnswerQuestion(context.Background(), id, string(payload), by, time.Now().UnixMilli()); err != nil {
			if errors.Is(err, session.ErrQuestionNotPending) {
				b.remove(id)
			}
			return err
		}
	}
	b.remove(id)
	p.answer <- answers
	b.emitQuestion(p.session, id, session.QuestionAnswered)
	return nil
}

func (b *askBroker) List() []*pendingAsk {
	b.mu.Lock()
	out := make([]*pendingAsk, 0, len(b.pending))
	for _, p := range b.pending {
		out = append(out, p)
	}
	b.mu.Unlock()
	sort.Slice(out, func(i, j int) bool { return out[i].createdAt < out[j].createdAt })
	return out
}

func (s *server) askContext(ctx context.Context) context.Context {
	if s == nil || s.asks == nil {
		return ctx
	}
	return tool.WithAsk(ctx, tool.AskOptions{Asker: s.asks, Timeout: askTimeout()})
}

type questionItem struct {
	ID        string          `json:"id"`
	Session   string          `json:"session"`
	RunID     string          `json:"run_id"`
	Questions []tool.Question `json:"questions"`
	Status    string          `json:"status"`
	CreatedAt int64           `json:"created_at"`
	ExpiresAt int64           `json:"expires_at"`
}

type questionsResponse struct {
	Items []questionItem `json:"items"`
}

type questionAnswerRequest struct {
	Answers [][]string `json:"answers"`
}

type questionAnswerResponse struct {
	ID      string     `json:"id"`
	Answers [][]string `json:"answers"`
}

// handleQuestions lists persisted ask_user questions, defaulting to pending.
// It supports ?status=answered|expired|cancelled|pending and ?session=.
func (s *server) handleQuestions(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use GET")
		return
	}
	status := r.URL.Query().Get("status")
	if status == "" {
		status = session.QuestionPending
	}
	sessionFilter := r.URL.Query().Get("session")
	items := []questionItem{}
	if s.st == nil {
		if s.asks != nil {
			for _, p := range s.asks.List() {
				allowed, err := s.apiSubjectOwnsTemporarySession(r, p.session)
				if err != nil {
					writeProblem(w, http.StatusInternalServerError, "list failed", "temporary session ownership could not be checked")
					return
				}
				if !allowed {
					continue
				}
				if sessionFilter != "" && sessionFilter != p.session {
					continue
				}
				items = append(items, questionItem{ID: p.id, Session: p.session, RunID: p.runID, Questions: p.questions, Status: session.QuestionPending, CreatedAt: p.createdAt})
			}
		}
		writeJSON(w, http.StatusOK, questionsResponse{Items: items})
		return
	}
	rows, err := s.st.ListQuestions(r.Context(), sessionFilter, status, 200)
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "list failed", "questions could not be read")
		return
	}
	for _, row := range rows {
		allowed, err := s.apiSubjectOwnsTemporarySession(r, row.Session)
		if err != nil {
			writeProblem(w, http.StatusInternalServerError, "list failed", "temporary session ownership could not be checked")
			return
		}
		if !allowed {
			continue
		}
		var questions []tool.Question
		if row.Questions != "" {
			_ = json.Unmarshal([]byte(row.Questions), &questions)
		}
		if questions == nil {
			questions = []tool.Question{}
		}
		items = append(items, questionItem{
			ID:        row.ID,
			Session:   row.Session,
			RunID:     row.RunID,
			Questions: questions,
			Status:    row.Status,
			CreatedAt: row.CreatedAt,
			ExpiresAt: row.ExpiresAt,
		})
	}
	writeJSON(w, http.StatusOK, questionsResponse{Items: items})
}

// handleQuestionAnswer delivers answers to one pending ask_user request. The
// database update is the first writer that wins; a question whose waiting tool
// call is gone (for example after a restart) returns 409 instead of hanging.
func (s *server) handleQuestionAnswer(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use POST")
		return
	}
	id := r.PathValue("id")
	var row *session.Question
	if s.st != nil {
		found, err := s.st.GetQuestion(r.Context(), id)
		if err != nil {
			writeProblem(w, http.StatusInternalServerError, "answer failed", "question could not be read")
			return
		}
		row = found
	}
	var pending *pendingAsk
	if s.asks != nil {
		pending = s.asks.get(id)
	}
	ownerSession := ""
	if row != nil {
		ownerSession = row.Session
	} else if pending != nil {
		ownerSession = pending.session
	}
	if row == nil && pending == nil {
		writeProblem(w, http.StatusNotFound, "not found", "no pending question "+id)
		return
	}
	allowed, err := s.apiSubjectOwnsTemporarySession(r, ownerSession)
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "answer failed", "temporary session ownership could not be checked")
		return
	}
	if !allowed {
		writeProblem(w, http.StatusNotFound, "not found", "no pending question "+id)
		return
	}
	if pending == nil {
		writeProblem(w, http.StatusConflict, "question not waiting", "question "+id+" has no waiting tool call: it was answered, expired, or the server restarted")
		return
	}
	var body questionAnswerRequest
	r.Body = http.MaxBytesReader(w, r.Body, 1<<20)
	if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
		writeProblem(w, http.StatusBadRequest, "invalid body", "invalid JSON body")
		return
	}
	by := ""
	if info, ok := authFrom(r.Context()); ok {
		by = info.subject
	}
	if s.asks == nil {
		writeProblem(w, http.StatusNotFound, "not found", "no pending question "+id)
		return
	}
	if err := s.asks.Answer(id, body.Answers, by); err != nil {
		switch {
		case errors.Is(err, errAskNotFound):
			writeProblem(w, http.StatusConflict, "question not waiting", "question "+id+" has no waiting tool call: it was answered, expired, or the server restarted")
		case errors.Is(err, session.ErrQuestionNotPending):
			writeProblem(w, http.StatusConflict, "question not pending", "question "+id+" was already answered or expired")
		default:
			writeProblem(w, http.StatusBadRequest, "invalid answers", err.Error())
		}
		return
	}
	writeJSON(w, http.StatusOK, questionAnswerResponse{ID: id, Answers: body.Answers})
}
