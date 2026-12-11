package knowledge

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"
)

func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func build(t *testing.T, root, store string, force bool) (*Index, UpdateStats) {
	t.Helper()
	ixr := NewIndexerAt(root, store)
	idx, stats, err := ixr.Build(context.Background(), force)
	if err != nil {
		t.Fatalf("build: %v", err)
	}
	return idx, stats
}

func TestBuildAndSearch(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "docs", "auth.md"), "# Authentication\n\nThe authentication token is verified before every request.\n")
	writeFile(t, filepath.Join(root, "internal", "db.go"), "package db\n\n// Connect opens a database connection.\nfunc Connect() {}\n")
	writeFile(t, filepath.Join(root, "notes", "ignored.png"), "not indexed")
	store := t.TempDir()

	idx, stats := build(t, root, store, false)
	if stats.Files != 2 || stats.Indexed != 2 {
		t.Fatalf("stats = %+v", stats)
	}
	if len(idx.Chunks) != 2 {
		t.Fatalf("chunks = %d, want 2", len(idx.Chunks))
	}
	auth := idx.Chunks[0]
	if auth.Path != "docs/auth.md" || auth.Heading != "Authentication" || auth.StartLine != 1 {
		t.Fatalf("first chunk = %+v", auth)
	}
	if _, err := os.Stat(filepath.Join(store, "index.json")); err != nil {
		t.Fatalf("index not persisted: %v", err)
	}

	results, err := idx.Searcher().Search(context.Background(), "authentication token", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(results) == 0 || results[0].Path != "docs/auth.md" {
		t.Fatalf("results = %+v", results)
	}
	if results[0].Snippet == "" || !strings.Contains(strings.ToLower(results[0].Snippet), "authentication") {
		t.Fatalf("snippet = %q", results[0].Snippet)
	}
	if results[0].Score <= 0 || results[0].Heading != "Authentication" {
		t.Fatalf("result = %+v", results[0])
	}
}

func TestIncrementalUpdateAndDeletion(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "a.md"), "# Alpha\n\noriginal alpha content\n")
	writeFile(t, filepath.Join(root, "b.md"), "# Beta\n\nbeta content\n")
	store := t.TempDir()

	build(t, root, store, false)

	// Unchanged files are skipped.
	_, stats := build(t, root, store, false)
	if stats.Files != 2 || stats.Indexed != 0 || stats.Skipped != 2 {
		t.Fatalf("second build stats = %+v", stats)
	}

	// A changed file is re-read and old terms disappear.
	writeFile(t, filepath.Join(root, "a.md"), "# Alpha\n\nreplaced gamma content\n")
	idx, stats := build(t, root, store, false)
	if stats.Indexed != 1 || stats.Skipped != 1 {
		t.Fatalf("third build stats = %+v", stats)
	}
	results, err := idx.Searcher().Search(context.Background(), "gamma", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(results) != 1 || results[0].Path != "a.md" {
		t.Fatalf("gamma results = %+v", results)
	}
	if results, _ := idx.Searcher().Search(context.Background(), "original", 10); len(results) != 0 {
		t.Fatalf("stale term still indexed: %+v", results)
	}

	// Deleted files are removed.
	if err := os.Remove(filepath.Join(root, "b.md")); err != nil {
		t.Fatal(err)
	}
	idx, stats = build(t, root, store, false)
	if stats.Files != 1 || stats.Removed != 1 {
		t.Fatalf("delete build stats = %+v", stats)
	}
	if results, _ := idx.Searcher().Search(context.Background(), "beta", 10); len(results) != 0 {
		t.Fatalf("deleted file still indexed: %+v", results)
	}
}

func TestForceRebuild(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "a.md"), "# Alpha\n\nalpha\n")
	store := t.TempDir()
	build(t, root, store, false)
	_, stats := build(t, root, store, true)
	if stats.Indexed != 1 || stats.Skipped != 0 {
		t.Fatalf("force stats = %+v", stats)
	}
}

