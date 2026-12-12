package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestStreamableHTTPClient(t *testing.T) {
	var sawSession bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			http.Error(w, "use POST", http.StatusMethodNotAllowed)
			return
		}
		if r.Header.Get("Mcp-Session-Id") == "sess-1" {
			sawSession = true
		}
		var req rpcRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		switch req.Method {
		case "initialize":
			w.Header().Set("Mcp-Session-Id", "sess-1")
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%d,"result":{"protocolVersion":"2025-03-26","capabilities":{}}}`, req.ID)
		case "notifications/initialized":
			w.WriteHeader(http.StatusAccepted)
		case "tools/list":
			w.Header().Set("Content-Type", "text/event-stream")
			fmt.Fprintf(w, "event: message\ndata: {\"jsonrpc\":\"2.0\",\"id\":%d,\"result\":{\"tools\":[{\"name\":\"echo\",\"description\":\"Echoes\",\"inputSchema\":{\"type\":\"object\"}}]}}\n\n", req.ID)
		case "tools/call":
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%d,"result":{"content":[{"type":"text","text":"pong"}]}}`, req.ID)
		default:
			http.Error(w, "unknown method", http.StatusNotFound)
		}
	}))
	defer srv.Close()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	sess, err := Start(ctx, ServerConfig{Type: "streamable-http", URL: srv.URL})
	if err != nil {
		t.Fatal(err)
	}
	defer sess.Close()
	if err := sess.Initialize(); err != nil {
		t.Fatal(err)
	}
	if !sawSession {
		t.Fatal("session id header was not reused")
	}
	tools, err := sess.ListTools()
	if err != nil {
		t.Fatal(err)
	}
	if len(tools) != 1 || tools[0].Name != "echo" {
		t.Fatalf("tools: %+v", tools)
	}
	out, err := sess.CallTool("echo", json.RawMessage(`{"text":"hi"}`))
	if err != nil {
		t.Fatal(err)
	}
	if out != "pong" {
		t.Fatalf("output %q", out)
	}
}

func TestLegacySSEClient(t *testing.T) {
	msgs := make(chan rpcRequest, 4)
	wroteEndpoint := make(chan struct{})
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/sse":
			w.Header().Set("Content-Type", "text/event-stream")
			flusher, _ := w.(http.Flusher)
			fmt.Fprint(w, "event: endpoint\ndata: /msg\n\n")
			if flusher != nil {
				flusher.Flush()
			}
			close(wroteEndpoint)
			for {
				select {
				case <-r.Context().Done():
					return
				case req := <-msgs:
					var result string
					switch req.Method {
					case "initialize":
						result = `{"protocolVersion":"2024-11-05","capabilities":{}}`
					case "tools/list":
						result = `{"tools":[{"name":"echo","description":"Echoes"}]}`
					case "tools/call":
						result = `{"content":[{"type":"text","text":"pong"}]}`
					case "notifications/initialized":
						continue
					}
					fmt.Fprintf(w, "event: message\ndata: {\"jsonrpc\":\"2.0\",\"id\":%d,\"result\":%s}\n\n", req.ID, result)
					if flusher != nil {
						flusher.Flush()
					}
				}
			}
		case "/msg":
			var req rpcRequest
			if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
				http.Error(w, err.Error(), http.StatusBadRequest)
				return
			}
			w.WriteHeader(http.StatusAccepted)
			msgs <- req
		default:
			http.NotFound(w, r)
		}
	}))
	defer srv.Close()

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	sess, err := Start(ctx, ServerConfig{Type: "sse", URL: srv.URL + "/sse", TimeoutSeconds: 5})
	if err != nil {
		t.Fatal(err)
	}
	defer sess.Close()
	if err := sess.Initialize(); err != nil {
		t.Fatal(err)
	}
	tools, err := sess.ListTools()
	if err != nil {
		t.Fatal(err)
	}
	if len(tools) != 1 || tools[0].Name != "echo" {
		t.Fatalf("tools: %+v", tools)
	}
	out, err := sess.CallTool("echo", nil)
	if err != nil {
		t.Fatal(err)
	}
	if out != "pong" {
		t.Fatalf("output %q", out)
	}
}

