package mcp

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestSnapshotRunnableErrorsRaceWithFetch(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "unavailable", http.StatusServiceUnavailable)
	}))
	defer srv.Close()

	servers := map[string]ServerConfig{
		"a-failing": {Type: "http", URL: srv.URL, Trusted: true},
	}
	// Untrusted entries are not runnable, so Snapshot records their errors on
	// the main goroutine while fetch goroutines are still writing the same map.
	for i := 0; i < 50_000; i++ {
		servers[fmt.Sprintf("z-untrusted-%d", i)] = ServerConfig{Type: "http", URL: srv.URL}
	}
	cfg := Config{Servers: servers}

	for i := 0; i < 5; i++ {
		c := NewCatalog()
		_, errs := c.Snapshot(context.Background(), cfg)
		if errs["a-failing"] == "" {
			t.Fatal("failing server error missing")
		}
		if len(errs) != len(servers) {
			t.Fatalf("errors = %d, want %d", len(errs), len(servers))
		}
	}
}

func TestSnapshotCacheHitConcurrentWithFetch(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Error(w, "unavailable", http.StatusServiceUnavailable)
	}))
	defer srv.Close()

	cfg := Config{Servers: map[string]ServerConfig{
		"a-failing": {Type: "http", URL: srv.URL, Trusted: true},
		"z-cached":  {Type: "http", URL: srv.URL, Trusted: true},
	}}

	cachedTools := make([]ToolInfo, 200_000)
	for i := range cachedTools {
		cachedTools[i] = ToolInfo{Tool: Tool{Name: fmt.Sprintf("tool-%d", i)}}
	}
	cachedErrs := make(map[string]string, 50_000)
	for i := 0; i < 50_000; i++ {
		cachedErrs[fmt.Sprintf("err-%d", i)] = "failed"
	}

	c := NewCatalog()
	c.entries["z-cached"] = catalogEntry{
		key:     configKey(cfg.Servers["z-cached"]),
		fetched: c.now(),
		tools:   cachedTools,
		errs:    cachedErrs,
	}

	tools, errs := c.Snapshot(context.Background(), cfg)
	if len(tools) != len(cachedTools) {
		t.Fatalf("tools = %d, want %d", len(tools), len(cachedTools))
	}
	if errs["a-failing"] == "" {
		t.Fatal("failing server error missing")
	}
	if errs["err-0"] != "failed" {
		t.Fatal("cached errors missing")
	}
}
