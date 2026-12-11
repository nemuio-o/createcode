package main

import (
	"strings"
	"testing"
)

// These exercise prCmd's validation paths, which all return before any gh call.
func TestPRCmdValidation(t *testing.T) {
	cases := []struct {
		name string
		args []string
		want string
	}{
		{"no args", nil, "usage"},
		{"unknown sub", []string{"bogus"}, "unknown pr subcommand"},
		{"create without --yes", []string{"create", "--title", "x"}, "--yes to confirm"},
		{"create flag on list", []string{"list", "--fill"}, "only valid with 'pr create'"},
		{"state on view", []string{"view", "1", "--state", "open"}, "only valid with 'pr list'"},
		{"prompt on view", []string{"view", "1", "--prompt"}, "only valid with 'pr review'"},
		{"review no number", []string{"review"}, "usage"},
		{"fix no number", []string{"fix"}, "usage"},
		{"prompt on list", []string{"list", "--prompt"}, "only valid with 'pr review' or 'pr fix'"},
		{"state on create", []string{"create", "--title", "x", "--state", "open"}, "only valid with 'pr list'"},
		{"bad number", []string{"view", "abc"}, "invalid pr number"},
		{"unknown flag", []string{"list", "--nope"}, "unknown pr flag"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := prCmd(tc.args)
			if err == nil {
				t.Fatalf("prCmd(%v) = nil, want error containing %q", tc.args, tc.want)
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Fatalf("prCmd(%v) error = %q, want substring %q", tc.args, err.Error(), tc.want)
			}
		})
	}
}
