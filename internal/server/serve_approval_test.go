package server

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nemuio-o/createcode/internal/approval"
	"github.com/nemuio-o/createcode/internal/session"
	"github.com/nemuio-o/createcode/internal/workspacetrust"
)

func TestApprovalBackendPersistsReasonAndRequestTime(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	backend := approvalBackend{st: s.st, runID: "run-1", session: "session-1"}
	id, err := backend.RequestWithReason(context.Background(), "bash", `{"command":"go test"}`, approval.ReasonRepeatedToolCall)
	if err != nil {
		t.Fatal(err)
	}
	got, err := s.st.GetApproval(context.Background(), id)
	if err != nil || got == nil {
		t.Fatalf("approval = %+v, err = %v", got, err)
	}
	if got.ReasonCode != approval.ReasonRepeatedToolCall || got.RequestedAt <= 0 || got.ExpiresAt < got.RequestedAt {
		t.Fatalf("approval metadata = %+v", got)
	}
}

func TestApprovalEndpoints(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	s.token = "root"
	if err := s.st.SeedAPIToken(context.Background(), "reader", "read", hashToken("rt")); err != nil {
		t.Fatal(err)
	}
	if err := s.st.CreateApproval(context.Background(), session.Approval{ID: "ap1", Tool: "write", Args: "x", ReasonCode: "policy_explicit_ask"}); err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	post := func(id, action, token string) *http.Response {
		req, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/approvals/"+id+"/"+action, nil)
		req.Header.Set("Authorization", "Bearer "+token)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		resp.Body.Close()
		return resp
	}

	// GET one approval.
	req0, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/v1/approvals/ap1", nil)
	req0.Header.Set("Authorization", "Bearer root")
	resp0, err := http.DefaultClient.Do(req0)
	if err != nil {
		t.Fatal(err)
	}
	if resp0.StatusCode != http.StatusOK {
		resp0.Body.Close()
		t.Fatalf("get approval = %d, want 200", resp0.StatusCode)
	}
	var single session.Approval
	if err := json.NewDecoder(resp0.Body).Decode(&single); err != nil {
		resp0.Body.Close()
		t.Fatal(err)
	}
	resp0.Body.Close()
	if single.ReasonCode != "policy_explicit_ask" || single.RequestedAt <= 0 {
		t.Fatalf("approval metadata = %+v, want persisted reason and request time", single)
	}

	if r := post("ap1", "allow", "rt"); r.StatusCode != http.StatusForbidden {
		t.Fatalf("read-scope approve = %d, want 403", r.StatusCode)
	}
	if r := post("ap1", "allow", "root"); r.StatusCode != http.StatusOK {
		t.Fatalf("allow = %d, want 200", r.StatusCode)
	}
	if r := post("ap1", "deny", "root"); r.StatusCode != http.StatusConflict {
		t.Fatalf("double decide = %d, want 409", r.StatusCode)
	}
	if r := post("missing", "allow", "root"); r.StatusCode != http.StatusNotFound {
		t.Fatalf("missing = %d, want 404", r.StatusCode)
	}

	req, _ := http.NewRequest(http.MethodGet, ts.URL+"/api/v1/approvals?status=approved", nil)
	req.Header.Set("Authorization", "Bearer root")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var page struct {
		Items []session.Approval `json:"items"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&page); err != nil || len(page.Items) != 1 {
		t.Fatalf("approved items = %+v, err = %v", page.Items, err)
	}
	if page.Items[0].ReasonCode != "policy_explicit_ask" || page.Items[0].RequestedAt != single.RequestedAt {
		t.Fatalf("approval list omitted persisted metadata: %+v", page.Items[0])
	}
}

func TestApprovalReadsExpireStaleRows(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	s.token = "root"
	expiresAt := time.Now().Add(-time.Second).UnixMilli()
	for _, id := range []string{"expired-read", "expired-list"} {
		if err := s.st.CreateApproval(context.Background(), session.Approval{ID: id, Tool: "bash", ExpiresAt: expiresAt}); err != nil {
			t.Fatal(err)
		}
	}
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	get := func(path string, target any) {
		t.Helper()
		req, err := http.NewRequest(http.MethodGet, ts.URL+path, nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Authorization", "Bearer root")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			t.Fatalf("GET %s = %d, want 200", path, resp.StatusCode)
		}
		if err := json.NewDecoder(resp.Body).Decode(target); err != nil {
			t.Fatal(err)
		}
	}

	var one session.Approval
	get("/api/v1/approvals/expired-read", &one)
	if one.Status != session.ApprovalExpired {
		t.Fatalf("single approval status = %q, want expired", one.Status)
	}

	var pending struct {
		Items []session.Approval `json:"items"`
	}
	get("/api/v1/approvals", &pending)
	if len(pending.Items) != 0 {
		t.Fatalf("pending approvals = %d, want 0", len(pending.Items))
	}
	var listed session.Approval
	get("/api/v1/approvals/expired-list", &listed)
	if listed.Status != session.ApprovalExpired {
		t.Fatalf("listed approval status = %q, want expired", listed.Status)
	}
}

func TestAllowAlwaysPersistsPermissionInApprovalSessionWorkspace(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	s.token = "root"
	root := t.TempDir()
	workspacetrust.TrustForTest(t, root)
	sessionID, err := s.st.CreateProjectSession(context.Background(), "approval", root, "model")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.st.CreateApproval(context.Background(), session.Approval{ID: "ap-always", Session: sessionID, Tool: "bash", Args: `{"command":"go test ./..."}`}); err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(s.handler())
	defer ts.Close()
	req, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/approvals/ap-always/allow-always", nil)
	req.Header.Set("Authorization", "Bearer root")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("allow-always = %d, want 200", resp.StatusCode)
	}
	permissionPath := filepath.Join(root, ".createcode", "permissions")
	data, err := os.ReadFile(permissionPath)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(data), "allow=bash") {
		t.Fatalf("project permission = %q, want allow=bash", data)
	}
}

func TestConcurrentApprovalDecisionOnlyPersistsPermissionForWinner(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	workspacetrust.IsolateForTest(t)
	s.token = "root"

	tsrv := httptest.NewServer(s.handler())
	defer tsrv.Close()
	client := tsrv.Client()

	for i := 0; i < 40; i++ {
		root := t.TempDir()
		if err := workspacetrust.Set(root, true); err != nil {
			t.Fatal(err)
		}
		sessionID, err := s.st.CreateProjectSession(context.Background(), "approval-race", root, "model")
		if err != nil {
			t.Fatal(err)
		}
		id := fmt.Sprintf("ap-race-%d", i)
		if err := s.st.CreateApproval(context.Background(), session.Approval{ID: id, Session: sessionID, Tool: "bash"}); err != nil {
			t.Fatal(err)
		}

		start := make(chan struct{})
		responses := make(chan struct {
			action string
			status int
			err    error
		}, 2)
		for _, action := range []string{"allow-always", "deny"} {
			action := action
			go func() {
				<-start
				req, err := http.NewRequest(http.MethodPost, tsrv.URL+"/api/v1/approvals/"+id+"/"+action, nil)
				if err != nil {
					responses <- struct {
						action string
						status int
						err    error
					}{action, 0, err}
					return
				}
				req.Header.Set("Authorization", "Bearer root")
				resp, err := client.Do(req)
				if err != nil {
					responses <- struct {
						action string
						status int
						err    error
					}{action, 0, err}
					return
				}
				resp.Body.Close()
				responses <- struct {
					action string
					status int
					err    error
				}{action, resp.StatusCode, nil}
			}()
		}
		close(start)

		results := map[string]int{}
		for range 2 {
			result := <-responses
			if result.err != nil {
				t.Fatal(result.err)
			}
			results[result.action] = result.status
		}
		if !((results["allow-always"] == http.StatusOK && results["deny"] == http.StatusConflict) ||
			(results["deny"] == http.StatusOK && results["allow-always"] == http.StatusConflict)) {
			t.Fatalf("decision statuses = %+v, want one winner", results)
		}

		data, err := os.ReadFile(filepath.Join(root, ".createcode", "permissions"))
		permissionSaved := err == nil && strings.Contains(string(data), "allow=bash")
		if results["allow-always"] == http.StatusOK && !permissionSaved {
			t.Fatalf("winning allow-always did not persist permission")
		}
		if results["deny"] == http.StatusOK && permissionSaved {
			t.Fatalf("losing allow-always persisted permission after deny won")
		}
	}
}

func TestAllowAlwaysInRestrictedModeStaysInSession(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	s.token = "root"
	workspacetrust.IsolateForTest(t)
	root := t.TempDir()
	sessionID, err := s.st.CreateProjectSession(context.Background(), "approval", root, "model")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.st.CreateApproval(context.Background(), session.Approval{ID: "ap-restricted", Session: sessionID, Tool: "bash"}); err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(s.handler())
	defer ts.Close()
	req, _ := http.NewRequest(http.MethodPost, ts.URL+"/api/v1/approvals/ap-restricted/allow-always", nil)
	req.Header.Set("Authorization", "Bearer root")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("allow-always = %d, want 200", resp.StatusCode)
	}
	if _, err := os.Stat(filepath.Join(root, ".createcode", "permissions")); !os.IsNotExist(err) {
		t.Fatalf("an untrusted workspace must not get a permissions file, stat err = %v", err)
	}
}
