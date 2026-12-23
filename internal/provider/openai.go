package provider

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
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

	Reasoning string `json:"-"`

	Meta       *MessageMeta `json:"-"`
	ToolCalls  []ToolCall   `json:"tool_calls,omitempty"`
	ToolCallID string       `json:"tool_call_id,omitempty"`
	Name       string       `json:"name,omitempty"`

	includeReasoningContent bool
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

type StreamOptions struct {
	IncludeUsage bool `json:"include_usage"`
}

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

type Client struct {
	BaseURL  string
	APIKey   string
	APIKeys  []string
	Provider string
	HTTP     *http.Client

	ring keyRing

	mu                   sync.Mutex
	opencodeSession      string
	commandcodeSession   string
	dropReasoningEffort  bool
	dropStreamOptions    bool
	sendReasoningContent bool
}

func New(baseURL, apiKey string) *Client {
	return NewWithKeys(baseURL, envKeys(apiKey))
}

func NewWithKeys(baseURL string, keys []string) *Client {
	keys = normalizeKeys(keys)
	apiKey := ""
	if len(keys) > 0 {
		apiKey = keys[0]
	}
	provider := providerNameForBaseURL(baseURL)
	session := ""
	if isOpenCodeHost(baseURL) {
		var buf [16]byte
		if _, err := rand.Read(buf[:]); err == nil {
			session = hex.EncodeToString(buf[:])
		} else {
			session = fmt.Sprintf("%x", time.Now().UnixNano())
		}
	}
	return &Client{
		BaseURL:            strings.TrimRight(baseURL, "/"),
		APIKey:             apiKey,
		APIKeys:            keys,
		Provider:           provider,
		HTTP:               newHTTPClient(),
		ring:               newKeyRing(provider, keys),
		opencodeSession:    session,
		commandcodeSession: commandCodeSessionFor(baseURL),
	}
}

func isOpenCodeHost(raw string) bool {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Hostname() == "" {
		return false
	}
	host := strings.ToLower(u.Hostname())
	return host == "opencode.ai" || strings.HasSuffix(host, ".opencode.ai")
}

func (c *Client) setCompatibilityHeaders(req *http.Request) {
	if c.opencodeSession != "" {
		req.Header.Set("x-opencode-session", c.opencodeSession)
	}
	setCommandCodeSession(req, c.commandcodeSession)
}

func (c *Client) adaptationState() (dropReasoningEffort, dropStreamOptions, sendReasoningContent bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.dropReasoningEffort, c.dropStreamOptions, c.sendReasoningContent
}

func (c *Client) applyErrorAdaptation(body string) bool {
	lower := strings.ToLower(body)
	c.mu.Lock()
	defer c.mu.Unlock()
	changed := false
	if !c.dropReasoningEffort && (strings.Contains(lower, "reasoning_effort") || strings.Contains(lower, "reasoning effort")) {
		c.dropReasoningEffort = true
		changed = true
	}
	if !c.dropStreamOptions && strings.Contains(lower, "stream_options") {
		c.dropStreamOptions = true
		changed = true
	}
	if !c.sendReasoningContent && strings.Contains(lower, "reasoning_content") {
		c.sendReasoningContent = true
		changed = true
	}
	return changed
}

func (c *Client) buildPayload(model string, messages []Message, tools []Tool, opts ChatOptions, stream bool) ([]byte, error) {
	dropReasoningEffort, dropStreamOptions, sendReasoningContent := c.adaptationState()
	outgoing := messages
	if sendReasoningContent {
		outgoing = make([]Message, len(messages))
		copy(outgoing, messages)
		for i := range outgoing {
			if outgoing[i].Role == RoleAssistant {
				outgoing[i].includeReasoningContent = true
			}
		}
	}
	body := ChatRequest{Model: model, Messages: outgoing, Tools: tools}
	if !dropReasoningEffort {
		body.ReasoningEffort = opts.Effort
	}
	if stream {
		body.Stream = true
		if !dropStreamOptions {
			body.StreamOptions = &StreamOptions{IncludeUsage: opts.IncludeUsage}
		}
	}
	payload, err := json.Marshal(body)
	if err != nil {
		return nil, fmt.Errorf("marshal request: %w", err)
	}
	return payload, nil
}

func adaptStatus(code int) bool {
	return code == http.StatusBadRequest || code == http.StatusUnprocessableEntity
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

var ErrRateLimited = errors.New("provider rate limited")

func statusError(code int, detail string) error {
	detail = strings.TrimSpace(detail)
	var err error
	if detail == "" {
		err = fmt.Errorf("provider returned %d", code)
	} else {
		err = fmt.Errorf("provider returned %d: %s", code, detail)
	}
	if code == http.StatusTooManyRequests {
		err = fmt.Errorf("%w: %w", ErrRateLimited, err)
	}
	if transientStatus(code) {
		return Transient(err)
	}
	return err
}

func (c *Client) Ping(ctx context.Context) error {
	ctx, cancel := context.WithTimeout(ctx, 120*time.Second)
	defer cancel()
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

func (c *Client) Chat(ctx context.Context, model string, messages []Message, tools []Tool) (*ChatResponse, error) {
	return c.ChatWithOptions(ctx, model, messages, tools, ChatOptions{})
}

func (c *Client) ChatWithOptions(ctx context.Context, model string, messages []Message, tools []Tool, opts ChatOptions) (*ChatResponse, error) {
	if err := validateOutgoingParts(model, messages); err != nil {
		return nil, err
	}
	attempts := c.ring.count()
	if attempts < 1 {
		attempts = 1
	}
	var lastErr error
keyAttempts:
	for attempt := 0; attempt < attempts; attempt++ {
		for {
			payload, err := c.buildPayload(model, messages, tools, opts, false)
			if err != nil {
				return nil, err
			}
			req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL+"/chat/completions", bytes.NewReader(payload))
			if err != nil {
				return nil, fmt.Errorf("build request: %w", err)
			}
			req.Header.Set("Content-Type", "application/json")
			c.setCompatibilityHeaders(req)
			if key := c.currentKey(); key != "" {
				req.Header.Set("Authorization", "Bearer "+key)
			}

			resp, err := c.HTTP.Do(req)
			if err != nil {
				return nil, requestError(ctx, "request failed", err)
			}

			body, readErr := io.ReadAll(io.LimitReader(resp.Body, 32<<20))
			resp.Body.Close()
			if readErr != nil {
				return nil, requestError(ctx, "read response", readErr)
			}
			if resp.StatusCode < 200 || resp.StatusCode >= 300 {
				if adaptStatus(resp.StatusCode) && c.applyErrorAdaptation(string(body)) {
					continue
				}
				lastErr = statusError(resp.StatusCode, string(body))
				if retryableKeyStatus(resp.StatusCode) && attempt+1 < attempts && c.rotateKey(resp.StatusCode) {
					continue keyAttempts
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
	}
	return nil, keyError(lastErr, attempts)
}
