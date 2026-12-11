package server

import (
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/nemuio-o/createcode/internal/workflow"
)

func TestWorkflowWorkspaceCaptureConsistency(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	s.token = "fixture-admin"
	for _, subject := range []string{"owner", "other"} {
		if err := s.st.SeedAPIToken(t.Context(), subject, "read write admin", hashToken(subject+"-fixture")); err != nil {
			t.Fatal(err)
		}
	}
	owner, err := s.st.CreateTemporarySession(t.Context(), "capture", "fixture", t.TempDir(), "test", "model", "owner")
	if err != nil {
		t.Fatal(err)
	}
	ordinary := t.TempDir()
	for root, marker := range map[string]string{owner.CWD: "private-capture-marker", ordinary: "ordinary-capture-marker"} {
		if _, err := workflow.Save(root, workflow.Workflow{Name: "fixture", Steps: []string{marker}}); err != nil {
			t.Fatal(err)
		}
	}
	request := func(subject, session, key string) *http.Request {
		r := httptest.NewRequest(http.MethodPost, "/api/v1/workflows/fixture/run?sessionID="+url.QueryEscape(session), strings.NewReader(`{"dry_run":true}`))
		r.Header.Set("Authorization", "Bearer "+subject+"-fixture")
		r.Header.Set("Idempotency-Key", key)
		return r
	}

	// Pause after middleware captures/authorizes cwd and claims the key, but
	// before the real handler captures cwd. No timing assumptions or shell steps.
	reached, resume, done := make(chan struct{}), make(chan struct{}), make(chan struct{})
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/v1/workflows/{name}/run", s.handleWorkflowRun)
	h := s.authorize(s.idempotency(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		close(reached)
		<-resume
		mux.ServeHTTP(w, r)
	})))
	t.Chdir(ordinary)
	w := httptest.NewRecorder()
	go func() {
		defer close(done)
		h.ServeHTTP(w, request("owner", owner.ID, "capture"))
	}()
	select {
	case <-reached:
	case <-done:
		t.Fatalf("request did not reach capture boundary: %d %s", w.Code, w.Body.String())
	case <-time.After(10 * time.Second):
		close(resume)
		<-done
		t.Fatal("capture boundary timeout")
	}
	t.Chdir(owner.CWD)
	close(resume)
	<-done
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "ordinary-capture-marker") || strings.Contains(w.Body.String(), "private-capture-marker") {
		t.Errorf("handler did not use captured ordinary workspace: %d %s", w.Code, w.Body.String())
	}

	// The cached ordinary result replays for its caller only; another subject
	// with the same key runs its own request in the same ordinary workspace.
	t.Chdir(ordinary)
	for _, subject := range []string{"owner", "other"} {
		replay := httptest.NewRecorder()
		s.handler().ServeHTTP(replay, request(subject, "", "capture"))
		wantReplay := "true"
		if subject == "other" {
			wantReplay = ""
		}
		if replay.Code != http.StatusOK || replay.Header().Get("Idempotent-Replay") != wantReplay || !strings.Contains(replay.Body.String(), "ordinary-capture-marker") || strings.Contains(replay.Body.String(), "private-capture-marker") {
			t.Errorf("%s replay disclosed mismatched workspace: %d %s", subject, replay.Code, replay.Body.String())
		}
	}

	// Private results still replay for their owner and deny the foreign subject.
	t.Chdir(owner.CWD)
	var original string
	for i, subject := range []string{"owner", "owner", "other"} {
		result := httptest.NewRecorder()
		s.handler().ServeHTTP(result, request(subject, owner.ID, "private-capture"))
		if subject == "other" {
			if result.Code != http.StatusForbidden || result.Header().Get("Idempotent-Replay") != "" || strings.Contains(result.Body.String(), "private-capture-marker") {
				t.Errorf("foreign private replay: %d %s", result.Code, result.Body.String())
			}
			continue
		}
		if result.Code != http.StatusOK || !strings.Contains(result.Body.String(), "private-capture-marker") || (result.Header().Get("Idempotent-Replay") == "true") != (i == 1) {
			t.Errorf("owner private response: %d %s", result.Code, result.Body.String())
		}
		if i == 0 {
			original = result.Body.String()
		} else if result.Body.String() != original {
			t.Error("owner replay changed response")
		}
	}
}
