package provider

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
)

type ToolCallDelta struct {
	Index     int
	ID        string
	Type      string
	Name      string
	Arguments string
}

type ChatDelta struct {
	Content      string
	Reasoning    string
	FinishReason string
	Usage        *Usage
	ToolCalls    []ToolCallDelta
	ID           string
	Model        string
}

func (c *Client) ChatStream(ctx context.Context, model string, messages []Message, tools []Tool, opts ChatOptions, onDelta func(ChatDelta)) error {
	return c.chatStream(ctx, model, messages, tools, opts, onDelta)
}

func (c *Client) ChatStreamResponse(ctx context.Context, model string, messages []Message, tools []Tool, opts ChatOptions, onText func(string)) (*ChatResponse, error) {

	if err := validateOutgoingParts(model, messages); err != nil {
		return nil, err
	}
	opts.IncludeUsage = true
	out := &ChatResponse{}
	var content strings.Builder
	var reasoning strings.Builder
	calls := make(map[int]*ToolCall)
	finish := ""
	haveChoice := false
	err := c.chatStream(ctx, model, messages, tools, opts, func(d ChatDelta) {
		if d.ID != "" {
			out.ID = d.ID
		}
		if d.Model != "" {
			out.Model = d.Model
		}
		if d.Reasoning != "" {
			reasoning.WriteString(d.Reasoning)
		}
		if d.Content != "" {
			content.WriteString(d.Content)
			haveChoice = true
			if onText != nil {
				onText(d.Content)
			}
		}
		if len(d.ToolCalls) > 0 {
			haveChoice = true
			for _, fragment := range d.ToolCalls {
				call := calls[fragment.Index]
				if call == nil {
					call = &ToolCall{}
					calls[fragment.Index] = call
				}
				if fragment.ID != "" {
					call.ID = fragment.ID
				}
				if fragment.Type != "" {
					call.Type = fragment.Type
				}

				if fragment.Name != "" && fragment.Name != call.Function.Name {
					call.Function.Name += fragment.Name
				}
				call.Function.Arguments += fragment.Arguments
			}
		}
		if d.FinishReason != "" {
			finish = d.FinishReason
			haveChoice = true
		}
		if d.Usage != nil {
			out.Usage = *d.Usage
		}
	})
	if err != nil {
		return nil, err
	}
	if !haveChoice {

		return nil, fmt.Errorf("provider returned no choices")
	}
	indices := make([]int, 0, len(calls))
	for index := range calls {
		indices = append(indices, index)
	}
	sort.Ints(indices)
	toolCalls := make([]ToolCall, 0, len(indices))
	for _, index := range indices {
		call := calls[index]
		if call.Type == "" {
			call.Type = "function"
		}
		toolCalls = append(toolCalls, *call)
	}
	message := Message{Role: RoleAssistant, Content: content.String(), Reasoning: reasoning.String()}
	if len(toolCalls) > 0 {
		message.ToolCalls = toolCalls
	}
	out.Choices = []Choice{{Index: 0, Message: message, FinishReason: finish}}
	return out, nil
}

func (c *Client) chatStream(ctx context.Context, model string, messages []Message, tools []Tool, opts ChatOptions, onDelta func(ChatDelta)) error {
	attempts := c.ring.count()
	if attempts < 1 {
		attempts = 1
	}
	var lastErr error
keyAttempts:
	for attempt := 0; attempt < attempts; attempt++ {
		for {
			payload, err := c.buildPayload(model, messages, tools, opts, true)
			if err != nil {
				return err
			}
			req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL+"/chat/completions", bytes.NewReader(payload))
			if err != nil {
				return fmt.Errorf("build request: %w", err)
			}
			req.Header.Set("Content-Type", "application/json")
			req.Header.Set("Accept", "text/event-stream")
			c.setCompatibilityHeaders(req)
			if key := c.currentKey(); key != "" {
				req.Header.Set("Authorization", "Bearer "+key)
			}
			resp, err := c.HTTP.Do(req)
			if err != nil {
				return requestError(ctx, "request failed", err)
			}
			if resp.StatusCode < 200 || resp.StatusCode >= 300 {
				b, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
				resp.Body.Close()
				if adaptStatus(resp.StatusCode) && c.applyErrorAdaptation(string(b)) {
					continue
				}
				lastErr = statusError(resp.StatusCode, string(b))
				if retryableKeyStatus(resp.StatusCode) && attempt+1 < attempts && c.rotateKey(resp.StatusCode) {
					continue keyAttempts
				}
				return keyError(lastErr, attempt+1)
			}

			scanErr := c.scanStream(ctx, resp, onDelta)
			resp.Body.Close()
			return scanErr
		}
	}
	return keyError(lastErr, attempts)
}