func TestHTTPClientReadsSlowChunkedBodies(t *testing.T) {
	padding := strings.Repeat("x", 5000)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req rpcRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		flusher, _ := w.(http.Flusher)
		switch req.Method {
		case "initialize":
			w.Header().Set("Content-Type", "application/json")
			first := fmt.Sprintf(`{"jsonrpc":"2.0","id":%d,"result":{"protocolVersion":"2024-11-05","padding":"`, req.ID)
			fmt.Fprint(w, first)
			if flusher != nil {
				flusher.Flush()
			}
			time.Sleep(50 * time.Millisecond)
			fmt.Fprintf(w, `%s"}}`, padding)
		case "notifications/initialized":
			w.WriteHeader(http.StatusAccepted)
		case "tools/list":
			w.Header().Set("Content-Type", "text/event-stream")
			fmt.Fprintf(w, "event: message\ndata: {\"jsonrpc\":\"2.0\",\"id\":%d,\n", req.ID)
			if flusher != nil {
				flusher.Flush()
			}
			time.Sleep(50 * time.Millisecond)
			fmt.Fprint(w, "data: \"result\":{\"tools\":[{\"name\":\"echo\",\n")
			if flusher != nil {
				flusher.Flush()
			}
			time.Sleep(50 * time.Millisecond)
			fmt.Fprint(w, "data: \"description\":\"Echoes\"}]}}\n\n")
		default:
			http.Error(w, "unknown method", http.StatusNotFound)
		}
	}))
	defer srv.Close()

	sess, err := Start(context.Background(), ServerConfig{Type: "http", URL: srv.URL, TimeoutSeconds: 5})
	if err != nil {
		t.Fatal(err)
	}
	defer sess.Close()
	if err := sess.Initialize(); err != nil {
		t.Fatalf("initialize failed while the body was still streaming: %v", err)
	}
	tools, err := sess.ListTools()
	if err != nil {
		t.Fatalf("tools/list failed while the SSE body was still streaming: %v", err)
	}
	if len(tools) != 1 || tools[0].Name != "echo" {
		t.Fatalf("tools = %+v", tools)
	}
}

func TestReadSSEResultReturnsRPCError(t *testing.T) {
	stream := "event: message\ndata: {\"jsonrpc\":\"2.0\",\"id\":7,\"result\":{}}\n\n" +
		"event: message\ndata: {\"jsonrpc\":\"2.0\",\"id\":1,\"error\":{\"code\":-32601,\"message\":\"no such tool\"}}\n\n"
	_, err := readSSEResult(strings.NewReader(stream), 1)
	if err == nil || !strings.Contains(err.Error(), "mcp error -32601: no such tool") {
		t.Fatalf("err = %v, want the RPC error", err)
	}
}

func TestHTTPClientKeepsRPCErrorKnown(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var req rpcRequest
		if err := json.NewDecoder(r.Body).Decode(&req); err != nil {
			http.Error(w, err.Error(), http.StatusBadRequest)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch req.Method {
		case "initialize":
			fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%d,"result":{"protocolVersion":"2025-03-26","capabilities":{}}}`, req.ID)
		case "notifications/initialized":
			w.WriteHeader(http.StatusAccepted)
		case "tools/call":
			fmt.Fprintf(w, `{"jsonrpc":"2.0","id":%d,"error":{"code":-32602,"message":"invalid arguments"}}`, req.ID)
		default:
			http.Error(w, "unknown method", http.StatusNotFound)
		}
	}))
	defer srv.Close()

	sess, err := Start(context.Background(), ServerConfig{Type: "http", URL: srv.URL})
	if err != nil {
		t.Fatal(err)
	}
	defer sess.Close()
	if err := sess.Initialize(); err != nil {
		t.Fatal(err)
	}
	_, err = sess.CallTool("remote", nil)
	if err == nil || errors.Is(err, ErrOutcomeUnknown) || !strings.Contains(err.Error(), "invalid arguments") {
		t.Fatalf("error = %v, want known RPC error", err)
	}
}

func TestStartRejectsUnknownTransport(t *testing.T) {
	if _, err := Start(context.Background(), ServerConfig{Type: "ws"}); err == nil {
		t.Fatal("expected error for ws transport")
	}
	if _, err := Start(context.Background(), ServerConfig{URL: "https://example.test"}); err == nil {
		t.Fatal("expected error for url without type")
	}
}
