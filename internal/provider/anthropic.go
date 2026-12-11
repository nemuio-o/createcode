package provider

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

const (
	defaultAnthropicBaseURL = "https://api.anthropic.com"
	anthropicVersion        = "2023-06-01"
	anthropicMaxTokens      = 8192
)

// AnthropicClient talks to the native Anthropic Messages API.
type AnthropicClient struct {
	BaseURL  string
	APIKey   string
	APIKeys  []string
	Provider string
	HTTP     *http.Client

	ring keyRing
}

func NewAnthropicClient(baseURL, apiKey string) *AnthropicClient {
	return NewAnthropicWithKeys(baseURL, []string{apiKey})
}

// NewAnthropicWithKeys builds a client for an explicit, ordered key pool.
func NewAnthropicWithKeys(baseURL string, keys []string) *AnthropicClient {
	keys = normalizeKeys(keys)
	apiKey := ""
	if len(keys) > 0 {
		apiKey = keys[0]
	}
	return &AnthropicClient{
		BaseURL:  strings.TrimRight(baseURL, "/"),
		APIKey:   apiKey,
		APIKeys:  keys,
		Provider: "anthropic",
		HTTP:     &http.Client{Timeout: 120 * time.Second},
		ring:     newKeyRing("anthropic", keys),
	}
}

type anthropicSource struct {
	Type      string `json:"type"`
	MediaType string `json:"media_type,omitempty"`
	Data      string `json:"data,omitempty"`
	URL       string `json:"url,omitempty"`
}

type anthropicBlock struct {
	Type      string           `json:"type"`
	Text      string           `json:"text,omitempty"`
	ID        string           `json:"id,omitempty"`
	Name      string           `json:"name,omitempty"`
	Input     json.RawMessage  `json:"input,omitempty"`
	ToolUseID string           `json:"tool_use_id,omitempty"`
	Content   string           `json:"content,omitempty"`
	Source    *anthropicSource `json:"source,omitempty"`
}

type anthropicMessage struct {
	Role    string `json:"role"`
	Content any    `json:"content"`
}

type anthropicTool struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	InputSchema json.RawMessage `json:"input_schema"`
}

type anthropicRequest struct {
	Model     string             `json:"model"`
	MaxTokens int                `json:"max_tokens"`
	System    string             `json:"system,omitempty"`
	Messages  []anthropicMessage `json:"messages"`
	Tools     []anthropicTool    `json:"tools,omitempty"`
}

type anthropicUsage struct {
	InputTokens  int `json:"input_tokens"`
	OutputTokens int `json:"output_tokens"`
}

type anthropicResponse struct {
	Content    []anthropicBlock `json:"content"`
	StopReason string           `json:"stop_reason"`
	Usage      anthropicUsage   `json:"usage"`
}

func anthropicInput(args string) json.RawMessage {
	var probe any
	if args == "" || json.Unmarshal([]byte(args), &probe) != nil {
		return json.RawMessage("{}")
	}
	return json.RawMessage(args)
}

func anthropicContentParts(parts []ContentPart) ([]anthropicBlock, error) {
	if err := ValidateImageParts(parts); err != nil {
		return nil, err
	}
	blocks := make([]anthropicBlock, 0, len(parts))
	for _, p := range parts {
		switch p.Type {
		case PartText:
			blocks = append(blocks, anthropicBlock{Type: "text", Text: p.Text})
		case PartImageURL:
			if mediaType, data, ok := ParseDataURL(p.ImageURL.URL); ok {
				blocks = append(blocks, anthropicBlock{Type: "image", Source: &anthropicSource{
					Type: "base64", MediaType: mediaType, Data: data,
				}})
			} else {
				blocks = append(blocks, anthropicBlock{Type: "image", Source: &anthropicSource{
					Type: "url", URL: p.ImageURL.URL,
				}})
			}
		case PartImageBase64:
			blocks = append(blocks, anthropicBlock{Type: "image", Source: &anthropicSource{
				Type: "base64", MediaType: p.MediaType, Data: p.Data,
			}})
		}
	}
	return blocks, nil
}