func TestBM25Ranking(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "a.md"), "# Alpha\n\nalpha alpha alpha alpha alpha alpha\n\nfiller filler filler filler\n")
	writeFile(t, filepath.Join(root, "b.md"), "# Alpha\n\nalpha beta beta beta beta beta\n\nbeta beta beta beta\n")
	idx, _ := build(t, root, t.TempDir(), false)

	results, err := idx.Searcher().Search(context.Background(), "alpha", 10)
	if err != nil {
		t.Fatal(err)
	}
	if len(results) != 2 || results[0].Path != "a.md" {
		t.Fatalf("ranking = %+v", results)
	}
	if results[0].Score <= results[1].Score {
		t.Fatalf("scores not ordered: %+v", results)
	}
}

func TestJapaneseQuery(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "knowledge.md"), "# 知識検索\n\n知識検索はローカル索引を使う。\n")
	writeFile(t, filepath.Join(root, "cook.md"), "# 料理\n\n今日の献立はカレー。\n")
	idx, _ := build(t, root, t.TempDir(), false)

	for _, query := range []string{"知識検索", "知識", "検索"} {
		results, err := idx.Searcher().Search(context.Background(), query, 10)
		if err != nil {
			t.Fatal(err)
		}
		if len(results) == 0 || results[0].Path != "knowledge.md" {
			t.Fatalf("query %q results = %+v", query, results)
		}
	}
	results, _ := idx.Searcher().Search(context.Background(), "カレー", 10)
	if len(results) != 1 || results[0].Path != "cook.md" {
		t.Fatalf("curry results = %+v", results)
	}
}

func TestLimit(t *testing.T) {
	root := t.TempDir()
	for _, name := range []string{"a.md", "b.md", "c.md"} {
		writeFile(t, filepath.Join(root, name), "# Target\n\ntarget shared word\n")
	}
	idx, _ := build(t, root, t.TempDir(), false)

	results, err := idx.Searcher().Search(context.Background(), "target", 2)
	if err != nil {
		t.Fatal(err)
	}
	if len(results) != 2 {
		t.Fatalf("limit results = %d, want 2", len(results))
	}
	all, _ := idx.Searcher().Search(context.Background(), "target", 0)
	if len(all) != 3 {
		t.Fatalf("default limit results = %d, want 3", len(all))
	}
}

func TestExcludesBinaryLargeAndVendorDirs(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "ok.md"), "# Ok\n\ntext\n")
	writeFile(t, filepath.Join(root, "binary.txt"), "abc\x00def")
	writeFile(t, filepath.Join(root, ".git", "hidden.md"), "# Hidden\n\nsecret\n")
	writeFile(t, filepath.Join(root, "node_modules", "pkg.md"), "# Pkg\n\nvendored\n")
	writeFile(t, filepath.Join(root, "work", "scratch.md"), "# Scratch\n\nscratch\n")
	if err := os.WriteFile(filepath.Join(root, "huge.txt"), []byte(strings.Repeat("a", MaxFileBytes+1)), 0o644); err != nil {
		t.Fatal(err)
	}
	idx, stats := build(t, root, t.TempDir(), false)
	if stats.Files != 1 || len(idx.Files) != 1 || idx.Files[0].Path != "ok.md" {
		t.Fatalf("files = %+v stats = %+v", idx.Files, stats)
	}
	for _, c := range idx.Chunks {
		if c.Path != "ok.md" {
			t.Fatalf("unexpected chunk %+v", c)
		}
	}
}

