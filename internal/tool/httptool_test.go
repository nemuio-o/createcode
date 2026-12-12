package tool

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/nemuio-o/createcode/internal/toolsconf"
)

func httpToolParams(t *testing.T, v any) json.RawMessage {
	t.Helper()
	data, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestHTTPToolGETSubstitution(t *testing.T) {
	var gotPath, gotQuery string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotQuery = r.URL.Query().Get("q")
		_, _ = w.Write([]byte("found"))
	}))
	defer srv.Close()

	tool := HTTPTool{
		ToolName:     "lookup",
		Desc:         "Look up.",
		Params:       httpToolParams(t, map[string]any{"type": "object", "properties": map[string]any{"id": map[string]any{"type": "string"}, "q": map[string]any{"type": "string"}}, "required": []string{"id", "q"}}),
		URL:          srv.URL + "/item/{{id}}",
		Query:        map[string]string{"q": "{{q}}"},
		AllowPrivate: true,
	}
	res, err := tool.Run(context.Background(), mustJSON(t, map[string]string{"id": "42", "q": "x&y"}))
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if res.Output != "found" {
		t.Errorf("Output = %q, want found", res.Output)
	}
	if gotPath != "/item/42" {
		t.Errorf("path = %q, want /item/42", gotPath)
	}
	if gotQuery != "x&y" {
		t.Errorf("query = %q, want x&y", gotQuery)
	}
}

func TestHTTPToolPOSTBodyEscaping(t *testing.T) {
	var raw string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		data, _ := io.ReadAll(r.Body)
		raw = string(data)
		_, _ = w.Write([]byte("ok"))
	}))
	defer srv.Close()

	tool := HTTPTool{
		ToolName:     "create",
		Desc:         "Create.",
		Params:       httpToolParams(t, map[string]any{"type": "object", "required": []string{"text"}}),
		Method:       http.MethodPost,
		URL:          srv.URL + "/create",
		Body:         `{"text":"{{text}}"}`,
		AllowPrivate: true,
	}
	text := "he said \"hi\"\nbye"
	if _, err := tool.Run(context.Background(), mustJSON(t, map[string]string{"text": text})); err != nil {
		t.Fatalf("Run: %v", err)
	}
	if !strings.Contains(raw, `\"hi\"`) || !strings.Contains(raw, `\n`) {
		t.Fatalf("body not JSON-escaped: %q", raw)
	}
	var body struct {
		Text string `json:"text"`
	}
	if err := json.Unmarshal([]byte(raw), &body); err != nil {
		t.Fatalf("body invalid JSON: %v", err)
	}
	if body.Text != text {
		t.Errorf("text = %q, want %q", body.Text, text)
	}
}

func TestHTTPToolRequiresApproval(t *testing.T) {
	no := false
	yes := true
	cases := []struct {
		in   *bool
		want bool
	}{
		{nil, true},
		{&no, false},
		{&yes, true},
	}
	for _, c := range cases {
		got := NewHTTPTool(toolsconf.ToolConfig{Name: "x", RequiresApproval: c.in})
		if got.RequiresApproval() != c.want {
			t.Errorf("RequiresApproval(%v) = %v, want %v", c.in, got.RequiresApproval(), c.want)
		}
	}
	if (HTTPTool{}).RequiresApproval() {
		t.Error("zero HTTPTool should not require approval")
	}
}

func TestHTTPToolNon2xxRedacts(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("X-Secret", "header-secret")
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte("body-secret"))
	}))
	defer srv.Close()

	tool := HTTPTool{
		ToolName:     "fail",
		Desc:         "Fail.",
		Params:       httpToolParams(t, map[string]any{"type": "object"}),
		URL:          srv.URL + "/fail",
		Headers:      map[string]string{"Authorization": "Bearer tool-secret"},
		AllowPrivate: true,
	}
	_, err := tool.Run(context.Background(), nil)
	if err == nil {
		t.Fatal("Run = nil error, want status error")
	}
	msg := err.Error()
	if !strings.Contains(msg, "500") {
		t.Errorf("error = %q, want status", msg)
	}
	for _, secret := range []string{"tool-secret", "header-secret", "body-secret"} {
		if strings.Contains(msg, secret) {
			t.Errorf("error leaked %q: %q", secret, msg)
		}
	}
}

func TestHTTPToolOutputCaps(t *testing.T) {
	payload := strings.Repeat("a", 2<<20)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(payload))
	}))
	defer srv.Close()

	tool := HTTPTool{
		ToolName:     "big",
		Desc:         "Big.",
		Params:       httpToolParams(t, map[string]any{"type": "object"}),
		URL:          srv.URL + "/big",
		AllowPrivate: true,
	}
	res, err := tool.Run(context.Background(), nil)
	if err != nil {
		t.Fatalf("Run: %v", err)
	}
	if len(res.Output) != httpToolMaxOutput {
		t.Errorf("Output length = %d, want %d", len(res.Output), httpToolMaxOutput)
	}
	if strings.Contains(res.Output, "a") == false {
		t.Error("Output lost payload")
	}
}

func TestHTTPToolAllowDomainsRejection(t *testing.T) {
	var hits int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		atomic.AddInt32(&hits, 1)
		_, _ = w.Write([]byte("ok"))
	}))
	defer srv.Close()

	tool := HTTPTool{
		ToolName:     "guarded",
		Desc:         "Guarded.",
		Params:       httpToolParams(t, map[string]any{"type": "object"}),
		URL:          srv.URL + "/x",
		AllowDomains: []string{"example.com"},
		AllowPrivate: true,
	}
	if _, err := tool.Run(context.Background(), nil); err == nil || !strings.Contains(err.Error(), "allowDomains") {
		t.Fatalf("err = %v, want allowDomains rejection", err)
	}
	if atomic.LoadInt32(&hits) != 0 {
		t.Fatalf("server received %d requests, want 0", hits)
	}
}

func TestHTTPToolLoopbackRejection(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte("ok"))
	}))
	defer srv.Close()

	tool := HTTPTool{
		ToolName: "local",
		Desc:     "Local.",
		Params:   httpToolParams(t, map[string]any{"type": "object"}),
		URL:      srv.URL + "/x",
	}
	_, err := tool.Run(context.Background(), nil)
	if err == nil || !strings.Contains(err.Error(), "non-public") {
		t.Fatalf("err = %v, want non-public rejection", err)
	}
}

func TestHTTPToolMissingRequiredParam(t *testing.T) {
	tool := HTTPTool{
		ToolName: "required",
		Desc:     "Required.",
		Params:   httpToolParams(t, map[string]any{"type": "object", "required": []string{"id"}}),
		URL:      "https://example.com/{{id}}",
	}
	_, err := tool.Run(context.Background(), json.RawMessage(`{}`))
	if err == nil || !strings.Contains(err.Error(), `missing required parameter "id"`) {
		t.Fatalf("err = %v, want missing parameter", err)
	}
}

func TestHTTPToolInterface(t *testing.T) {
	tool := HTTPTool{ToolName: "named", Desc: "described", Params: json.RawMessage(`{"type":"object"}`)}
	var _ Tool = tool
	if tool.Name() != "named" || tool.Description() != "described" {
		t.Fatalf("Name/Description = %q/%q", tool.Name(), tool.Description())
	}
}