func anthropicMessages(messages []Message) (string, []anthropicMessage, error) {
	var system []string
	out := []anthropicMessage{}
	for _, msg := range messages {
		switch msg.Role {
		case RoleSystem, "developer":
			if text := strings.TrimSpace(msg.Content); text != "" {
				system = append(system, text)
			}
		case RoleTool:
			block := anthropicBlock{
				Type:      "tool_result",
				ToolUseID: msg.ToolCallID,
				Content:   msg.Content,
			}
			if n := len(out); n > 0 && out[n-1].Role == "user" {
				if blocks, ok := out[n-1].Content.([]anthropicBlock); ok {
					out[n-1].Content = append(blocks, block)
					continue
				}
			}
			out = append(out, anthropicMessage{Role: "user", Content: []anthropicBlock{block}})
		case RoleAssistant:
			if len(msg.ToolCalls) == 0 {
				out = append(out, anthropicMessage{Role: "assistant", Content: msg.Content})
				continue
			}
			blocks := []anthropicBlock{}
			if msg.Content != "" {
				blocks = append(blocks, anthropicBlock{Type: "text", Text: msg.Content})
			}
			for _, tc := range msg.ToolCalls {
				blocks = append(blocks, anthropicBlock{
					Type:  "tool_use",
					ID:    tc.ID,
					Name:  tc.Function.Name,
					Input: anthropicInput(tc.Function.Arguments),
				})
			}
			out = append(out, anthropicMessage{Role: "assistant", Content: blocks})
		default:
			if len(msg.Parts) > 0 {
				blocks, err := anthropicContentParts(msg.Parts)
				if err != nil {
					return "", nil, err
				}
				out = append(out, anthropicMessage{Role: "user", Content: blocks})
				continue
			}
			out = append(out, anthropicMessage{Role: "user", Content: msg.Content})
		}
	}
	return strings.Join(system, "\n\n"), out, nil
}

func anthropicTools(tools []Tool) []anthropicTool {
	if len(tools) == 0 {
		return nil
	}
	out := make([]anthropicTool, 0, len(tools))
	for _, t := range tools {
		schema := t.Function.Parameters
		if len(schema) == 0 {
			schema = json.RawMessage("{}")
		}
		out = append(out, anthropicTool{
			Name:        t.Function.Name,
			Description: t.Function.Description,
			InputSchema: schema,
		})
	}
	return out
}

// Chat sends the conversation to POST {BaseURL}/v1/messages.
func (c *AnthropicClient) Chat(ctx context.Context, model string, messages []Message, tools []Tool) (*ChatResponse, error) {
	base := strings.TrimRight(c.BaseURL, "/")
	if base == "" {
		base = defaultAnthropicBaseURL
	}
	system, converted, err := anthropicMessages(messages)
	if err != nil {
		return nil, err
	}
	payload, err := json.Marshal(anthropicRequest{
		Model:     model,
		MaxTokens: anthropicMaxTokens,
		System:    system,
		Messages:  converted,
		Tools:     anthropicTools(tools),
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
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/v1/messages", bytes.NewReader(payload))
		if err != nil {
			return nil, fmt.Errorf("build request: %w", err)
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("x-api-key", c.ring.current())
		req.Header.Set("anthropic-version", anthropicVersion)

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

	var out anthropicResponse
	if err := json.Unmarshal(body, &out); err != nil {
		return nil, fmt.Errorf("decode response: %w", err)
	}
	var text strings.Builder
	msg := Message{Role: RoleAssistant}
	for _, block := range out.Content {
		switch block.Type {
		case "text":
			text.WriteString(block.Text)
		case "tool_use":
			msg.ToolCalls = append(msg.ToolCalls, ToolCall{
				ID:   block.ID,
				Type: "function",
				Function: FunctionCall{
					Name:      block.Name,
					Arguments: string(anthropicInput(string(block.Input))),
				},
			})
		}
	}
	msg.Content = text.String()
	if msg.Content == "" && len(msg.ToolCalls) == 0 {
		return nil, fmt.Errorf("provider returned empty content")
	}
	return &ChatResponse{
		Model:   model,
		Choices: []Choice{{Index: 0, Message: msg, FinishReason: out.StopReason}},
		Usage: Usage{
			PromptTokens:     out.Usage.InputTokens,
			CompletionTokens: out.Usage.OutputTokens,
			TotalTokens:      out.Usage.InputTokens + out.Usage.OutputTokens,
		},
	}, nil
}
