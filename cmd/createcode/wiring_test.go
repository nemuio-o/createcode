package main

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/nemuio-o/createcode/internal/config"
	"github.com/nemuio-o/createcode/internal/provider"
	"github.com/nemuio-o/createcode/internal/run"
	"github.com/nemuio-o/createcode/internal/session"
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

func TestRunImagePartsReachProvider(t *testing.T) {
	dir := t.TempDir()
	writeWiringPNG(t, filepath.Join(dir, "shot.png"))
	fp := startFakeProvider(t, func(int, provider.ChatRequest) provider.ChatResponse { return chatText("seen") })
	setRunEnv(t, fp.baseURL, dir)
	t.Setenv("CREATECODE_MODEL", "deepseek/deepseek-v4-flash-vision-exp")
	t.Setenv("CREATECODE_PROFILE", "")
	t.Setenv("CREATECODE_USER_CONFIG", filepath.Join(dir, "missing-config"))
	t.Setenv("CREATECODE_RETRIES", "0")
	t.Setenv("CREATECODE_COMPACT", "0")

	if err := runCmd([]string{"--cwd", dir, "--yes", "--image", "shot.png", "look"}); err != nil {
		t.Fatal(err)
	}
	req := fp.first()
	var found bool
	for _, m := range req.Messages {
		if m.Role != provider.RoleUser || !m.HasImages() {
			continue
		}
		found = true
		if !strings.Contains(m.Content, "look") {
			t.Fatalf("user content = %q, want the prompt text", m.Content)
		}
		var image *provider.ContentPart
		for i := range m.Parts {
			if m.Parts[i].Type == provider.PartImageURL {
				image = &m.Parts[i]
			}
		}
		if image == nil || image.ImageURL == nil {
			t.Fatalf("image part missing: %+v", m.Parts)
		}
		if !strings.HasPrefix(image.ImageURL.URL, "data:image/png;base64,") {
			t.Fatalf("image URL = %q", image.ImageURL.URL)
		}
	}
	if !found {
		t.Fatalf("no user message carried an image part: %+v", req.Messages)
	}
}

func TestRunImageErrors(t *testing.T) {
	dir := t.TempDir()
	if err := runCmd([]string{"--image"}); err == nil {
		t.Fatal("missing value = nil error")
	}
	if err := runCmd([]string{"--cwd", dir, "--image", "missing.png", "hi"}); err == nil || !strings.Contains(err.Error(), "missing") {
		t.Fatalf("missing file err = %v", err)
	}
	if err := runCmd([]string{"--cwd", dir, "--image", "../escape.png", "hi"}); err == nil || !strings.Contains(err.Error(), "escape") {
		t.Fatalf("escape err = %v", err)
	}
}

func TestSubAgentRuntimeRegistersAndInjectsChildren(t *testing.T) {
	dir := t.TempDir()
	fp := startFakeProvider(t, func(int, provider.ChatRequest) provider.ChatResponse { return chatText("child ok") })
	ws, err := tool.NewWorkspace(dir)
	if err != nil {
		t.Fatal(err)
	}
	cfg := config.Config{BaseURL: fp.baseURL, APIKey: "test-key", Model: "test-model", BudgetTokens: 100, BudgetSteps: 4}
	childOptions, _ := subAgentSetup(cfg, ws, tool.TaskRequest{Prompt: "delegate"})
	if childOptions.BudgetTokens != 100 || childOptions.BudgetSteps != 4 {
		t.Fatalf("sub-agent budgets = %d/%d, want 100/4", childOptions.BudgetTokens, childOptions.BudgetSteps)
	}
	rt := newSubAgentRuntime(cfg, ws)
	ctx := rt.Context(context.Background())
	if got, ok := tool.ChildrenFromContext(ctx); !ok || got != rt.children {
		t.Fatal("task runtime context is missing the shared child registry")
	}
	store, err := session.Open(filepath.Join(dir, "runs.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer store.Close()
	sessionID, err := store.CreateProjectSession(ctx, "parent", dir, cfg.Model)
	if err != nil {
		t.Fatal(err)
	}
	ledger, err := run.New(store.DB())
	if err != nil {
		t.Fatal(err)
	}
	parentRunID, _, err := ledger.Begin(ctx, sessionID)
	if err != nil {
		t.Fatal(err)
	}
	rt.ledger = ledger
	out, err := rt.Run(ctx, tool.TaskRequest{Prompt: "delegate", SessionID: sessionID, ParentRunID: parentRunID})
	if err != nil || out != "child ok" {
		t.Fatalf("run = %q, %v", out, err)
	}
	childRuns, err := ledger.ListChildRuns(ctx, parentRunID, 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(childRuns) != 1 || childRuns[0].SessionID != sessionID || childRuns[0].Status != run.StatusCompleted {
		t.Fatalf("durable child runs = %+v", childRuns)
	}
	states, err := rt.children.Wait(ctx, nil, time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if len(states) != 1 || states[0].ID != "task-1" || states[0].Status != "done" {
		t.Fatalf("children = %+v", states)
	}
	raw, _ := json.Marshal(map[string]any{})
	res, err := (tool.WaitChildrenTool{}).Run(ctx, raw)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(res.Output, `"status":"done"`) {
		t.Fatalf("wait_children output = %s", res.Output)
	}
}

func TestChatImagePartsReachProvider(t *testing.T) {
	dir := t.TempDir()
	writeWiringPNG(t, filepath.Join(dir, "shot.png"))
	fp := startFakeProvider(t, func(int, provider.ChatRequest) provider.ChatResponse { return chatText("seen") })
	setRunEnv(t, fp.baseURL, dir)
	t.Setenv("CREATECODE_MODEL", "deepseek/deepseek-v4-flash-vision-exp")
	t.Setenv("CREATECODE_PROFILE", "")
	t.Setenv("CREATECODE_USER_CONFIG", filepath.Join(dir, "missing-config"))
	t.Setenv("CREATECODE_RETRIES", "0")
	t.Setenv("CREATECODE_COMPACT", "0")

	old := os.Stdin
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := w.WriteString("look\n:q\n"); err != nil {
		t.Fatal(err)
	}
	_ = w.Close()
	os.Stdin = r
	defer func() {
		os.Stdin = old
		_ = r.Close()
	}()
	if err := chatCmd([]string{"--cwd", dir, "--image", "shot.png"}); err != nil {
		t.Fatal(err)
	}
	req := fp.first()
	found := false
	for _, m := range req.Messages {
		if m.Role == provider.RoleUser && m.HasImages() && strings.Contains(m.Content, "look") {
			found = true
		}
	}
	if !found {
		t.Fatalf("chat did not send the image part: %+v", req.Messages)
	}
}
