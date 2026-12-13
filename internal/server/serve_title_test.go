package server

import (
	"testing"
	"time"
)

func TestAutoTitleSessionFillsPlaceholderTitles(t *testing.T) {
	s := newTestServer(t, 2, time.Second)
	ctx := t.Context()
	for _, placeholder := range []string{"", "(chat)", "New section", "New session", "New thread", "untitled", "NEW SESSION"} {
		placeholder := placeholder
		t.Run(placeholder, func(t *testing.T) {
			id, err := s.st.CreateSession(ctx, placeholder, t.TempDir(), "model-a")
			if err != nil {
				t.Fatal(err)
			}
			s.autoTitleSession(ctx, id, "# Fix the login bug")
			got, err := s.st.GetSession(ctx, id)
			if err != nil {
				t.Fatal(err)
			}
			if got.Title != "Fix the login bug" {
				t.Fatalf("title = %q, want %q", got.Title, "Fix the login bug")
			}
		})
	}

	namedID, err := s.st.CreateSession(ctx, "My plan", t.TempDir(), "model-a")
	if err != nil {
		t.Fatal(err)
	}
	s.autoTitleSession(ctx, namedID, "should not win")
	kept, err := s.st.GetSession(ctx, namedID)
	if err != nil {
		t.Fatal(err)
	}
	if kept.Title != "My plan" {
		t.Fatalf("title = %q, want %q", kept.Title, "My plan")
	}
}
