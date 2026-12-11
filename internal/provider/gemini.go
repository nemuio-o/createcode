package provider

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

const defaultGeminiBaseURL = "https://generativelanguage.googleapis.com"

// GeminiClient talks to the native Google Gemini generateContent API.
type GeminiClient struct {
	BaseURL  string
	APIKey   string
	APIKeys  []string
	Provider string
	HTTP     *http.Client

	ring keyRing
}

func NewGeminiClient(baseURL, apiKey string) *GeminiClient {
	return NewGeminiWithKeys(baseURL, []string{apiKey})
}

// NewGeminiWithKeys builds a client for an explicit, ordered key pool.
func NewGeminiWithKeys(baseURL string, keys []string) *GeminiClient {
	keys = normalizeKeys(keys)
	apiKey := ""
	if len(keys) > 0 {
		apiKey = keys[0]
	}
	return &GeminiClient{
		BaseURL:  strings.TrimRight(baseURL, "/"),
		APIKey:   apiKey,
		APIKeys:  keys,
		Provider: "gemini",
		HTTP:     &http.Client{Timeout: 120 * time.Second},
		ring:     newKeyRing("gemini", keys),
	}
}

type geminiFunctionCall struct {
	Name string          `json:"name"`
	Args json.RawMessage `json:"args,omitempty"`
}

type geminiFunctionResponse struct {
	Name     string         `json:"name"`
	Response map[string]any `json:"response"`
}

type geminiInlineData struct {
	MimeType string `json:"mimeType"`
	Data     string `json:"data"`
}

type geminiFileData struct {
	MimeType string `json:"mimeType,omitempty"`
	FileURI  string `json:"fileUri"`
}

type geminiPart struct {
	Text             string                  `json:"text,omitempty"`
	FunctionCall     *geminiFunctionCall     `json:"functionCall,omitempty"`
	FunctionResponse *geminiFunctionResponse `json:"functionResponse,omitempty"`
	InlineData       *geminiInlineData       `json:"inlineData,omitempty"`
	FileData         *geminiFileData         `json:"fileData,omitempty"`
}

type geminiContent struct {
	Role  string       `json:"role,omitempty"`
	Parts []geminiPart `json:"parts"`
}

type geminiTool struct {
	FunctionDeclarations []geminiFunctionDeclaration `json:"functionDeclarations"`
}

type geminiFunctionDeclaration struct {
	Name        string          `json:"name"`
	Description string          `json:"description,omitempty"`
	Parameters  json.RawMessage `json:"parameters,omitempty"`
}

type geminiRequest struct {
	SystemInstruction *geminiContent  `json:"systemInstruction,omitempty"`
	Contents          []geminiContent `json:"contents"`
	Tools             []geminiTool    `json:"tools,omitempty"`
}

type geminiUsage struct {
	PromptTokenCount     int `json:"promptTokenCount"`
	CandidatesTokenCount int `json:"candidatesTokenCount"`
	TotalTokenCount      int `json:"totalTokenCount"`
}

type geminiCandidate struct {
	Content      geminiContent `json:"content"`
	FinishReason string        `json:"finishReason"`
}

type geminiResponse struct {
	Candidates    []geminiCandidate `json:"candidates"`
	UsageMetadata geminiUsage       `json:"usageMetadata"`
}

func geminiArgs(args string) json.RawMessage {
	var probe any
	if args == "" || json.Unmarshal([]byte(args), &probe) != nil {
		return json.RawMessage("{}")
	}
	return json.RawMessage(args)
}

func geminiContentParts(parts []ContentPart) ([]geminiPart, error) {
	if err := ValidateImageParts(parts); err != nil {
		return nil, err
	}
	out := make([]geminiPart, 0, len(parts))
	for _, p := range parts {
		switch p.Type {
		case PartText:
			out = append(out, geminiPart{Text: p.Text})
		case PartImageURL:
			if mediaType, data, ok := ParseDataURL(p.ImageURL.URL); ok {
				out = append(out, geminiPart{InlineData: &geminiInlineData{MimeType: mediaType, Data: data}})
			} else {
				out = append(out, geminiPart{FileData: &geminiFileData{FileURI: p.ImageURL.URL}})
			}
		case PartImageBase64:
			out = append(out, geminiPart{InlineData: &geminiInlineData{MimeType: p.MediaType, Data: p.Data}})
		}
	}
	return out, nil
}

