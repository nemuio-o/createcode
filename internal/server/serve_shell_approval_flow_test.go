package server

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"

	"github.com/nemuio-o/createcode/internal/agent"
	"github.com/nemuio-o/createcode/internal/provider"
	"github.com/nemuio-o/createcode/internal/run"
	"github.com/nemuio-o/createcode/internal/session"
)

func TestBuildShellApprovalAllowAndDenyEndToEnd(t *testing.T) {
	for _, decision := range []string{"deny", "allow"} {
		t.Run(decision, func(t *testing.T) {
			root := t.TempDir()
			server := newTestServer(t, 1, 2*time.Second)
			server.token = "isolated-test-token"

			command := "printf approved >> shell-approval-effect.txt"
			if runtime.GOOS == "windows" {
				command = "echo approved>>shell-approval-effect.txt"
			}
			args, err := json.Marshal(map[string]any{"command": command, "timeout_ms": 5000})
			if err != nil {
				t.Fatal(err)
			}
			toolResponse := provider.ChatResponse{Choices: []provider.Choice{{Message: provider.Message{
				Role: provider.RoleAssistant,
				ToolCalls: []provider.ToolCall{{ID: "shell-approval-once", Type: "function", Function: provider.FunctionCall{
					Name: "bash", Arguments: string(args),
				}}},
			}}}}
			fake := startFakeProvider(t, func(n int, _ provider.ChatRequest) provider.ChatResponse {
				if n == 0 {
					return toolResponse
				}
				return chatText("finished")
			})

			t.Setenv("CREATECODE_BASE_URL", fake.baseURL)
			t.Setenv("CREATECODE_API_KEY", "synthetic-provider-key")
			t.Setenv("CREATECODE_API_KEYS", "")
			t.Setenv("CREATECODE_MODEL", "synthetic-approval-model")
			t.Setenv("CREATECODE_USER_CONFIG", filepath.Join(root, "missing-user-config"))
			t.Setenv("CREATECODE_PROFILE", "")
			t.Setenv("CREATECODE_APPROVAL_MODE", "ask")
			t.Setenv("CREATECODE_APPROVAL_TIMEOUT", "15s")
			t.Setenv("CREATECODE_APPROVAL_LOG", filepath.Join(root, "approval-audit.jsonl"))

			ctx := context.Background()
			sessionID, err := server.st.CreateProjectSession(ctx, "shell approval fixture", root, "synthetic-approval-model")
			if err != nil {
				t.Fatal(err)
			}
			httpServer := httptest.NewServer(server.handler())
			defer httpServer.Close()

			body, err := json.Marshal(map[string]any{
				"sessionID": sessionID,
				"cwd":       root,
				"prompt":    "Run the requested local marker command.",
				"mode":      agent.ModeBuild,
				"async":     true,
				"maxTurns":  2,
			})
			if err != nil {
				t.Fatal(err)
			}
			promptRequest, err := http.NewRequest(http.MethodPost, httpServer.URL+"/api/v1/prompt", strings.NewReader(string(body)))
			if err != nil {
				t.Fatal(err)
			}
			promptRequest.Header.Set("Authorization", "Bearer isolated-test-token")
			promptRequest.Header.Set("Content-Type", "application/json")
			promptRequest.Header.Set("Idempotency-Key", "shell-approval-"+decision)
			response, err := httpServer.Client().Do(promptRequest)
			if err != nil {
				t.Fatal(err)
			}
			var accepted map[string]string
			if response.StatusCode != http.StatusAccepted {
				response.Body.Close()
				t.Fatalf("async Build prompt status = %d, want 202", response.StatusCode)
			}
			if err := json.NewDecoder(response.Body).Decode(&accepted); err != nil {
				response.Body.Close()
				t.Fatal(err)
			}
			response.Body.Close()
			runID := accepted["runID"]
			if runID == "" {
				t.Fatal("accepted response has no runID")
			}

			var pending *session.Approval
			deadline := time.Now().Add(5 * time.Second)
			for time.Now().Before(deadline) {
				approvals, err := server.st.ListApprovals(ctx, session.ApprovalPending, 100)
				if err != nil {
					t.Fatal(err)
				}
				for i := range approvals {
					if approvals[i].Session == sessionID && approvals[i].Tool == "bash" {
						pending = &approvals[i]
						break
					}
				}
				if pending != nil {
					break
				}
				time.Sleep(10 * time.Millisecond)
			}
			if pending == nil {
				t.Fatalf("Build run did not create a pending bash approval; provider calls=%d", fake.count())
			}
			if fake.count() != 1 {
				t.Fatalf("provider calls before approval = %d, want exactly 1", fake.count())
			}
			effectPath := filepath.Join(root, "shell-approval-effect.txt")
			if _, err := os.Stat(effectPath); !os.IsNotExist(err) {
				t.Fatalf("shell effect exists before approval decision: stat err=%v", err)
			}

			decisionRequest, err := http.NewRequest(http.MethodPost,
				httpServer.URL+"/api/v1/approvals/"+pending.ID+"/"+decision, strings.NewReader("{}"))
			if err != nil {
				t.Fatal(err)
			}
			decisionRequest.Header.Set("Authorization", "Bearer isolated-test-token")
			decisionRequest.Header.Set("Content-Type", "application/json")
			decisionRequest.Header.Set("Idempotency-Key", "shell-approval-decision-"+decision)
			decisionResponse, err := httpServer.Client().Do(decisionRequest)
			if err != nil {
				t.Fatal(err)
			}
			if decisionResponse.StatusCode != http.StatusOK {
				decisionResponse.Body.Close()
				t.Fatalf("approval %s status = %d, want 200", decision, decisionResponse.StatusCode)
			}
			decisionResponse.Body.Close()

			waitCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
			defer cancel()
			if err := server.waitAsyncRuns(waitCtx); err != nil {
				t.Fatalf("Build run did not settle after %s: %v", decision, err)
			}
			gotApproval, err := server.st.GetApproval(ctx, pending.ID)
			if err != nil || gotApproval == nil {
				t.Fatalf("approval after decision = %+v, err=%v", gotApproval, err)
			}
			wantStatus := session.ApprovalDenied
			if decision == "allow" {
				wantStatus = session.ApprovalApproved
			}
			if gotApproval.Status != wantStatus {
				t.Fatalf("approval status = %q, want %q", gotApproval.Status, wantStatus)
			}
			gotRun, err := server.ledger.GetRun(ctx, runID)
			if err != nil || gotRun == nil || gotRun.Status != run.StatusCompleted {
				t.Fatalf("Build run after decision = %+v, err=%v, want completed", gotRun, err)
			}

			content, readErr := os.ReadFile(effectPath)
			if decision == "deny" {
				if !os.IsNotExist(readErr) {
					t.Fatalf("denied shell wrote marker %q (read err=%v)", content, readErr)
				}
				return
			}
			if readErr != nil || strings.Count(string(content), "approved") != 1 {
				t.Fatalf("allowed shell effect = %q, err=%v; want one execution", content, readErr)
			}
			if fake.count() != 2 {
				t.Fatalf("provider calls after allowed tool completion = %d, want 2", fake.count())
			}
		})
	}
}
