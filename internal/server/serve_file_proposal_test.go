package server

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/nemuio-o/createcode/internal/checkpoint"
)

// stringPtr returns a pointer to s for request structs whose fields are *string.
func stringPtr(s string) *string { return &s }

// resaveAgent records an agent proposal row with after-content for path.
func resaveAgent(t *testing.T, cp *checkpoint.Store, root, path, before, after string) {
	t.Helper()
	id, err := cp.SaveOpAtRootID(context.Background(), "ses_agent", root, path, true, []byte(before), "run_1", "write", checkpoint.OriginAgent)
	if err != nil {
		t.Fatal(err)
	}
	if err := cp.SetAfter(context.Background(), id, true, []byte(after)); err != nil {
		t.Fatal(err)
	}
}

func TestFilesHistoryProposalFields(t *testing.T) {
	root := t.TempDir()
	t.Chdir(root)
	if err := os.WriteFile(filepath.Join(root, "a.txt"), []byte("agent-v2\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	s := newTestServer(t, 2, time.Second)
	cp, err := checkpoint.New(s.st.DB())
	if err != nil {
		t.Fatal(err)
	}
	resaveAgent(t, cp, root, "a.txt", "user-v1\n", "agent-v2\n")
	// Newer user rows must not become the proposal.
	if _, err := cp.SaveOpAtRootID(context.Background(), "ses_user", root, "a.txt", true, []byte("agent-v2\n"), "", "write", checkpoint.OriginUser); err != nil {
		t.Fatal(err)
	}
	if _, err := cp.SaveOpAtRootID(context.Background(), "ses_user", root, "a.txt", true, []byte("agent-v2\n"), "", "write", checkpoint.OriginUser); err != nil {
		t.Fatal(err)
	}

	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	get := func(query url.Values) (int, fileHistoryResponse) {
		resp, err := http.Get(ts.URL + "/api/v1/files/history?" + query.Encode())
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var body fileHistoryResponse
		if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
			t.Fatalf("decode: %v", err)
		}
		return resp.StatusCode, body
	}

	status, body := get(url.Values{"path": {"a.txt"}})
	if status != http.StatusOK {
		t.Fatalf("status = %d", status)
	}
	if !body.Proposal.Available || body.Proposal.Reason != "" {
		t.Fatalf("proposal = %+v, want available", body.Proposal)
	}
	if !body.Proposal.MatchesCurrent {
		t.Fatalf("proposal should match the current file: %+v", body.Proposal)
	}
	if body.Proposal.RunID != "run_1" || body.Proposal.ETag == "" {
		t.Fatalf("proposal run/etag = %+v", body.Proposal)
	}
	// Origin is reported per item; the user row is the newest.
	if len(body.Items) != 3 || body.Items[0].Origin != checkpoint.OriginUser {
		t.Fatalf("items = %+v", body.Items)
	}

	// The current file differs from the agent proposal.
	if err := os.WriteFile(filepath.Join(root, "a.txt"), []byte("user edit\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	_, body = get(url.Values{"path": {"a.txt"}})
	if !body.Proposal.Available || body.Proposal.MatchesCurrent {
		t.Fatalf("edited proposal = %+v, want available and changed", body.Proposal)
	}
}

func TestFilesHistoryProposalTooLargeAndNone(t *testing.T) {
	root := t.TempDir()
	t.Chdir(root)
	s := newTestServer(t, 2, time.Second)
	cp, err := checkpoint.New(s.st.DB())
	if err != nil {
		t.Fatal(err)
	}
	big := bytes.Repeat([]byte("x"), checkpoint.MaxAfterBytes+1)
	if err := os.WriteFile(filepath.Join(root, "big.txt"), big, 0o644); err != nil {
		t.Fatal(err)
	}
	id, err := cp.SaveOpAtRootID(context.Background(), "ses", root, "big.txt", true, nil, "", "write", checkpoint.OriginAgent)
	if err != nil {
		t.Fatal(err)
	}
	if err := cp.SetAfter(context.Background(), id, true, big); err != nil {
		t.Fatal(err)
	}

	ts := httptest.NewServer(s.handler())
	defer ts.Close()
	get := func(path string) fileHistoryResponse {
		resp, err := http.Get(ts.URL + "/api/v1/files/history?path=" + url.QueryEscape(path))
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var body fileHistoryResponse
		if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
			t.Fatalf("decode: %v", err)
		}
		return body
	}
	if body := get("big.txt"); body.Proposal.Available || body.Proposal.Reason != "too_large" {
		t.Fatalf("big proposal = %+v", body.Proposal)
	}
	if body := get("never.txt"); body.Proposal.Available || body.Proposal.Reason != "none" {
		t.Fatalf("none proposal = %+v", body.Proposal)
	}
}

func TestFilesHistoryRestore(t *testing.T) {
	root := t.TempDir()
	t.Chdir(root)
	target := filepath.Join(root, "a.txt")
	if err := os.WriteFile(target, []byte("user edit\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	s := newTestServer(t, 2, time.Second)
	cp, err := checkpoint.New(s.st.DB())
	if err != nil {
		t.Fatal(err)
	}
	resaveAgent(t, cp, root, "a.txt", "before\n", "agent version\n")

	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	post := func(body string) (*http.Response, map[string]any) {
		req, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/files/history/restore", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Idempotency-Key", "restore-"+body)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var decoded map[string]any
		_ = json.NewDecoder(resp.Body).Decode(&decoded)
		return resp, decoded
	}

	// Current etag of the edited file.
	currentETag := fileETag([]byte("user edit\n"))

	// Missing expected_etag is a 400.
	if resp, _ := post(`{"path":"a.txt","target":"proposal"}`); resp.StatusCode != http.StatusBadRequest {
		t.Fatalf("missing etag status = %d, want 400", resp.StatusCode)
	}
	// Stale etag is a 409 and reports the current etag.
	resp, body := post(`{"path":"a.txt","target":"proposal","expected_etag":"\"stale\""}`)
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("stale etag status = %d, want 409", resp.StatusCode)
	}
	if body["current_etag"] != currentETag {
		t.Fatalf("current_etag = %v, want %s", body["current_etag"], currentETag)
	}
	// No proposal is a 404.
	if resp, _ := post(`{"path":"never.txt","target":"proposal","expected_etag":"\"x\""}`); resp.StatusCode != http.StatusNotFound {
		t.Fatalf("missing proposal status = %d, want 404", resp.StatusCode)
	}

	// Success restores the agent content and reports the new etag.
	resp, body = post(`{"path":"a.txt","target":"proposal","expected_etag":` + strconv.Quote(currentETag) + `}`)
	if resp.StatusCode != http.StatusOK || body["restored"] != true {
		t.Fatalf("restore status = %d body = %v", resp.StatusCode, body)
	}
	if got, _ := os.ReadFile(target); string(got) != "agent version\n" {
		t.Fatalf("file = %q, want agent version", got)
	}
	if body["etag"] != fileETag([]byte("agent version\n")) {
		t.Fatalf("etag = %v", body["etag"])
	}

	// A restore row now exists in the history.
	items, err := cp.History(context.Background(), root, "a.txt", "", 0)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, item := range items {
		if item.Origin == checkpoint.OriginRestore {
			found = true
		}
	}
	if !found {
		t.Fatalf("no restore row in %+v", items)
	}
}

// TestFilesHistoryRestoreTooLarge returns 422 for a proposal that was too large.
func TestFilesHistoryRestoreTooLarge(t *testing.T) {
	root := t.TempDir()
	t.Chdir(root)
	big := bytes.Repeat([]byte("x"), checkpoint.MaxAfterBytes+1)
	if err := os.WriteFile(filepath.Join(root, "big.txt"), big, 0o644); err != nil {
		t.Fatal(err)
	}
	s := newTestServer(t, 2, time.Second)
	cp, err := checkpoint.New(s.st.DB())
	if err != nil {
		t.Fatal(err)
	}
	id, err := cp.SaveOpAtRootID(context.Background(), "ses", root, "big.txt", true, nil, "", "write", checkpoint.OriginAgent)
	if err != nil {
		t.Fatal(err)
	}
	if err := cp.SetAfter(context.Background(), id, true, big); err != nil {
		t.Fatal(err)
	}

	ts := httptest.NewServer(s.handler())
	defer ts.Close()
	req, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/files/history/restore",
		strings.NewReader(`{"path":"big.txt","target":"proposal","expected_etag":`+strconv.Quote(fileETag(big))+`}`))
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Idempotency-Key", "too-large")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusUnprocessableEntity {
		t.Fatalf("status = %d, want 422", resp.StatusCode)
	}
}

