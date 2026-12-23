package tool

import (
	"context"
	"encoding/json"
	"sort"
)

type Result struct {
	Title    string
	Output   string
	Metadata map[string]any
	IsError  bool
	Stdout   string
	Stderr   string
	ExitCode int
	// StdoutTruncated reports that Stdout was cut at the output limit.
	StdoutTruncated bool
}

type Tool interface {
	Name() string
	Description() string
	Parameters() json.RawMessage
	RequiresApproval() bool
	Run(ctx context.Context, args json.RawMessage) (Result, error)
}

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