func TestCorruptIndexRebuild(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "a.md"), "# Alpha\n\nalpha body\n")
	store := t.TempDir()
	if err := os.WriteFile(filepath.Join(store, "index.json"), []byte("{not json"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadIndex(store); err == nil {
		t.Fatal("LoadIndex should reject a corrupt index")
	}
	idx, stats := build(t, root, store, false)
	if stats.Files != 1 || stats.Indexed != 1 || len(idx.Chunks) != 1 {
		t.Fatalf("rebuild = %+v stats = %+v", idx, stats)
	}
	if _, err := LoadIndex(store); err != nil {
		t.Fatalf("rebuilt index should load: %v", err)
	}
}

func TestLongSectionChunksOverlap(t *testing.T) {
	root := t.TempDir()
	var b strings.Builder
	b.WriteString("# Long\n\n")
	for i := 1; i <= 60; i++ {
		b.WriteString("line")
		b.WriteString(strings.Repeat("0", 3-len(strconv.Itoa(i))))
		b.WriteString(strconv.Itoa(i))
		b.WriteString(" ")
		b.WriteString(strings.Repeat("x", 34))
		b.WriteString("\n")
	}
	writeFile(t, filepath.Join(root, "long.md"), b.String())
	idx, _ := build(t, root, t.TempDir(), false)

	var chunks []Chunk
	for _, c := range idx.Chunks {
		if c.Path == "long.md" {
			chunks = append(chunks, c)
		}
	}
	if len(chunks) < 2 {
		t.Fatalf("chunks = %d, want >= 2", len(chunks))
	}
	for i, c := range chunks {
		if c.Heading != "Long" {
			t.Fatalf("chunk %d heading = %q", i, c.Heading)
		}
		if len([]rune(c.Text)) > ChunkMaxRunes {
			t.Fatalf("chunk %d is %d runes", i, len([]rune(c.Text)))
		}
		if i > 0 && c.StartLine <= chunks[i-1].StartLine {
			t.Fatalf("chunk lines not increasing: %+v", chunks)
		}
	}
	first := strings.Split(chunks[0].Text, "\n")
	second := strings.Split(chunks[1].Text, "\n")
	if !strings.Contains(chunks[0].Text, second[0]) {
		t.Fatalf("no line overlap: second starts %q", second[0])
	}
	if first[len(first)-1] == second[0] {
		t.Fatalf("expected several overlapping lines, got one: %q", second[0])
	}
}

func TestIndexDirIsStablePerProject(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	root := t.TempDir()
	dir1, err := IndexDir(root)
	if err != nil {
		t.Fatal(err)
	}
	dir2, err := IndexDir(filepath.Join(root, "."))
	if err != nil {
		t.Fatal(err)
	}
	if dir1 != dir2 {
		t.Fatalf("index dirs differ: %q vs %q", dir1, dir2)
	}
	if !strings.HasPrefix(dir1, filepath.Join(home, ".createcode", "knowledge")) {
		t.Fatalf("index dir = %q", dir1)
	}
	other, _ := IndexDir(t.TempDir())
	if other == dir1 {
		t.Fatal("different projects must use different index dirs")
	}
}

func TestStoreInsideRootIsNotIndexed(t *testing.T) {
	root := t.TempDir()
	writeFile(t, filepath.Join(root, "a.md"), "# Alpha\n\nalpha body\n")
	store := filepath.Join(root, ".createcode", "knowledge", "hash")
	idx, stats := build(t, root, store, false)
	if stats.Files != 1 || idx.Files[0].Path != "a.md" {
		t.Fatalf("files = %+v", idx.Files)
	}
	_, stats = build(t, root, store, false)
	if stats.Files != 1 || stats.Indexed != 0 {
		t.Fatalf("second build stats = %+v", stats)
	}
}

func TestMtimeSkipDoesNotReindex(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, "a.md")
	writeFile(t, path, "# Alpha\n\nalpha\n")
	past := time.Now().Add(-time.Hour).Truncate(time.Second)
	if err := os.Chtimes(path, past, past); err != nil {
		t.Fatal(err)
	}
	store := t.TempDir()
	build(t, root, store, false)
	_, stats := build(t, root, store, false)
	if stats.Indexed != 0 || stats.Skipped != 1 {
		t.Fatalf("stats = %+v", stats)
	}
}
