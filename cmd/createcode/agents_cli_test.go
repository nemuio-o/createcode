package main

import (
	"path/filepath"
	"testing"

	"github.com/nemuio-o/createcode/internal/session"
)

func TestAgentsAddDefaultsToConversationModel(t *testing.T) {
	t.Setenv("CREATECODE_DB", filepath.Join(t.TempDir(), "createcode.db"))
	if err := agentsAddCmd([]string{"--name", "reviewer"}); err != nil {
		t.Fatal(err)
	}

	path, err := session.DefaultPath()
	if err != nil {
		t.Fatal(err)
	}
	st, err := session.Open(path)
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	definition, err := st.GetAgent(t.Context(), "reviewer")
	if err != nil {
		t.Fatal(err)
	}
	if definition.Model != "" {
		t.Fatalf("agent model = %q, want empty to inherit the conversation model", definition.Model)
	}
	if got := agentModelLabel(definition.Model); got != "inherit conversation model" {
		t.Fatalf("listed model label = %q, want inherited-model explanation", got)
	}
}

func TestApplyAgentInheritsConversationModelWhenOverrideEmpty(t *testing.T) {
	conversationModel := "provider-selected-model"
	got, _, _, _ := applyAgent(&session.AgentDef{}, conversationModel, "C:/repo", "build", "", false, false, false, false)
	if got != conversationModel {
		t.Fatalf("model = %q, want conversation model %q", got, conversationModel)
	}

	got, _, _, _ = applyAgent(&session.AgentDef{Model: "agent-override"}, conversationModel, "C:/repo", "build", "", false, false, false, false)
	if got != "agent-override" {
		t.Fatalf("model = %q, want the explicit Agent override", got)
	}
}
