// Package provider implements a minimal OpenAI-compatible chat client
// (POST {baseURL}/chat/completions). It is intentionally small and depends only
// on the standard library.
package provider

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

type Role string

const (
	RoleSystem    Role = "system"
	RoleUser      Role = "user"
	RoleAssistant Role = "assistant"
)

type Message struct {
	Role        Role          `json:"role"`
	Content     string        `json:"content"`
	Parts       []ContentPart `json:"-"`
	Attachments []string      `json:"-"`
	// Meta is server-side bookkeeping about this message. It is never sent to a
	// model provider (the custom MarshalJSON in content.go omits it too).
	Meta       *MessageMeta `json:"-"`
	ToolCalls  []ToolCall   `json:"tool_calls,omitempty"`
	ToolCallID string       `json:"tool_call_id,omitempty"`
	Name       string       `json:"name,omitempty"`
}

type ToolCall struct {
	ID       string       `json:"id"`
	Type     string       `json:"type"`
	Function FunctionCall `json:"function"`
}

type FunctionCall struct {
	Name      string `json:"name"`
	Arguments string `json:"arguments"`
}

// Tool is an OpenAI-compatible function tool definition.
type Tool struct {
	Type     string       `json:"type"`
	Function ToolFunction `json:"function"`
}

type ToolFunction struct {
	Name        string          `json:"name"`
	Description string          `json:"description"`
	Parameters  json.RawMessage `json:"parameters"`
}

const RoleTool Role = "tool"

type ChatRequest struct {
	Model           string         `json:"model"`
	Messages        []Message      `json:"messages"`
	Tools           []Tool         `json:"tools,omitempty"`
	Stream          bool           `json:"stream,omitempty"`
	ReasoningEffort string         `json:"reasoning_effort,omitempty"`
	StreamOptions   *StreamOptions `json:"stream_options,omitempty"`
}

// StreamOptions controls streaming extras; include_usage makes the provider send
// a final usage chunk.
type StreamOptions struct {
	IncludeUsage bool `json:"include_usage"`
}

// ChatOptions tune a provider call. Effort is an optional reasoning-effort hint
// (low/medium/high); an empty Effort is omitted (fail-open).
type ChatOptions struct {
	Effort       string
	IncludeUsage bool
}

type Choice struct {
	Index        int     `json:"index"`
	Message      Message `json:"message"`
	FinishReason string  `json:"finish_reason"`
}

type ChatResponse struct {
	ID      string   `json:"id"`
	Model   string   `json:"model"`
	Choices []Choice `json:"choices"`
	Usage   Usage    `json:"usage"`
}

type Usage struct {
	PromptTokens     int `json:"prompt_tokens"`
	CompletionTokens int `json:"completion_tokens"`
	TotalTokens      int `json:"total_tokens"`
}

// Client talks to an OpenAI-compatible endpoint.
type Client struct {
	BaseURL  string
	APIKey   string
	APIKeys  []string
	Provider string
	HTTP     *http.Client

	ring keyRing
}

func New(baseURL, apiKey string) *Client {
	return NewWithKeys(baseURL, envKeys(apiKey))
}

// NewWithKeys builds a client for an explicit, ordered key pool.
func NewWithKeys(baseURL string, keys []string) *Client {
	keys = normalizeKeys(keys)
	apiKey := ""
	if len(keys) > 0 {
		apiKey = keys[0]
	}
	provider := providerNameForBaseURL(baseURL)
	return &Client{
		BaseURL:  strings.TrimRight(baseURL, "/"),
		APIKey:   apiKey,
		APIKeys:  keys,
		Provider: provider,
		HTTP:     &http.Client{Timeout: 120 * time.Second},
		ring:     newKeyRing(provider, keys),
	}
}

func splitKeys(raw string) []string {
	out := []string{}
	for _, part := range strings.FieldsFunc(raw, func(r rune) bool { return r == ',' || r == ';' || r == '\n' }) {
		if key := strings.TrimSpace(part); key != "" {
			out = append(out, key)
		}
	}
	return out
}

func (c *Client) currentKey() string {
	return c.ring.current()
}

func (c *Client) rotateKey(reason int) bool {
	return c.ring.rotate(reason)
}

