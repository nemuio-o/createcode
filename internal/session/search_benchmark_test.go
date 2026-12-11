package session

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
)

func BenchmarkSearchDocuments(b *testing.B) {
	for _, tc := range []struct {
		name, kind      string
		count, bodySize int
	}{{"small-messages", "message", 100, 120}, {"large-messages", "message", 1000, 180}, {"log-heavy", "log", 1000, 600}} {
		b.Run(tc.name, func(b *testing.B) {
			st, err := Open(filepath.Join(b.TempDir(), "search.db"))
			if err != nil {
				b.Fatal(err)
			}
			defer st.Close()
			ctx := context.Background()
			sid, err := st.CreateSession(ctx, "benchmark", "/bench", "m")
			if err != nil {
				b.Fatal(err)
			}
			tx, err := st.DB().BeginTx(ctx, nil)
			if err != nil {
				b.Fatal(err)
			}
			for i := 0; i < tc.count; i++ {
				body := strings.Repeat("x", tc.bodySize-30) + fmt.Sprintf(" needle candidate %d", i)
				if tc.kind == "message" {
					if _, err := tx.ExecContext(ctx, `INSERT INTO messages(session_id,seq,role,content,created_at) VALUES(?,?,'user',?,?)`, sid, i, body, int64(i)); err != nil {
						tx.Rollback()
						b.Fatal(err)
					}
				} else {
					if _, err := tx.ExecContext(ctx, `INSERT INTO events(session,type,payload,ts) VALUES(?,'log',?,?)`, sid, fmt.Sprintf(`{"output":%q}`, body), int64(i)); err != nil {
						tx.Rollback()
						b.Fatal(err)
					}
				}
			}
			if err := tx.Commit(); err != nil {
				b.Fatal(err)
			}
			if _, _, _, err := st.SearchDocuments(ctx, "needle", SearchRequest{Kinds: []string{tc.kind}, Limit: 25}); err != nil {
				b.Fatal(err)
			}
			b.ReportAllocs()
			b.ResetTimer()
			for i := 0; i < b.N; i++ {
				if _, _, _, err := st.SearchDocuments(ctx, "needle", SearchRequest{Kinds: []string{tc.kind}, Limit: 25}); err != nil {
					b.Fatal(err)
				}
			}
		})
	}
}

func BenchmarkSearchIndexMaintenance(b *testing.B) {
	st, err := Open(filepath.Join(b.TempDir(), "maintenance.db"))
	if err != nil {
		b.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()
	sid, err := st.CreateSession(ctx, "maintenance benchmark", "/bench", "m")
	if err != nil {
		b.Fatal(err)
	}
	tx, err := st.DB().BeginTx(ctx, nil)
	if err != nil {
		b.Fatal(err)
	}
	for i := 0; i < 1000; i++ {
		if _, err := tx.ExecContext(ctx, `INSERT INTO messages(session_id,seq,role,content,created_at) VALUES(?,?,'user',?,?)`, sid, i, fmt.Sprintf("message content needle %d", i), int64(i)); err != nil {
			tx.Rollback()
			b.Fatal(err)
		}
	}
	if err := tx.Commit(); err != nil {
		b.Fatal(err)
	}
	if _, _, _, err := st.SearchDocuments(ctx, "needle", SearchRequest{Kinds: []string{"message"}, Limit: 20}); err != nil {
		b.Fatal(err)
	}
	b.Run("rebuild-1000", func(b *testing.B) {
		b.ReportAllocs()
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			if err := st.RebuildSearchIndex(ctx); err != nil {
				b.Fatal(err)
			}
		}
	})
	b.Run("update-one-document", func(b *testing.B) {
		b.ReportAllocs()
		b.ResetTimer()
		for i := 0; i < b.N; i++ {
			if err := st.UpdateMessageContent(ctx, sid, 0, fmt.Sprintf("message content needle %d", i)); err != nil {
				b.Fatal(err)
			}
			if _, _, _, err := st.SearchDocuments(ctx, "needle", SearchRequest{Kinds: []string{"message"}, Limit: 20}); err != nil {
				b.Fatal(err)
			}
		}
	})
}