// TestFilesContentPutRecordsUserRow confirms PUT /files/content saves an origin
// user checkpoint with before and after content.
func TestFilesContentPutRecordsUserRow(t *testing.T) {
	root := t.TempDir()
	t.Chdir(root)
	target := filepath.Join(root, "a.txt")
	if err := os.WriteFile(target, []byte("old\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	s := newTestServer(t, 2, time.Second)
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	body, _ := json.Marshal(filesInlineEditRequest{Content: stringPtr("new\n"), BaseETag: fileETag([]byte("old\n"))})
	req, _ := http.NewRequest(http.MethodPut, ts.URL+"/api/v1/files/content?path=a.txt&sessionID=ses_1", bytes.NewReader(body))
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		data, _ := io.ReadAll(resp.Body)
		t.Fatalf("status = %d, body = %s", resp.StatusCode, data)
	}

	cp, err := checkpoint.New(s.st.DB())
	if err != nil {
		t.Fatal(err)
	}
	items, err := cp.History(context.Background(), root, "a.txt", "", 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 1 {
		t.Fatalf("items = %+v", items)
	}
	if items[0].Origin != checkpoint.OriginUser || items[0].SessionID != "ses_1" {
		t.Fatalf("row = %+v, want user row for ses_1", items[0])
	}
	if items[0].Size != len("old\n") {
		t.Fatalf("before size = %d", items[0].Size)
	}
}