func (c *Client) scanStream(ctx context.Context, resp *http.Response, onDelta func(ChatDelta)) error {
	sc := bufio.NewScanner(resp.Body)
	sc.Buffer(make([]byte, 0, 64*1024), 4<<20)
	for sc.Scan() {
		if err := ctx.Err(); err != nil {
			return err
		}
		line := strings.TrimSpace(sc.Text())
		if !strings.HasPrefix(line, "data:") {
			continue
		}
		data := strings.TrimSpace(strings.TrimPrefix(line, "data:"))
		if data == "" {
			continue
		}
		if data == "[DONE]" {
			break
		}
		var chunk struct {
			ID      string `json:"id"`
			Model   string `json:"model"`
			Choices []struct {
				Delta struct {
					Content          string `json:"content"`
					ReasoningContent string `json:"reasoning_content"`
					Reasoning        string `json:"reasoning"`
					ToolCalls        []struct {
						Index    int    `json:"index"`
						ID       string `json:"id"`
						Type     string `json:"type"`
						Function struct {
							Name      string `json:"name"`
							Arguments string `json:"arguments"`
						} `json:"function"`
					} `json:"tool_calls"`
				} `json:"delta"`
				FinishReason string `json:"finish_reason"`
			} `json:"choices"`
			Usage *Usage `json:"usage"`
		}
		if err := json.Unmarshal([]byte(data), &chunk); err != nil {
			continue
		}
		if onDelta == nil {
			continue
		}
		if chunk.ID != "" || chunk.Model != "" {
			onDelta(ChatDelta{ID: chunk.ID, Model: chunk.Model})
		}
		if len(chunk.Choices) > 0 {
			choice := chunk.Choices[0]
			if choice.Delta.ReasoningContent != "" {
				onDelta(ChatDelta{Reasoning: choice.Delta.ReasoningContent})
			} else if choice.Delta.Reasoning != "" {
				onDelta(ChatDelta{Reasoning: choice.Delta.Reasoning})
			}
			if choice.Delta.Content != "" {
				onDelta(ChatDelta{Content: choice.Delta.Content})
			}
			if len(choice.Delta.ToolCalls) > 0 {
				fragments := make([]ToolCallDelta, 0, len(choice.Delta.ToolCalls))
				for _, call := range choice.Delta.ToolCalls {
					fragments = append(fragments, ToolCallDelta{
						Index:     call.Index,
						ID:        call.ID,
						Type:      call.Type,
						Name:      call.Function.Name,
						Arguments: call.Function.Arguments,
					})
				}
				onDelta(ChatDelta{ToolCalls: fragments})
			}
			if choice.FinishReason != "" {
				onDelta(ChatDelta{FinishReason: choice.FinishReason})
			}
		}
		if chunk.Usage != nil {
			onDelta(ChatDelta{Usage: chunk.Usage})
		}
	}

	if err := ctx.Err(); err != nil {
		return err
	}
	if err := sc.Err(); err != nil {
		if errors.Is(err, bufio.ErrTooLong) {
			return fmt.Errorf("read response: %w", err)
		}
		return requestError(ctx, "read response", err)
	}
	return nil
}
