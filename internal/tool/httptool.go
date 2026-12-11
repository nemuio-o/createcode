package tool

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"strings"

	"github.com/nemuio-o/createcode/internal/toolsconf"
)

const (
	httpToolMaxResponse = 1 << 20
	httpToolMaxOutput   = 100 << 10
)

// HTTPTool is a user-defined HTTP endpoint exposed as a tool. ToolName and Desc
// exist because Name and Description are Tool methods.
type HTTPTool struct {
	ToolName      string
	Desc          string
	Params        json.RawMessage
	Method        string
	URL           string
	Body          string
	Query         map[string]string
	Headers       map[string]string
	AllowDomains  []string
	NeedsApproval bool
	AllowPrivate  bool
}

// NewHTTPTool builds a tool from a validated config entry. Tools require
// approval unless the config explicitly sets requiresApproval to false.
func NewHTTPTool(tc toolsconf.ToolConfig) HTTPTool {
	approval := true
	if tc.RequiresApproval != nil {
		approval = *tc.RequiresApproval
	}
	return HTTPTool{
		ToolName:      tc.Name,
		Desc:          tc.Description,
		Params:        tc.Parameters,
		Method:        tc.Method,
		URL:           tc.URL,
		Body:          tc.Body,
		Query:         tc.Query,
		Headers:       tc.Headers,
		AllowDomains:  tc.AllowDomains,
		NeedsApproval: approval,
	}
}

func (t HTTPTool) Name() string                { return t.ToolName }
func (t HTTPTool) Description() string         { return t.Desc }
func (t HTTPTool) RequiresApproval() bool      { return t.NeedsApproval }
func (t HTTPTool) Parameters() json.RawMessage { return t.Params }

func (t HTTPTool) Run(ctx context.Context, raw json.RawMessage) (Result, error) {
	values, err := t.paramValues(raw)
	if err != nil {
		return Result{}, err
	}
	call := toolsconf.HTTPCall{
		Method:       t.Method,
		URL:          t.URL,
		Body:         t.Body,
		Query:        t.Query,
		Headers:      t.Headers,
		AllowDomains: t.AllowDomains,
		AllowPrivate: t.AllowPrivate,
	}
	req, err := call.Request(ctx, values)
	if err != nil {
		return Result{}, err
	}
	resp, err := SafeHTTPClient(t.AllowPrivate).Do(req)
	if err != nil {
		return Result{}, err
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return Result{}, fmt.Errorf("%s returned HTTP %d", t.ToolName, resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, httpToolMaxResponse+1))
	if err != nil {
		return Result{}, err
	}
	if len(body) > httpToolMaxResponse {
		body = body[:httpToolMaxResponse]
	}
	if len(body) > httpToolMaxOutput {
		body = body[:httpToolMaxOutput]
	}
	return Result{Title: t.ToolName, Output: string(body)}, nil
}

func (t HTTPTool) paramValues(raw json.RawMessage) (map[string]string, error) {
	values := map[string]string{}
	if len(raw) > 0 && string(raw) != "null" {
		var args map[string]json.RawMessage
		if err := json.Unmarshal(raw, &args); err != nil {
			return nil, err
		}
		for key, value := range args {
			var s string
			if err := json.Unmarshal(value, &s); err == nil {
				values[key] = s
			} else {
				values[key] = string(value)
			}
		}
	}
	var schema struct {
		Required []string `json:"required"`
	}
	_ = json.Unmarshal(t.Params, &schema)
	for _, name := range schema.Required {
		if strings.TrimSpace(values[name]) == "" {
			return nil, fmt.Errorf("missing required parameter %q", name)
		}
	}
	return values, nil
}
