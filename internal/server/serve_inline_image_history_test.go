package server

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/nemuio-o/createcode/internal/session"
)

const inlineHistoryPNG = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg=="

type capturedImageHistoryMessage struct {
	Role    string          `json:"role"`
	Content json.RawMessage `json:"content"`
}

type capturedImageHistoryRequest struct {
	Messages []capturedImageHistoryMessage `json:"messages"`
}

func TestBrowserUploadedImageSurvivesStoreReopenAndFollowUpPrompt(t *testing.T) {
	t.Setenv("CREATECODE_API_KEY", "synthetic-image-history-key")
	t.Setenv("CREATECODE_API_KEYS", "")
	t.Setenv("CREATECODE_MODEL", "deepseek/deepseek-v4-flash-vision-exp")
	t.Setenv("CREATECODE_USER_CONFIG", filepath.Join(t.TempDir(), "missing-user-config"))
	t.Setenv("CREATECODE_PROFILE", "")
	t.Setenv("CREATECODE_RETRIES", "0")
	t.Setenv("CREATECODE_COMPACT", "0")

	var mu sync.Mutex
	var requests []capturedImageHistoryRequest
	providerServer := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var request capturedImageHistoryRequest
		if err := json.NewDecoder(r.Body).Decode(&request); err != nil {
			t.Errorf("decode local provider request: %v", err)
			http.Error(w, "invalid request", http.StatusBadRequest)
			return
		}
		mu.Lock()
		requests = append(requests, request)
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(chatText("synthetic response"))
	}))
	defer providerServer.Close()
	t.Setenv("CREATECODE_BASE_URL", providerServer.URL)

	dbPath := filepath.Join(t.TempDir(), "image-history.db")
	s := newTestServerAt(t, dbPath, 1, time.Second)
	root := t.TempDir()
	sessionID, err := s.st.CreateProjectSession(context.Background(), "Inline image continuity", root, "deepseek/deepseek-v4-flash-vision-exp")
	if err != nil {
		t.Fatal(err)
	}
	server := httptest.NewServer(s.handler())
	t.Cleanup(func() { server.Close() })

	imageData := inlineHistoryPNG
	send := func(key, prompt string, withImage bool) {
		t.Helper()
		body := map[string]any{
			"sessionID": sessionID,
			"cwd":       root,
			"prompt":    prompt,
			"mode":      "ask",
		}
		if withImage {
			body["inlineImages"] = []map[string]string{{"name": "reference.png", "data": imageData}}
		}
		encoded, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		req, err := http.NewRequest(http.MethodPost, server.URL+"/api/v1/prompt", strings.NewReader(string(encoded)))
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Idempotency-Key", key)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			response, _ := io.ReadAll(resp.Body)
			t.Fatalf("prompt %q returned %d: %s", prompt, resp.StatusCode, response)
		}
	}
	send("inline-image-first-turn", "first-turn-image-marker", true)
	server.Close()
	if err := s.st.Close(); err != nil {
		t.Fatal(err)
	}

	// Reopen the same SQLite database and use a fresh server, then confirm the
	// browser-facing message API still exposes the persisted attachment reference.
	s = newTestServerAt(t, dbPath, 1, time.Second)
	server = httptest.NewServer(s.handler())
	resp, err := http.Get(server.URL + "/api/v1/sessions/" + sessionID + "/messages")
	if err != nil {
		t.Fatal(err)
	}
	var stored struct {
		Items []session.StoredMessage `json:"items"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&stored); err != nil {
		resp.Body.Close()
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("reopened message history status = %d, want 200", resp.StatusCode)
	}
	attachmentMessageSeq := -1
	attachmentPath := ""
	for _, message := range stored.Items {
		if message.Message.Role == "user" && message.Message.Content == "first-turn-image-marker" {
			for _, path := range message.Attachments {
				if strings.HasPrefix(path, "browser-upload/") {
					attachmentMessageSeq = message.Seq
					attachmentPath = path
				}
			}
		}
	}
	if attachmentMessageSeq < 0 {
		t.Fatalf("reopened message history lost the browser-upload attachment reference: %+v", stored.Items)
	}

	previewReq, err := http.Get(fmt.Sprintf("%s/api/v1/sessions/%s/messages/%d?includeInlineImages=1", server.URL, sessionID, attachmentMessageSeq))
	if err != nil {
		t.Fatal(err)
	}
	var previewResponse struct {
		Message      session.StoredMessage `json:"message"`
		InlineImages []struct {
			Index     int    `json:"index"`
			MediaType string `json:"mediaType"`
			Data      string `json:"data"`
		} `json:"inlineImages"`
	}
	if err := json.NewDecoder(previewReq.Body).Decode(&previewResponse); err != nil {
		previewReq.Body.Close()
		t.Fatal(err)
	}
	previewReq.Body.Close()
	if previewReq.StatusCode != http.StatusOK {
		t.Fatalf("stored image preview status = %d, want 200", previewReq.StatusCode)
	}
	if len(previewResponse.InlineImages) != 1 || previewResponse.InlineImages[0].MediaType != "image/png" || previewResponse.InlineImages[0].Data != imageData {
		t.Fatalf("stored image preview = %+v, want the original PNG bytes", previewResponse.InlineImages)
	}
	if previewResponse.Message.Seq != attachmentMessageSeq || previewResponse.Message.Attachments[0] != attachmentPath || previewResponse.InlineImages[0].Index != 0 {
		t.Fatalf("image preview is not bound to its message attachment: %+v", previewResponse)
	}

	send("inline-image-follow-up", "follow-up-marker", false)

	mu.Lock()
	got := append([]capturedImageHistoryRequest(nil), requests...)
	mu.Unlock()
	if len(got) != 2 {
		t.Fatalf("provider requests = %d, want 2", len(got))
	}
	if !capturedUserContentHas(got[0], "first-turn-image-marker", "image_url") {
		t.Fatal("first provider request did not contain the browser-uploaded image")
	}
	if !capturedUserContentHas(got[1], "first-turn-image-marker", "image_url") {
		t.Fatalf("follow-up provider request did not retain the earlier image; messages=%s", summarizeCapturedMessages(got[1].Messages))
	}
}

func capturedUserContentHas(request capturedImageHistoryRequest, marker, contentType string) bool {
	for _, message := range request.Messages {
		if message.Role != "user" {
			continue
		}
		var blocks []struct {
			Type string `json:"type"`
			Text string `json:"text"`
		}
		if json.Unmarshal(message.Content, &blocks) != nil {
			continue
		}
		containsMarker, containsType := false, false
		for _, block := range blocks {
			containsMarker = containsMarker || strings.Contains(block.Text, marker)
			containsType = containsType || block.Type == contentType
		}
		if containsMarker && containsType {
			return true
		}
	}
	return false
}

func summarizeCapturedMessages(messages []capturedImageHistoryMessage) string {
	var summaries []string
	for _, message := range messages {
		summaries = append(summaries, fmt.Sprintf("%s:%s", message.Role, string(message.Content)))
	}
	return strings.Join(summaries, " | ")
}
