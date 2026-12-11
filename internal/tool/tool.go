// Package tool defines the agent's tools and a registry.
package tool

import (
	"context"
	"encoding/json"
	"sort"
)

// Result is a tool's outcome.
type Result struct {
	Title    string
	Output   string
	Metadata map[string]any
	IsError  bool
	Stdout   string
	Stderr   string
	ExitCode int
}

// Tool is one callable capability.
type Tool interface {
	Name() string
	Description() string
	Parameters() json.RawMessage
	RequiresApproval() bool
	Run(ctx context.Context, args json.RawMessage) (Result, error)
}

// Registry maps tool names to implementations.
type Registry struct {
	tools map[string]Tool
}

func NewRegistry(ts ...Tool) *Registry {
	r := &Registry{tools: make(map[string]Tool, len(ts))}
	for _, t := range ts {
		r.tools[t.Name()] = t
	}
	return r
}

func (r *Registry) Get(name string) (Tool, bool) {
	t, ok := r.tools[name]
	return t, ok
}

// Add registers or replaces a tool.
func (r *Registry) Add(t Tool) { r.tools[t.Name()] = t }

func (r *Registry) Names() []string {
	names := make([]string, 0, len(r.tools))
	for name := range r.tools {
		names = append(names, name)
	}
	sort.Strings(names)
	return names
}

func (r *Registry) All() []Tool {
	out := make([]Tool, 0, len(r.tools))
	for _, name := range r.Names() {
		out = append(out, r.tools[name])
	}
	return out
}

// Only returns a registry restricted to the named tools. Unknown names are
// ignored, so an allowlist can never widen the existing tool set.
func (r *Registry) Only(names []string) *Registry {
	seen := make(map[string]bool, len(names))
	out := NewRegistry()
	for _, name := range names {
		if seen[name] {
			continue
		}
		seen[name] = true
		if t, ok := r.tools[name]; ok {
			out.Add(t)
		}
	}
	return out
}