func geminiMessages(messages []Message) (*geminiContent, []geminiContent, error) {
	var system []string
	out := []geminiContent{}
	lastTool := -1
	for _, msg := range messages {
		switch msg.Role {
		case RoleSystem, "developer":
			if text := strings.TrimSpace(msg.Content); text != "" {
				system = append(system, text)
			}
		case RoleTool:
			name := msg.Name
			if name == "" {
				name = msg.ToolCallID
			}
			part := geminiPart{FunctionResponse: &geminiFunctionResponse{
				Name:     name,
				Response: map[string]any{"content": msg.Content},
			}}
			if lastTool == len(out)-1 && lastTool >= 0 {
				out[lastTool].Parts = append(out[lastTool].Parts, part)
				continue
			}
			out = append(out, geminiContent{Role: "user", Parts: []geminiPart{part}})
			lastTool = len(out) - 1
		case RoleAssistant:
			content := geminiContent{Role: "model"}
			if msg.Content != "" {
				content.Parts = append(content.Parts, geminiPart{Text: msg.Content})
			}
			for _, tc := range msg.ToolCalls {
				content.Parts = append(content.Parts, geminiPart{FunctionCall: &geminiFunctionCall{
					Name: tc.Function.Name,
					Args: geminiArgs(tc.Function.Arguments),
				}})
			}
			out = append(out, content)
			lastTool = -1
		default:
			if len(msg.Parts) > 0 {
				parts, err := geminiContentParts(msg.Parts)
				if err != nil {
					return nil, nil, err
				}
				out = append(out, geminiContent{Role: "user", Parts: parts})
				lastTool = -1
				continue
			}
			out = append(out, geminiContent{Role: "user", Parts: []geminiPart{{Text: msg.Content}}})
			lastTool = -1
		}
	}
	if len(system) == 0 {
		return nil, out, nil
	}
	return &geminiContent{Parts: []geminiPart{{Text: strings.Join(system, "\n\n")}}}, out, nil
}

func geminiTools(tools []Tool) []geminiTool {
	if len(tools) == 0 {
		return nil
	}
	decls := make([]geminiFunctionDeclaration, 0, len(tools))
	for _, t := range tools {
		decls = append(decls, geminiFunctionDeclaration{
			Name:        t.Function.Name,
			Description: t.Function.Description,
			Parameters:  t.Function.Parameters,
		})
	}
	return []geminiTool{{FunctionDeclarations: decls}}
}

// Chat sends the conversation to POST {BaseURL}/v1beta/models/{model}:generateContent.
func (c *GeminiClient) Chat(ctx context.Context, model string, messages []Message, tools []Tool) (*ChatResponse, error) {
	base := strings.TrimRight(c.BaseURL, "/")
	if base == "" {
		base = defaultGeminiBaseURL
	}
	system, contents, err := geminiMessages(messages)
	if err != nil {
		return nil, err
	}
	payload, err := json.Marshal(geminiRequest{
		SystemInstruction: system,
		Contents:          contents,
		Tools:             geminiTools(tools),
	})
	if err != nil {
		return nil, fmt.Errorf("marshal request: %w", err)
	}
	httpClient := c.HTTP
	if httpClient == nil {
		httpClient = http.DefaultClient
	}
	attempts := c.ring.count()
	if attempts < 1 {
		attempts = 1
	}
	var body []byte
	var lastErr error
	for attempt := 0; attempt < attempts; attempt++ {
		endpoint := base + "/v1beta/models/" + url.PathEscape(model) + ":generateContent?key=" + url.QueryEscape(c.ring.current())
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint, bytes.NewReader(payload))
		if err != nil {
			return nil, fmt.Errorf("build request: %w", err)
		}
		req.Header.Set("Content-Type", "application/json")

		resp, err := httpClient.Do(req)
		if err != nil {
			return nil, fmt.Errorf("request failed: %w", err)
		}
		body, err = io.ReadAll(io.LimitReader(resp.Body, 32<<20))
		resp.Body.Close()
		if err != nil {
			return nil, fmt.Errorf("read response: %w", err)
		}
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			lastErr = statusError(resp.StatusCode, "")
			if retryableKeyStatus(resp.StatusCode) && attempt+1 < attempts && c.ring.rotate(resp.StatusCode) {
				continue
			}
			return nil, keyError(lastErr, attempt+1)
		}
		lastErr = nil
		break
	}
	if lastErr != nil {
		return nil, keyError(lastErr, attempts)
	}

	var out geminiResponse
	if err := json.Unmarshal(body, &out); err != nil {
		return nil, fmt.Errorf("decode response: %w", err)
	}
	if len(out.Candidates) == 0 {
		return nil, fmt.Errorf("provider returned no candidates")
	}
	var text strings.Builder
	msg := Message{Role: RoleAssistant}
	for i, part := range out.Candidates[0].Content.Parts {
		if part.Text != "" {
			text.WriteString(part.Text)
		}
		if part.FunctionCall != nil {
			args := string(part.FunctionCall.Args)
			if args == "" {
				args = "{}"
			}
			msg.ToolCalls = append(msg.ToolCalls, ToolCall{
				ID:   fmt.Sprintf("call_%d", i),
				Type: "function",
				Function: FunctionCall{
					Name:      part.FunctionCall.Name,
					Arguments: args,
				},
			})
		}
	}
	msg.Content = text.String()
	if msg.Content == "" && len(msg.ToolCalls) == 0 {
		return nil, fmt.Errorf("provider returned empty content")
	}
	usage := Usage{
		PromptTokens:     out.UsageMetadata.PromptTokenCount,
		CompletionTokens: out.UsageMetadata.CandidatesTokenCount,
		TotalTokens:      out.UsageMetadata.TotalTokenCount,
	}
	if usage.TotalTokens == 0 {
		usage.TotalTokens = usage.PromptTokens + usage.CompletionTokens
	}
	return &ChatResponse{
		Model:   model,
		Choices: []Choice{{Index: 0, Message: msg, FinishReason: out.Candidates[0].FinishReason}},
		Usage:   usage,
	}, nil
}