func retryableKeyStatus(code int) bool {
	return code == http.StatusUnauthorized || code == http.StatusForbidden ||
		code == http.StatusTooManyRequests || code == http.StatusPaymentRequired
}

// ErrRateLimited marks a provider response that asked the client to slow down.
// The HTTP detail is kept in the wrapping error so callers can apply a
// rate-limit backoff without losing the provider's message.
var ErrRateLimited = errors.New("provider rate limited")

// statusError builds the common non-2xx error and tags 429 responses so retry
// loops can distinguish a rate-limit wait from an ordinary failure.
func statusError(code int, detail string) error {
	detail = strings.TrimSpace(detail)
	var err error
	if detail == "" {
		err = fmt.Errorf("provider returned %d", code)
	} else {
		err = fmt.Errorf("provider returned %d: %s", code, detail)
	}
	if code == http.StatusTooManyRequests {
		return fmt.Errorf("%w: %w", ErrRateLimited, err)
	}
	return err
}

// Ping checks that the endpoint is reachable and the key is accepted.
func (c *Client) Ping(ctx context.Context) error {
	attempts := c.ring.count()
	if attempts < 1 {
		attempts = 1
	}
	var lastErr error
	for attempt := 0; attempt < attempts; attempt++ {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.BaseURL+"/models", nil)
		if err != nil {
			return err
		}
		if key := c.currentKey(); key != "" {
			req.Header.Set("Authorization", "Bearer "+key)
		}
		resp, err := c.HTTP.Do(req)
		if err != nil {
			return err
		}
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 1<<20))
		resp.Body.Close()
		if resp.StatusCode >= 200 && resp.StatusCode < 300 {
			return nil
		}
		lastErr = statusError(resp.StatusCode, "")
		if retryableKeyStatus(resp.StatusCode) && attempt+1 < attempts && c.rotateKey(resp.StatusCode) {
			continue
		}
		return keyError(lastErr, attempt+1)
	}
	return keyError(lastErr, attempts)
}

// Chat sends the conversation (with optional tools) and returns the first completion.
func (c *Client) Chat(ctx context.Context, model string, messages []Message, tools []Tool) (*ChatResponse, error) {
	return c.ChatWithOptions(ctx, model, messages, tools, ChatOptions{})
}

// ChatWithOptions is Chat with effort and stream options. An empty Effort is
// omitted so unknown providers/clients are unaffected (fail-open).
func (c *Client) ChatWithOptions(ctx context.Context, model string, messages []Message, tools []Tool, opts ChatOptions) (*ChatResponse, error) {
	if err := validateOutgoingParts(model, messages); err != nil {
		return nil, err
	}
	payload, err := json.Marshal(ChatRequest{Model: model, Messages: messages, Tools: tools, ReasoningEffort: opts.Effort})
	if err != nil {
		return nil, fmt.Errorf("marshal request: %w", err)
	}
	attempts := c.ring.count()
	if attempts < 1 {
		attempts = 1
	}
	var lastErr error
	for attempt := 0; attempt < attempts; attempt++ {
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL+"/chat/completions", bytes.NewReader(payload))
		if err != nil {
			return nil, fmt.Errorf("build request: %w", err)
		}
		req.Header.Set("Content-Type", "application/json")
		if key := c.currentKey(); key != "" {
			req.Header.Set("Authorization", "Bearer "+key)
		}

		resp, err := c.HTTP.Do(req)
		if err != nil {
			return nil, fmt.Errorf("request failed: %w", err)
		}

		body, readErr := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
		resp.Body.Close()
		if readErr != nil {
			return nil, fmt.Errorf("read response: %w", readErr)
		}
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			lastErr = statusError(resp.StatusCode, string(body))
			if retryableKeyStatus(resp.StatusCode) && attempt+1 < attempts && c.rotateKey(resp.StatusCode) {
				continue
			}
			return nil, keyError(lastErr, attempt+1)
		}

		var out ChatResponse
		if err := json.Unmarshal(body, &out); err != nil {
			return nil, fmt.Errorf("decode response: %w", err)
		}
		if len(out.Choices) == 0 {
			return nil, fmt.Errorf("provider returned no choices")
		}
		return &out, nil
	}
	return nil, keyError(lastErr, attempts)
}
