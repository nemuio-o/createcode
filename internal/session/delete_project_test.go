package session

import (
	"context"
	"testing"

	"github.com/nemuio-o/createcode/internal/provider"
)

func TestDeleteProjectKeepsSessionsAndClearsAssociationsAndSearch(t *testing.T) {
	st := openTemp(t)
	defer st.Close()
	ctx := context.Background()
	const projectPath = "/repo/projectneedle"
	if err := st.UpsertProject(ctx, projectPath, "Project Needle"); err != nil {
		t.Fatal(err)
	}
	id, err := st.CreateSession(ctx, "kept thread", "/elsewhere/work", "m")
	if err != nil {
		t.Fatal(err)
	}
	if err := st.AppendMessages(ctx, id, []provider.Message{{Role: provider.RoleUser, Content: "keptmessage"}}); err != nil {
		t.Fatal(err)
	}
	if err := st.SetProjectAssociation(ctx, id, projectPath); err != nil {
		t.Fatal(err)
	}
	otherID, err := st.CreateSession(ctx, "other thread", "/elsewhere/other", "m")
	if err != nil {
		t.Fatal(err)
	}
	if err := st.SetProjectAssociation(ctx, otherID, "/repo/missing"); err != nil {
		t.Fatal(err)
	}
	if n := searchHitCount(t, st, "projectneedle", SearchRequest{Kinds: []string{"project"}}); n != 1 {
		t.Fatalf("project search before delete = %d, want 1", n)
	}

	if err := st.DeleteProject(ctx, "/repo/missing"); err == nil {
		t.Fatal("expected an error deleting a missing project")
	}
	if path, ok, err := st.GetProjectAssociation(ctx, otherID); err != nil || !ok || path != "/repo/missing" {
		t.Fatalf("failed delete must not clear associations: path=%q ok=%v err=%v", path, ok, err)
	}

	if err := st.DeleteProject(ctx, projectPath); err != nil {
		t.Fatal(err)
	}
	if _, err := st.GetProject(ctx, projectPath); err == nil {
		t.Fatal("project still present after delete")
	}
	if path, ok, err := st.GetProjectAssociation(ctx, id); err != nil || ok || path != "" {
		t.Fatalf("association after project delete: path=%q ok=%v err=%v", path, ok, err)
	}
	if n := searchHitCount(t, st, "projectneedle", SearchRequest{Kinds: []string{"project"}}); n != 0 {
		t.Fatalf("project search after delete = %d, want 0", n)
	}
	sessions, err := st.ListSessions(ctx)
	if err != nil || len(sessions) != 2 {
		t.Fatalf("sessions after project delete = %+v, err=%v", sessions, err)
	}
	found := false
	for _, session := range sessions {
		if session.ID == id {
			found = true
		}
	}
	if !found {
		t.Fatalf("session %q missing after project delete", id)
	}
	if n := searchHitCount(t, st, "keptmessage", SearchRequest{Kinds: []string{"message"}}); n != 1 {
		t.Fatalf("session message search after project delete = %d, want 1", n)
	}
}
