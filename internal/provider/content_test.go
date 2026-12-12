package provider

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

const testPNGBase64 = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg=="

func imageMessage() Message {
	return Message{Role: RoleUser, Parts: []ContentPart{
		TextPart("what is this?"),
		Base64ImagePart("image/png", testPNGBase64),
	}}
}

func TestOpenAIMessageRendersContentArray(t *testing.T) {
	var got struct {
		Messages []struct {
			Content json.RawMessage `json:"content"`
		} `json:"messages"`
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
			t.Errorf("decode: %v", err)
		}
		io.WriteString(w, `{"choices":[{"message":{"role":"assistant","content":"ok"}}]}`)
	}))
	defer srv.Close()

	_, err := New(srv.URL, "k").Chat(context.Background(), "deepseek/deepseek-v4-flash-vision-exp", []Message{imageMessage()}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(got.Messages) != 1 {
		t.Fatalf("messages = %d", len(got.Messages))
	}
	var parts []struct {
		Type     string `json:"type"`
		Text     string `json:"text"`
		ImageURL struct {
			URL string `json:"url"`
		} `json:"image_url"`
	}
	if err := json.Unmarshal(got.Messages[0].Content, &parts); err != nil {
		t.Fatalf("content is not an array: %s (%v)", got.Messages[0].Content, err)
	}
	if len(parts) != 2 || parts[0].Type != "text" || parts[1].Type != "image_url" {
		t.Fatalf("parts = %+v", parts)
	}
	if !strings.HasPrefix(parts[1].ImageURL.URL, "data:image/png;base64,") {
		t.Fatalf("image url = %q", parts[1].ImageURL.URL)
	}
}

func TestOpenAIRejectsImagesForNonVisionModel(t *testing.T) {
	called := false
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		called = true
	}))
	defer srv.Close()
	_, err := New(srv.URL, "k").Chat(context.Background(), "deepseek/deepseek-v4.1-flash", []Message{imageMessage()}, nil)
	if err == nil || !strings.Contains(err.Error(), "does not support image input") {
		t.Fatalf("err = %v", err)
	}
	if called {
		t.Fatal("request was sent for an unsupported model")
	}
}

func TestOpenAIRejectsUnsupportedImageType(t *testing.T) {
	msg := Message{Role: RoleUser, Parts: []ContentPart{Base64ImagePart("image/svg+xml", testPNGBase64)}}
	_, err := New("http://127.0.0.1:1", "k").Chat(context.Background(), "deepseek/deepseek-v4-flash-vision-exp", []Message{msg}, nil)
	if err == nil || !strings.Contains(err.Error(), "unsupported image type") {
		t.Fatalf("err = %v", err)
	}
}

func TestImageSizeLimit(t *testing.T) {
	huge := base64.StdEncoding.EncodeToString(make([]byte, MaxImageBytes+1))
	msg := Message{Role: RoleUser, Parts: []ContentPart{Base64ImagePart("image/png", huge)}}
	if err := ValidateImageParts(msg.Parts); err == nil || !strings.Contains(err.Error(), "too large") {
		t.Fatalf("err = %v", err)
	}
}

func TestAnthropicRendersImageSourceBlock(t *testing.T) {
	var got struct {
		Messages []struct {
			Content json.RawMessage `json:"content"`
		} `json:"messages"`
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
			t.Errorf("decode: %v", err)
		}
		io.WriteString(w, `{"content":[{"type":"text","text":"ok"}]}`)
	}))
	defer srv.Close()

	if _, err := NewAnthropicClient(srv.URL, "ak").Chat(context.Background(), "claude-test", []Message{imageMessage()}, nil); err != nil {
		t.Fatal(err)
	}
	var blocks []anthropicBlock
	if err := json.Unmarshal(got.Messages[0].Content, &blocks); err != nil {
		t.Fatal(err)
	}
	if len(blocks) != 2 || blocks[0].Type != "text" || blocks[1].Type != "image" {
		t.Fatalf("blocks = %+v", blocks)
	}
	if blocks[1].Source == nil || blocks[1].Source.Type != "base64" || blocks[1].Source.MediaType != "image/png" || blocks[1].Source.Data != testPNGBase64 {
		t.Fatalf("source = %+v", blocks[1].Source)
	}
}

func TestGeminiRendersInlineData(t *testing.T) {
	var got struct {
		Contents []struct {
			Parts []struct {
				Text       string `json:"text"`
				InlineData *struct {
					MimeType string `json:"mimeType"`
					Data     string `json:"data"`
				} `json:"inlineData"`
			} `json:"parts"`
		} `json:"contents"`
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if err := json.NewDecoder(r.Body).Decode(&got); err != nil {
			t.Errorf("decode: %v", err)
		}
		io.WriteString(w, `{"candidates":[{"content":{"parts":[{"text":"ok"}]}}]}`)
	}))
	defer srv.Close()

	if _, err := NewGeminiClient(srv.URL, "gk").Chat(context.Background(), "gemini-2.5-pro", []Message{imageMessage()}, nil); err != nil {
		t.Fatal(err)
	}
	if len(got.Contents) != 1 || len(got.Contents[0].Parts) != 2 {
		t.Fatalf("contents = %+v", got.Contents)
	}
	img := got.Contents[0].Parts[1].InlineData
	if img == nil || img.MimeType != "image/png" || img.Data != testPNGBase64 {
		t.Fatalf("inlineData = %+v", img)
	}
}

func TestTextOnlyMessageStaysAString(t *testing.T) {
	raw, err := json.Marshal(Message{Role: RoleUser, Content: "hello"})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"content":"hello"`) {
		t.Fatalf("text-only message changed shape: %s", raw)
	}
}
