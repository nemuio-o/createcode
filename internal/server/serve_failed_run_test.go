package server

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestFailedRunKeepsUserMessageInSession(t *testing.T) {
	isolateHomeDir(t)
	providerServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, `{"error":{"message":"synthetic provider failure"}}`, http.StatusInternalServerError)
	}))
	defer providerServer.Close()
	t.Setenv("CREATECODE_BASE_URL", providerServer.URL)
	t.Setenv("CREATECODE_API_KEY", "local-test")
	t.Setenv("CREATECODE_MODEL", "local")
	t.Setenv("CREATECODE_RETRIES", "0") // the failure itself is under test, not the retries

	workspace := t.TempDir()
	s := newTestServer(t, 1, time.Second)
	sessionID, err := s.st.CreateSession(context.Background(), "failure", workspace, "")
	if err != nil {
		t.Fatal(err)
	}
	_, _, runErr := runPromptCore(context.Background(), s.st, s.live, s.agents, s.ledger, sessionID, workspace, "keep this prompt", "plan")
	if runErr == nil {
		t.Fatal("expected the provider failure to be returned")
	}
	msgs, err := s.st.Messages(context.Background(), sessionID)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, message := range msgs {
		if message.Message.Role == "user" && strings.Contains(message.Message.Content, "keep this prompt") {
			found = true
		}
	}
	if !found {
		t.Fatalf("failed run did not persist the user prompt: %+v", msgs)
	}
}
