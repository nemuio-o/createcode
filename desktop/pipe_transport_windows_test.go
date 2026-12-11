//go:build windows

package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os/user"
	"strings"
	"testing"
	"time"

	winio "github.com/Microsoft/go-winio"
)

func TestNamedPipeHTTPClientReconnectsAfterServerRestart(t *testing.T) {
	identity, err := user.Current()
	if err != nil || !strings.HasPrefix(identity.Uid, "S-") {
		t.Fatalf("current Windows user SID = %q, err = %v", identity.Uid, err)
	}
	pipePath := fmt.Sprintf(`\\.\pipe\createcode-test-%d`, time.Now().UnixNano())
	securityDescriptor := fmt.Sprintf("D:P(A;;GA;;;SY)(A;;GA;;;%s)", identity.Uid)
	startServer := func(version string) *http.Server {
		t.Helper()
		listener, err := winio.ListenPipe(pipePath, &winio.PipeConfig{SecurityDescriptor: securityDescriptor})
		if err != nil {
			t.Fatalf("listen on test pipe: %v", err)
		}
		server := &http.Server{Handler: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/api/v1/version" {
				http.NotFound(w, r)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			_, _ = io.WriteString(w, `{"version":"`+version+`"}`)
		})}
		go func() { _ = server.Serve(listener) }()
		t.Cleanup(func() { _ = server.Close() })
		return server
	}

	client, err := newBridgeHTTPClient(pipePath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(client.CloseIdleConnections)
	getVersion := func() string {
		t.Helper()
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://createcode.local/api/v1/version", nil)
		if err != nil {
			t.Fatal(err)
		}
		response, err := client.Do(req)
		if err != nil {
			t.Fatalf("GET version over named pipe: %v", err)
		}
		defer response.Body.Close()
		body, err := io.ReadAll(response.Body)
		if err != nil {
			t.Fatal(err)
		}
		var result struct {
			Version string `json:"version"`
		}
		if err := json.Unmarshal(body, &result); err != nil {
			t.Fatalf("decode response %s: %v", body, err)
		}
		return result.Version
	}

	first := startServer("before-restart")
	if got := getVersion(); got != "before-restart" {
		t.Fatalf("first version = %q", got)
	}
	if err := first.Close(); err != nil {
		t.Fatalf("stop first pipe server: %v", err)
	}
	second := startServer("after-restart")
	if got := getVersion(); got != "after-restart" {
		t.Fatalf("version after pipe server restart = %q, want after-restart", got)
	}
	_ = second.Close()
}
