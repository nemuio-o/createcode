package mcp

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"sync"
	"time"
)

// ToolInfo is a tool advertised by a server, with the server it came from.
type ToolInfo struct {
	Server     string
	NativeName string
	Tool       Tool
	Approval   bool
}

// Catalog caches the tools/list result of every runnable server.
type Catalog struct {
	mu      sync.Mutex
	ttl     time.Duration
	now     func() time.Time
	entries map[string]catalogEntry
}

type catalogEntry struct {
	key     string
	fetched time.Time
	tools   []ToolInfo
	errs    map[string]string
}

// NewCatalog returns a catalog with a one-minute TTL.
func NewCatalog() *Catalog {
	return &Catalog{ttl: time.Minute, now: time.Now, entries: map[string]catalogEntry{}}
}

// Invalidate drops cached tool lists; call after trust or config changes.
func (c *Catalog) Invalidate() {
	c.mu.Lock()
	c.entries = map[string]catalogEntry{}
	c.mu.Unlock()
}

// Snapshot returns tools and per-server errors, starting each runnable server
// that is not cached. A failing server never blocks the others.
func (c *Catalog) Snapshot(ctx context.Context, cfg Config) ([]ToolInfo, map[string]string) {
	var tools []ToolInfo
	errs := map[string]string{}
	var mu sync.Mutex
	var wg sync.WaitGroup

	for _, e := range Entries(cfg) {
		if err := e.Runnable(); err != nil {
			mu.Lock()
			errs[e.Name] = err.Error()
			mu.Unlock()
			continue
		}
		key := configKey(e.Config)
		c.mu.Lock()
		cached, ok := c.entries[e.Name]
		c.mu.Unlock()
		if ok && cached.key == key && c.now().Sub(cached.fetched) < c.ttl {
			mu.Lock()
			tools = append(tools, cached.tools...)
			for s, msg := range cached.errs {
				errs[s] = msg
			}
			mu.Unlock()
			continue
		}

		wg.Add(1)
		go func(e Entry, key string) {
			defer wg.Done()
			sctx, cancel := context.WithTimeout(ctx, 60*time.Second)
			defer cancel()
			list, err := fetchTools(sctx, e)
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				errs[e.Name] = err.Error()
				c.mu.Lock()
				c.entries[e.Name] = catalogEntry{key: key, fetched: c.now(), errs: map[string]string{e.Name: err.Error()}}
				c.mu.Unlock()
				return
			}
			tools = append(tools, list...)
			c.mu.Lock()
			c.entries[e.Name] = catalogEntry{key: key, fetched: c.now(), tools: list}
			c.mu.Unlock()
		}(e, key)
	}
	wg.Wait()
	return tools, errs
}

func fetchTools(ctx context.Context, e Entry) ([]ToolInfo, error) {
	sess, err := Start(ctx, e.Config)
	if err != nil {
		return nil, err
	}
	defer sess.Close()
	if err := sess.Initialize(); err != nil {
		return nil, err
	}
	tools, err := sess.ListTools()
	if err != nil {
		return nil, err
	}
	out := make([]ToolInfo, 0, len(tools))
	for _, t := range tools {
		out = append(out, ToolInfo{
			Server:     e.Name,
			NativeName: NativeName(e.Name, t.Name),
			Tool:       t,
			Approval:   e.Config.Approval != "never",
		})
	}
	return out, nil
}

func configKey(sc ServerConfig) string {
	data, _ := json.Marshal(sc)
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:8])
}
