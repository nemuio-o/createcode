package server

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nemuio-o/createcode/internal/provider"
	"github.com/nemuio-o/createcode/internal/schedule"
	"github.com/nemuio-o/createcode/internal/tool"
)

const wiringPNGBase64 = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg=="

func writeWiringPNG(t *testing.T, path string) {
	t.Helper()
	data, err := base64.StdEncoding.DecodeString(wiringPNGBase64)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestAttachmentsRenderImageParts(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	dir := t.TempDir()
	writeWiringPNG(t, filepath.Join(dir, "shot.png"))
	body := fmt.Sprintf(`{"cwd":%q,"images":["shot.png"],"prompt":"look"}`, dir)
	rec := httptest.NewRecorder()
	s.handleAttachmentsRender(rec, httptest.NewRequest(http.MethodPost, "/api/v1/attachments/render", strings.NewReader(body)))
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d: %s", rec.Code, rec.Body.String())
	}
	var out struct {
		Rendered string                 `json:"rendered"`
		Parts    []provider.ContentPart `json:"parts"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if out.Rendered != "look" || len(out.Parts) != 2 {
		t.Fatalf("out = %+v", out)
	}
	if out.Parts[0].Type != provider.PartText || out.Parts[1].Type != provider.PartImageBase64 {
		t.Fatalf("parts = %+v", out.Parts)
	}
	if out.Parts[1].MediaType != "image/png" || out.Parts[1].Data == "" {
		t.Fatalf("image part = %+v", out.Parts[1])
	}

	bad := fmt.Sprintf(`{"cwd":%q,"images":["../escape.png"]}`, dir)
	rec = httptest.NewRecorder()
	s.handleAttachmentsRender(rec, httptest.NewRequest(http.MethodPost, "/api/v1/attachments/render", strings.NewReader(bad)))
	if rec.Code != http.StatusBadRequest || !strings.Contains(rec.Body.String(), "escape") {
		t.Fatalf("escape status = %d body = %s", rec.Code, rec.Body.String())
	}
}

func TestScheduledPromptUsesServeQuestionChannel(t *testing.T) {
	dir := t.TempDir()
	fp := startFakeProvider(t, func(n int, _ provider.ChatRequest) provider.ChatResponse {
		if n == 0 {
			args, _ := json.Marshal(map[string]any{
				"questions": []tool.Question{{
					Question: "Proceed?",
					Options:  []tool.QuestionOption{{Label: "Yes"}, {Label: "No"}},
				}},
			})
			return provider.ChatResponse{Choices: []provider.Choice{{Message: provider.Message{
				Role: provider.RoleAssistant,
				ToolCalls: []provider.ToolCall{{ID: "call-1", Type: "function", Function: provider.FunctionCall{
					Name: "ask_user", Arguments: string(args),
				}}},
			}}}}
		}
		return chatText("answered")
	})
	db := filepath.Join(t.TempDir(), "sched.db")
	s := newTestServerAt(t, db, 2, time.Second)
	setRunEnv(t, fp.baseURL, dir)
	t.Setenv("CREATECODE_DB", db)
	t.Setenv("CREATECODE_MODEL", "test-model")
	t.Setenv("CREATECODE_PROFILE", "")
	t.Setenv("CREATECODE_USER_CONFIG", filepath.Join(dir, "missing-config"))
	t.Setenv("CREATECODE_RETRIES", "0")
	t.Setenv("CREATECODE_COMPACT", "0")

	sch, err := schedule.New(s.st.DB())
	if err != nil {
		t.Fatal(err)
	}
	id, err := sch.Add(context.Background(), schedule.Item{
		Cwd: dir, Prompt: "ask me", Mode: "plan", RunAt: time.Now().Add(-time.Minute).UnixMilli(),
	})
	if err != nil {
		t.Fatal(err)
	}

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	done := make(chan error, 1)
	go func() {
		_, err := RunDueSchedules(s.askContext(ctx))
		done <- err
	}()

	var pending string
	for pending == "" {
		if items := s.asks.List(); len(items) == 1 {
			pending = items[0].id
			break
		}
		select {
		case <-ctx.Done():
			t.Fatal("scheduled ask_user did not become pending")
		case <-time.After(5 * time.Millisecond):
		}
	}
	if err := s.asks.Answer(pending, [][]string{{"Yes"}}, ""); err != nil {
		t.Fatal(err)
	}
	if err := <-done; err != nil {
		t.Fatal(err)
	}
	item, err := sch.Get(context.Background(), id)
	if err != nil {
		t.Fatal(err)
	}
	if item == nil || item.Status != "done" {
		t.Fatalf("schedule = %+v", item)
	}
}
