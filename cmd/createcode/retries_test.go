package main

import (
	"testing"

	"github.com/nemuio-o/createcode/internal/agent"
)

func TestRetriesFromEnv(t *testing.T) {
	t.Setenv("CREATECODE_RETRIES", "")
	if got := retriesFromEnv(); got != 0 {
		t.Fatalf("empty = %d, want 0", got)
	}
	t.Setenv("CREATECODE_RETRIES", "3")
	if got := retriesFromEnv(); got != 3 {
		t.Fatalf("3 = %d, want 3", got)
	}
	t.Setenv("CREATECODE_RETRIES", "nonsense")
	if got := retriesFromEnv(); got != 0 {
		t.Fatalf("nonsense = %d, want 0", got)
	}
	t.Setenv("CREATECODE_RETRIES", "-5")
	if got := retriesFromEnv(); got != 0 {
		t.Fatalf("negative = %d, want 0", got)
	}
	t.Setenv("CREATECODE_RETRIES", "1000000")
	if got := retriesFromEnv(); got != agent.MaxRetriesPerModel {
		t.Fatalf("oversized = %d, want cap %d", got, agent.MaxRetriesPerModel)
	}
}
