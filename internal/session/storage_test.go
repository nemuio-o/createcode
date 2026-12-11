package session

import (
	"context"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/nemuio-o/createcode/internal/provider"
)

func TestStorageStats(t *testing.T) {
	st, err := Open(filepath.Join(t.TempDir(), "s.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()
	ctx := context.Background()

	empty, err := st.StorageStats(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if empty.Sessions != 0 || empty.Messages != 0 || empty.Archived != 0 || empty.Trashed != 0 {
		t.Fatalf("empty stats = %+v", empty)
	}
	if empty.PageSize <= 0 || empty.DBBytes != int64(empty.PageSize)*int64(empty.PageCount) {
		t.Fatalf("db size wrong: %+v", empty)
	}
	if empty.ReclaimBytes != int64(empty.PageSize)*int64(empty.FreePages) {
		t.Fatalf("reclaim wrong: %+v", empty)
	}
	if empty.ObservedAt.IsZero() {
		t.Fatalf("storage snapshot has no observation time: %+v", empty)
	}
	if empty.DiskVolume == nil || empty.DiskVolume.TotalBytes == 0 || empty.DiskVolume.FreeBytes > empty.DiskVolume.TotalBytes || empty.DiskVolume.AvailableBytes > empty.DiskVolume.FreeBytes {
		t.Fatalf("database volume capacity missing or inconsistent: %+v", empty.DiskVolume)
	}
	encoded, err := json.Marshal(empty)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(encoded), filepath.Dir(st.dbPath)) {
		t.Fatal("storage response leaked the database directory")
	}

	id1, err := st.CreateSession(ctx, "a", "", "")
	if err != nil {
		t.Fatal(err)
	}
	id2, err := st.CreateSession(ctx, "b", "", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := st.AppendMessages(ctx, id1, []provider.Message{{Role: provider.RoleUser, Content: "hello world"}}); err != nil {
		t.Fatal(err)
	}
	if err := st.SetArchived(ctx, id2, true); err != nil {
		t.Fatal(err)
	}
	if err := st.SetTrashed(ctx, id1); err != nil {
		t.Fatal(err)
	}
	if err := st.UpsertProject(ctx, "/tmp/p", "p"); err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateAgent(ctx, "bot", "m", "", "build", ""); err != nil {
		t.Fatal(err)
	}

	s, err := st.StorageStats(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if s.Sessions != 2 || s.Archived != 1 || s.Trashed != 1 || s.Messages != 1 {
		t.Fatalf("stats = %+v", s)
	}
	if s.MessageBytes < int64(len("hello world")) {
		t.Fatalf("message bytes = %d", s.MessageBytes)
	}
	if s.Projects != 1 || s.Agents != 1 {
		t.Fatalf("project/agent counts = %+v", s)
	}
}

func TestDatabaseVolumeDirectoryRejectsNonFileDatabases(t *testing.T) {
	for _, path := range []string{"", ":memory:", "file:memory.db?mode=memory", "file:disk.db"} {
		if directory, ok := databaseVolumeDirectory(path); ok {
			t.Errorf("databaseVolumeDirectory(%q) = %q, true; want unsupported", path, directory)
		}
	}
	path := filepath.Join(t.TempDir(), "db.sqlite")
	directory, ok := databaseVolumeDirectory(path)
	if !ok || directory != filepath.Dir(path) {
		t.Fatalf("databaseVolumeDirectory(%q) = %q, %t", path, directory, ok)
	}
}
