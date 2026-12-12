package client

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestVersionSendsBearerToken(t *testing.T) {
	var gotAuth, gotAccept string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		gotAccept = r.Header.Get("Accept")
		if r.URL.Path != "/api/v1/version" {
			t.Errorf("path = %q", r.URL.Path)
		}
		_ = json.NewEncoder(w).Encode(map[string]string{"version": "0.0.3", "apiVersion": "1"})
	}))
	defer srv.Close()

	version, apiVersion, err := New(srv.URL, "tok").Version(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if version != "0.0.3" || apiVersion != "1" {
		t.Fatalf("got %q/%q", version, apiVersion)
	}
	if gotAuth != "Bearer tok" {
		t.Fatalf("Authorization = %q", gotAuth)
	}
	if gotAccept != "application/json" {
		t.Fatalf("Accept = %q", gotAccept)
	}
}

func TestPromptSendsIdempotencyKeyAndFields(t *testing.T) {
	var body map[string]any
	var key string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Errorf("method = %s", r.Method)
		}
		key = r.Header.Get("Idempotency-Key")
		_ = json.NewDecoder(r.Body).Decode(&body)
		_ = json.NewEncoder(w).Encode(map[string]string{"sessionID": "ses_1", "reply": "done"})
	}))
	defer srv.Close()

	sessionID, reply, err := New(srv.URL, "tok").Prompt(context.Background(), "ses_1", `C:\work`, "hello", "plan", "")
	if err != nil {
		t.Fatal(err)
	}
	if sessionID != "ses_1" || reply != "done" {
		t.Fatalf("got %q/%q", sessionID, reply)
	}
	if key == "" {
		t.Fatal("no Idempotency-Key sent on POST")
	}
	if body["prompt"] != "hello" || body["sessionID"] != "ses_1" || body["cwd"] != `C:\work` || body["mode"] != "plan" {
		t.Fatalf("body = %#v", body)
	}
	if _, ok := body["effort"]; ok {
		t.Fatalf("empty effort should be omitted: %#v", body)
	}
}

func TestProblemDetailBecomesErrorMessage(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/problem+json")
		w.WriteHeader(http.StatusBadRequest)
		_ = json.NewEncoder(w).Encode(map[string]any{
			"type": "about:blank", "title": "idempotency key required", "status": 400,
			"detail": "POST /api/v1/prompt requires an Idempotency-Key header",
		})
	}))
	defer srv.Close()

	_, _, err := New(srv.URL, "tok").Prompt(context.Background(), "", "", "hi", "", "")
	if err == nil {
		t.Fatal("expected an error")
	}
	if !strings.Contains(err.Error(), "requires an Idempotency-Key header") {
		t.Fatalf("error = %v", err)
	}
	var problem *Problem
	if !asProblem(err, &problem) || problem.Status != http.StatusBadRequest {
		t.Fatalf("error is not a *Problem with status 400: %v", err)
	}
}

func TestHealthAcceptsAuthenticatedRejection(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusUnauthorized)
		_ = json.NewEncoder(w).Encode(map[string]string{"error": "missing token"})
	}))
	defer srv.Close()
	if err := New(srv.URL, "").Health(context.Background()); err != nil {
		t.Fatalf("a 401 still means the server is up: %v", err)
	}
}

func TestHealthFailsWhenNothingListens(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	url := srv.URL
	srv.Close()
	if err := New(url, "tok").Health(context.Background()); err == nil {
		t.Fatal("expected a transport error after the server stopped")
	}
}

func TestCreateSessionRequiresID(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string]string{})
	}))
	defer srv.Close()
	if _, err := New(srv.URL, "tok").CreateSession(context.Background(), "t", "", ""); err == nil {
		t.Fatal("expected an error when the server returns no id")
	}
}

func asProblem(err error, target **Problem) bool {
	problem, ok := err.(*Problem)
	if ok {
		*target = problem
	}
	return ok
}
