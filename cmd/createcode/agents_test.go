package main

import (
	"context"
	"path/filepath"
	"testing"
)

func TestAgentsDupCmd(t *testing.T) {
	t.Setenv("CREATECODE_DB", filepath.Join(t.TempDir(), "a.db"))
	if err := agentsAddCmd([]string{"--name", "src", "--model", "m", "--mode", "plan"}); err != nil {
		t.Fatal(err)
	}
	if err := agentsDupCmd([]string{"src", "dst"}); err != nil {
		t.Fatal(err)
	}
	st, err := store()
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	def, err := st.GetAgent(context.Background(), "dst")
	if err != nil {
		t.Fatal(err)
	}
	if def.Model != "m" || def.Mode != "plan" {
		t.Fatalf("duplicated agent = %+v", def)
	}

	if err := agentsDupCmd([]string{"nope", "x"}); err == nil {
		t.Fatal("expected an error for an unknown source agent")
	}
	if err := agentsDupCmd([]string{"only"}); err == nil {
		t.Fatal("expected a usage error")
	}
}
