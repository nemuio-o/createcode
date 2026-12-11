package mcp

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"path"
	"strings"
	"unicode/utf8"
)

const (
	// URIAgents and URIModels are the static resources this server publishes.
	URIAgents = "createcode://agents"
	URIModels = "createcode://models"
)

// ErrResourceNotFound marks a URI or prompt that does not exist.
var ErrResourceNotFound = errors.New("mcp resource not found")

// ErrInvalidURI marks a resource URI that cannot address content, including a
// path traversal attempt.
var ErrInvalidURI = errors.New("invalid mcp resource URI")

// Resource is one concrete entry in resources/list.
type Resource struct {
	URI         string `json:"uri"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	MIMEType    string `json:"mimeType,omitempty"`
}

// ResourceContent is the text or binary blob returned by resources/read.
type ResourceContent struct {
	URI      string
	MIMEType string
	Text     string
	Blob     string
}

// PromptArgument describes one prompt placeholder.
type PromptArgument struct {
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	Required    bool   `json:"required"`
}

// Prompt is one entry in prompts/list. Render expands the definition's
// placeholders with the caller's arguments.
type Prompt struct {
	Name        string
	Description string
	Arguments   []PromptArgument
	Render      func(arguments map[string]string) string
}

// Publisher supplies the workspace-specific resources and prompts behind the
// JSON-RPC surface.
type Publisher interface {
	Sessions(ctx context.Context) ([]Resource, error)
	Agents(ctx context.Context) (any, error)
	Models(ctx context.Context) (any, error)
	Session(ctx context.Context, id string) (any, error)
	Messages(ctx context.Context, id string) (any, error)
	File(ctx context.Context, rel string) ([]byte, error)
	Prompts(ctx context.Context) ([]Prompt, error)
}

// RPCServer answers the read-only MCP resources and prompts methods over
// stateless Streamable HTTP.
type RPCServer struct {
	Publisher Publisher
	Version   string
}

// Request is one JSON-RPC request or notification.
type Request struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

func (r Request) hasID() bool {
	return len(r.ID) > 0 && string(r.ID) != "null"
}

// RPCError is the JSON-RPC error object.
type RPCError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    any    `json:"data,omitempty"`
}

// Response is one JSON-RPC success or error response.
type Response struct {
	JSONRPC string    `json:"jsonrpc"`
	ID      any       `json:"id"`
	Result  any       `json:"result,omitempty"`
	Error   *RPCError `json:"error,omitempty"`
}

type resourceTemplate struct {
	URITemplate string `json:"uriTemplate"`
	Name        string `json:"name"`
	Description string `json:"description,omitempty"`
	MIMEType    string `json:"mimeType,omitempty"`
}

// ServeHTTP handles one JSON-RPC request or notification.
func (s *RPCServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		w.Header().Set("Allow", http.MethodPost)
		http.Error(w, "use POST", http.StatusMethodNotAllowed)
		return
	}
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 1<<20))
	if err != nil {
		http.Error(w, "invalid body", http.StatusBadRequest)
		return
	}
	trimmed := bytes.TrimSpace(body)
	if len(trimmed) == 0 {
		writeRPC(w, nil, nil, &RPCError{Code: -32700, Message: "parse error"})
		return
	}
	if trimmed[0] == '[' {
		var batch []json.RawMessage
		if json.Unmarshal(trimmed, &batch) != nil {
			writeRPC(w, nil, nil, &RPCError{Code: -32700, Message: "parse error"})
			return
		}
		if len(batch) == 0 {
			writeRPC(w, nil, nil, &RPCError{Code: -32600, Message: "invalid request"})
			return
		}
		responses := make([]Response, 0, len(batch))
		for _, raw := range batch {
			response, ok := s.handleRaw(r.Context(), raw)
			if ok {
				responses = append(responses, response)
			}
		}
		if len(responses) == 0 {
			w.WriteHeader(http.StatusAccepted)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(responses)
		return
	}
	response, ok := s.handleRaw(r.Context(), trimmed)
	if !ok {
		w.WriteHeader(http.StatusAccepted)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(response)
}

func (s *RPCServer) handleRaw(ctx context.Context, raw json.RawMessage) (Response, bool) {
	var req Request
	if json.Unmarshal(raw, &req) != nil {
		return newRPCResponse(nil, nil, &RPCError{Code: -32700, Message: "parse error"}), true
	}
	if req.JSONRPC != "2.0" || req.Method == "" {
		return newRPCResponse(req.ID, nil, &RPCError{Code: -32600, Message: "invalid request"}), true
	}
	if !req.hasID() {
		return Response{}, false
	}
	result, rerr := s.dispatch(ctx, req.Method, req.Params)
	return newRPCResponse(req.ID, result, rerr), true
}

func newRPCResponse(id json.RawMessage, result any, rerr *RPCError) Response {
	var rawID any
	if len(id) > 0 && string(id) != "null" {
		rawID = id
	}
	return Response{JSONRPC: "2.0", ID: rawID, Result: result, Error: rerr}
}

func writeRPC(w http.ResponseWriter, id json.RawMessage, result any, rerr *RPCError) {
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(newRPCResponse(id, result, rerr))
}

func (s *RPCServer) dispatch(ctx context.Context, method string, raw json.RawMessage) (any, *RPCError) {
	switch method {
	case "initialize":
		var params struct {
			ProtocolVersion string `json:"protocolVersion"`
		}
		_ = json.Unmarshal(raw, &params)
		switch params.ProtocolVersion {
		case "2024-11-05", "2025-03-26", "2025-06-18":
		default:
			params.ProtocolVersion = "2024-11-05"
		}
		return map[string]any{
			"protocolVersion": params.ProtocolVersion,
			"capabilities": map[string]any{
				"resources": map[string]any{"subscribe": false, "listChanged": false},
				"prompts":   map[string]any{"listChanged": false},
			},
			"serverInfo": map[string]any{"name": "createcode", "version": s.Version},
		}, nil
	case "ping":
		return map[string]any{}, nil
	case "resources/list":
		resources, err := s.listResources(ctx)
		if err != nil {
			return nil, resourceError(err)
		}
		return map[string]any{"resources": resources}, nil
	case "resources/read":
		var params struct {
			URI string `json:"uri"`
		}
		if json.Unmarshal(raw, &params) != nil {
			return nil, &RPCError{Code: -32602, Message: "invalid params"}
		}
		if strings.TrimSpace(params.URI) == "" {
			return nil, &RPCError{Code: -32602, Message: "uri is required"}
		}
		content, err := s.readResource(ctx, params.URI)
		if err != nil {
			return nil, resourceError(err)
		}
		item := map[string]any{
			"uri":      content.URI,
			"mimeType": content.MIMEType,
		}
		if content.Blob != "" {
			item["blob"] = content.Blob
		} else {
			item["text"] = content.Text
		}
		return map[string]any{"contents": []map[string]any{item}}, nil
	case "resources/templates/list":
		return map[string]any{"resourceTemplates": []resourceTemplate{
			{
				URITemplate: "createcode://sessions/{id}",
				Name:        "Session",
				Description: "One session's metadata as JSON",
				MIMEType:    "application/json",
			},
			{
				URITemplate: "createcode://sessions/{id}/messages",
				Name:        "Session messages",
				Description: "One session's messages as JSON",
				MIMEType:    "application/json",
			},
			{
				URITemplate: "createcode://files/{path}",
				Name:        "Workspace file",
				Description: "A file inside the workspace",
				MIMEType:    "text/plain",
			},
		}}, nil
	case "prompts/list":
		prompts, err := s.listPrompts(ctx)
		if err != nil {
			return nil, resourceError(err)
		}
		return map[string]any{"prompts": prompts}, nil
	case "prompts/get":
		var params struct {
			Name      string            `json:"name"`
			Arguments map[string]string `json:"arguments"`
		}
		if json.Unmarshal(raw, &params) != nil {
			return nil, &RPCError{Code: -32602, Message: "invalid params"}
		}
		if strings.TrimSpace(params.Name) == "" {
			return nil, &RPCError{Code: -32602, Message: "name is required"}
		}
		return s.getPrompt(ctx, params.Name, params.Arguments)
	default:
		return nil, &RPCError{Code: -32601, Message: "method not found"}
	}
}

func resourceError(err error) *RPCError {
	if errors.Is(err, ErrResourceNotFound) || errors.Is(err, ErrInvalidURI) {
		return &RPCError{Code: -32602, Message: err.Error()}
	}
	return &RPCError{Code: -32603, Message: "resource unavailable"}
}

func (s *RPCServer) listResources(ctx context.Context) ([]Resource, error) {
	out := []Resource{
		{URI: URIAgents, Name: "Agent definitions", Description: "File, plugin, builtin and stored agent definitions", MIMEType: "application/json"},
		{URI: URIModels, Name: "Model catalog", Description: "Models exposed by CreateCode", MIMEType: "application/json"},
	}
	if s.Publisher == nil {
		return out, nil
	}
	sessions, err := s.Publisher.Sessions(ctx)
	if err != nil {
		return nil, err
	}
	return append(out, sessions...), nil
}

func (s *RPCServer) readResource(ctx context.Context, raw string) (ResourceContent, error) {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != "createcode" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return ResourceContent{}, fmt.Errorf("%w: %s", ErrInvalidURI, raw)
	}
	if s.Publisher == nil {
		return ResourceContent{}, ErrResourceNotFound
	}
	switch u.Host {
	case "agents":
		if u.Path != "" && u.Path != "/" {
			break
		}
		value, err := s.Publisher.Agents(ctx)
		return jsonResource(raw, value, err)
	case "models":
		if u.Path != "" && u.Path != "/" {
			break
		}
		value, err := s.Publisher.Models(ctx)
		return jsonResource(raw, value, err)
	case "sessions":
		parts := strings.Split(strings.TrimPrefix(u.Path, "/"), "/")
		switch {
		case len(parts) == 1 && parts[0] != "":
			value, err := s.Publisher.Session(ctx, parts[0])
			return jsonResource(raw, value, err)
		case len(parts) == 2 && parts[0] != "" && parts[1] == "messages":
			value, err := s.Publisher.Messages(ctx, parts[0])
			return jsonResource(raw, value, err)
		}
	case "files":
		rel, ok := CleanRelativePath(strings.TrimPrefix(u.Path, "/"))
		if !ok {
			return ResourceContent{}, fmt.Errorf("%w: %s", ErrInvalidURI, raw)
		}
		data, err := s.Publisher.File(ctx, rel)
		if err != nil {
			return ResourceContent{}, err
		}
		if !utf8.Valid(data) {
			return ResourceContent{
				URI:      raw,
				MIMEType: "application/octet-stream",
				Blob:     base64.StdEncoding.EncodeToString(data),
			}, nil
		}
		return ResourceContent{URI: raw, MIMEType: "text/plain; charset=utf-8", Text: string(data)}, nil
	}
	return ResourceContent{}, fmt.Errorf("%w: %s", ErrResourceNotFound, raw)
}

func jsonResource(uri string, value any, err error) (ResourceContent, error) {
	if err != nil {
		return ResourceContent{}, err
	}
	data, err := json.Marshal(value)
	if err != nil {
		return ResourceContent{}, err
	}
	return ResourceContent{URI: uri, MIMEType: "application/json", Text: string(data)}, nil
}

// CleanRelativePath normalizes a workspace-relative URI path and rejects
// absolute paths, drive letters and any segment that could escape the root.
func CleanRelativePath(p string) (string, bool) {
	if p == "" || strings.IndexByte(p, 0) >= 0 {
		return "", false
	}
	p = strings.ReplaceAll(p, "\\", "/")
	clean := path.Clean(p)
	if clean == "." || clean == ".." || path.IsAbs(clean) || strings.HasPrefix(clean, "../") {
		return "", false
	}
	for _, segment := range strings.Split(clean, "/") {
		if segment == "" || segment == "." || segment == ".." || strings.Contains(segment, ":") {
			return "", false
		}
	}
	return clean, true
}

func (s *RPCServer) listPrompts(ctx context.Context) ([]map[string]any, error) {
	out := []map[string]any{}
	if s.Publisher == nil {
		return out, nil
	}
	prompts, err := s.Publisher.Prompts(ctx)
	if err != nil {
		return nil, err
	}
	for _, p := range prompts {
		item := map[string]any{"name": p.Name}
		if p.Description != "" {
			item["description"] = p.Description
		}
		if len(p.Arguments) > 0 {
			item["arguments"] = p.Arguments
		}
		out = append(out, item)
	}
	return out, nil
}

func (s *RPCServer) getPrompt(ctx context.Context, name string, arguments map[string]string) (any, *RPCError) {
	if s.Publisher == nil {
		return nil, &RPCError{Code: -32602, Message: "unknown prompt: " + name}
	}
	prompts, err := s.Publisher.Prompts(ctx)
	if err != nil {
		return nil, resourceError(err)
	}
	for _, p := range prompts {
		if p.Name != name {
			continue
		}
		text := ""
		if p.Render != nil {
			text = p.Render(arguments)
		}
		result := map[string]any{
			"messages": []map[string]any{{
				"role":    "user",
				"content": map[string]any{"type": "text", "text": text},
			}},
		}
		if p.Description != "" {
			result["description"] = p.Description
		}
		return result, nil
	}
	return nil, &RPCError{Code: -32602, Message: "unknown prompt: " + name}
}
