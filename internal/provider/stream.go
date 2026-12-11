package provider

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"sort"
	"strings"
)

// ToolCallDelta is one streamed fragment of a tool call. Arguments arrive in
// pieces that must be concatenated per index.
type ToolCallDelta struct {
	Index     int
	ID        string
	Type      string
	Name      string
	Arguments string
}

// ChatDelta is one streamed increment: content text, a finish reason, a tool
// call fragment, or a final usage report.
type ChatDelta struct {
	Content      string
	FinishReason string
	Usage        *Usage
	ToolCalls    []ToolCallDelta
	ID           string
	Model        string
}

// ChatStream sends the conversation with SSE streaming and calls onDelta for each
// increment and for the final usage chunk (when IncludeUsage is set). It is a
// separate interface from Chat/Completer so callers opt in.
func (c *Client) ChatStream(ctx context.Context, model string, messages []Message, tools []Tool, opts ChatOptions, onDelta func(ChatDelta)) error {
	return c.chatStream(ctx, model, messages, tools, opts, onDelta)
}

// ChatStreamResponse streams the conversation and accumulates a complete
// response equal in shape to ChatWithOptions: the full content, tool calls
// assembled from their fragments, the finish reason and usage. onText receives
// every non-empty content delta as it arrives.
func (c *Client) ChatStreamResponse(ctx context.Context, model string, messages []Message, tools []Tool, opts ChatOptions, onText func(string)) (*ChatResponse, error) {
	// Same request checks as ChatWithOptions (image parts the model cannot take).
	if err := validateOutgoingParts(model, messages); err != nil {
		return nil, err
	}
	opts.IncludeUsage = true
	out := &ChatResponse{}
	var content strings.Builder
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
				// Some OpenAI-compatible servers repeat the full name in every
				// fragment; only a different piece extends it.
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
		// Same contract as ChatWithOptions: callers may index Choices[0].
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
	message := Message{Role: RoleAssistant, Content: content.String()}
	if len(toolCalls) > 0 {
		message.ToolCalls = toolCalls
	}
	out.Choices = []Choice{{Index: 0, Message: message, FinishReason: finish}}
	return out, nil
}

func (c *Client) chatStream(ctx context.Context, model string, messages []Message, tools []Tool, opts ChatOptions, onDelta func(ChatDelta)) error {
	body := ChatRequest{
		Model:           model,
		Messages:        messages,
		Tools:           tools,
		Stream:          true,
		ReasoningEffort: opts.Effort,
		StreamOptions:   &StreamOptions{IncludeUsage: opts.IncludeUsage},
	}
	payload, err := json.Marshal(body)
	if err != nil {
		return fmt.Errorf("marshal request: %w", err)
	}
	attempts := c.ring.count()
	if attempts < 1 {
		attempts = 1
	}
	var lastErr error
	for attempt := 0; attempt < attempts; attempt++ {
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.BaseURL+"/chat/completions", bytes.NewReader(payload))
		if err != nil {
			return fmt.Errorf("build request: %w", err)
		}
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Accept", "text/event-stream")
		if key := c.currentKey(); key != "" {
			req.Header.Set("Authorization", "Bearer "+key)
		}
		resp, err := c.HTTP.Do(req)
		if err != nil {
			return fmt.Errorf("request failed: %w", err)
		}
		if resp.StatusCode < 200 || resp.StatusCode >= 300 {
			b, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
			resp.Body.Close()
			lastErr = statusError(resp.StatusCode, string(b))
			if retryableKeyStatus(resp.StatusCode) && attempt+1 < attempts && c.rotateKey(resp.StatusCode) {
				continue
			}
			return keyError(lastErr, attempt+1)
		}
		defer resp.Body.Close()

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
						Content   string `json:"content"`
						ToolCalls []struct {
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
				continue // ignore malformed keepalive/partial lines
			}
			if onDelta == nil {
				continue
			}
			if chunk.ID != "" || chunk.Model != "" {
				onDelta(ChatDelta{ID: chunk.ID, Model: chunk.Model})
			}
			if len(chunk.Choices) > 0 {
				choice := chunk.Choices[0]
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
		// A cancelled request closes the body, which usually surfaces as a scanner
		// error. Prefer the context error so callers see an abort, not a read failure.
		if err := ctx.Err(); err != nil {
			return err
		}
		return sc.Err()
	}
	return keyError(lastErr, attempts)
}
