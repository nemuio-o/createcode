package server

import (
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/nemuio-o/createcode/internal/workflow"
)

func TestWorkflowReplayAfterCWDChange(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	s.token = "fixture-admin"
	for _, subject := range []string{"owner", "other"} {
		if err := s.st.SeedAPIToken(t.Context(), subject, "read write admin", hashToken(subject+"-fixture")); err != nil {
			t.Fatal(err)
		}
	}
	owner, err := s.st.CreateTemporarySession(t.Context(), "owner", "fixture", t.TempDir(), "test", "model", "owner")
	if err != nil {
		t.Fatal(err)
	}
	other, err := s.st.CreateTemporarySession(t.Context(), "other", "fixture", t.TempDir(), "test", "model", "other")
	if err != nil {
		t.Fatal(err)
	}
	ordinary := t.TempDir()
	for root, marker := range map[string]string{owner.CWD: "private-step-marker", other.CWD: "other-step-marker", ordinary: "ordinary-step-marker"} {
		if _, err := workflow.Save(root, workflow.Workflow{Name: "fixture", Steps: []string{marker}}); err != nil {
			t.Fatal(err)
		}
	}
	h := s.handler()
	privateResponse := ""
	request := func(subject, session, key string, status int, replay bool, marker string) {
		t.Helper()
		r := httptest.NewRequest(http.MethodPost, "/api/v1/workflows/fixture/run?sessionID="+url.QueryEscape(session), strings.NewReader(`{"dry_run":true}`))
		r.Header.Set("Authorization", "Bearer "+subject+"-fixture")
		r.Header.Set("Idempotency-Key", key)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != status || (w.Header().Get("Idempotent-Replay") == "true") != replay {
			t.Errorf("subject=%s session=%s key=%s: status=%d replay=%q body=%s", subject, session, key, w.Code, w.Header().Get("Idempotent-Replay"), w.Body.String())
		}
		if (status >= 400 || subject != "owner") && strings.Contains(w.Body.String(), "private-step-marker") {
			t.Errorf("private workflow disclosed: %s", w.Body.String())
		}
		if marker != "" && !strings.Contains(w.Body.String(), marker) {
			t.Errorf("missing %s: %s", marker, w.Body.String())
		}
		if key == "private" && w.Code == http.StatusOK && subject == "owner" {
			if privateResponse == "" {
				privateResponse = w.Body.String()
			} else if w.Body.String() != privateResponse {
				t.Errorf("owner replay changed response: %s", w.Body.String())
			}
		}
	}
	t.Chdir(owner.CWD)
	request("owner", owner.ID, "private", 200, false, "private-step-marker")
	request("owner", owner.ID, "private", 200, true, "private-step-marker")
	request("other", owner.ID, "private", 403, false, "")
	t.Chdir(ordinary)
	// The Idempotency-Key cache is scoped per caller, so "other" reusing the
	// owner's key gets no record of the owner's: it runs in the process
	// workspace (ordinary) and later replays only its own result.
	request("other", owner.ID, "private", 200, false, "ordinary-step-marker")
	request("other", "", "private", 200, true, "ordinary-step-marker")
	request("owner", owner.ID, "private", 200, true, "private-step-marker")
	request("other", "", "ordinary", 200, false, "ordinary-step-marker")
	request("other", "", "ordinary", 200, true, "ordinary-step-marker")
	t.Chdir(other.CWD)
	request("other", other.ID, "private", 200, true, "ordinary-step-marker")
	request("other", other.ID, "other", 200, false, "other-step-marker")
	t.Chdir(owner.CWD)
	request("owner", owner.ID, "private", 200, true, "private-step-marker")
}

func TestWorkflowReplayWithoutWorkspaceMetadataDoesNotExecute(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	t.Chdir(t.TempDir())
	const body = `{"dry_run":true}`
	const legacy = `{"dry_run":true,"name":"fixture","steps":["private-step-marker"]}`
	scope := "POST /api/v1/workflows/fixture/run|" + hashToken(s.token) + "|" + hashIdempotencyIdentity("anon")
	sum := sha256.Sum256([]byte(body))
	h := s.handler()
	for _, key := range []string{"legacy", "pending"} {
		now := time.Now().UnixMilli()
		if claimed, err := s.ledger.IdemClaim(t.Context(), scope, key, hex.EncodeToString(sum[:]), now); err != nil || !claimed {
			t.Fatalf("claim: %v %v", claimed, err)
		}
		if key == "legacy" {
			if err := s.ledger.IdemComplete(t.Context(), scope, key, http.StatusOK, legacy); err != nil {
				t.Fatal(err)
			}
		}
		before, err := s.ledger.IdemGet(t.Context(), scope, key, now)
		if err != nil || before == nil {
			t.Fatalf("before: %v %v", before, err)
		}
		r := httptest.NewRequest(http.MethodPost, "/api/v1/workflows/fixture/run", strings.NewReader(body))
		r.Header.Set("Idempotency-Key", key)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != http.StatusConflict || w.Header().Get("Idempotent-Replay") != "" || strings.Contains(w.Body.String(), "private-step-marker") {
			t.Errorf("%s: status=%d headers=%v body=%s", key, w.Code, w.Header(), w.Body.String())
		}
		after, err := s.ledger.IdemGet(t.Context(), scope, key, now)
		if err != nil || after == nil {
			t.Fatalf("after: %v %v", after, err)
		}
		if *before != *after {
			t.Errorf("%s: safety record changed: before=%+v after=%+v", key, before, after)
		}
	}
}
