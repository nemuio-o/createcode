package session

import (
	"context"
	"encoding/base64"
	"path/filepath"
	"testing"

	"github.com/nemuio-o/createcode/internal/provider"
)

const inlineImageTestPNG = "iVBORw0KGgoAAAANSUhEUgAAAAEAAAABCAYAAAAfFcSJAAAADUlEQVR42mP8z8BQDwAEhQGAhKmMIQAAAABJRU5ErkJggg=="

func TestInlineImagesPersistExportImportAndRewind(t *testing.T) {
	ctx := context.Background()
	st, err := Open(filepath.Join(t.TempDir(), "sessions.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer st.Close()

	root := t.TempDir()
	sessionID, err := st.CreateProjectSession(ctx, "inline image history", root, "vision-model")
	if err != nil {
		t.Fatal(err)
	}
	imageBytes, err := base64.StdEncoding.DecodeString(inlineImageTestPNG)
	if err != nil {
		t.Fatal(err)
	}
	firstPath := "browser-upload/sha256-a/reference.png"
	secondPath := "browser-upload/sha256-b/other.png"
	firstImage := provider.Base64ImagePart("image/png", inlineImageTestPNG)
	secondImage := provider.Base64ImagePart("image/png", inlineImageTestPNG)
	messages := []provider.Message{
		{Role: provider.RoleUser, Content: "first image prompt", Attachments: []string{firstPath}, Parts: []provider.ContentPart{provider.TextPart("first image prompt"), firstImage}},
		{Role: provider.RoleAssistant, Content: "first response"},
		{Role: provider.RoleUser, Content: "second image prompt", Attachments: []string{secondPath}, Parts: []provider.ContentPart{provider.TextPart("second image prompt"), secondImage}},
	}
	if err := st.AppendMessages(ctx, sessionID, messages); err != nil {
		t.Fatal(err)
	}
	mediaType, data, err := st.InlineImageByPath(ctx, sessionID, firstPath)
	if err != nil || mediaType != "image/png" || string(data) != string(imageBytes) {
		t.Fatalf("persisted inline image = (%q, %d bytes, %v), want original PNG", mediaType, len(data), err)
	}
	otherSessionID, err := st.CreateProjectSession(ctx, "other inline image session", root, "vision-model")
	if err != nil {
		t.Fatal(err)
	}
	mediaType, data, err = st.InlineImageByPath(ctx, otherSessionID, firstPath)
	if err != nil || mediaType != "" || len(data) != 0 {
		t.Fatalf("another session read inline image: mediaType=%q bytes=%d err=%v", mediaType, len(data), err)
	}

	exported, err := st.Export(ctx, sessionID)
	if err != nil {
		t.Fatal(err)
	}
	if len(exported.InlineImages) != 2 || exported.InlineImages[0].MessageIndex != 0 || exported.InlineImages[1].MessageIndex != 2 {
		t.Fatalf("exported inline image references = %+v", exported.InlineImages)
	}
	importedID, err := st.Import(ctx, exported)
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{firstPath, secondPath} {
		mediaType, data, err := st.InlineImageByPath(ctx, importedID, path)
		if err != nil || mediaType != "image/png" || string(data) != string(imageBytes) {
			t.Fatalf("imported inline image %q = (%q, %d bytes, %v), want original PNG", path, mediaType, len(data), err)
		}
	}

	plan, err := st.PlanRewind(ctx, sessionID, 1)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.ApplyRewind(ctx, plan); err != nil {
		t.Fatal(err)
	}
	mediaType, data, err = st.InlineImageByPath(ctx, sessionID, secondPath)
	if err != nil || mediaType != "" || len(data) != 0 {
		t.Fatalf("rewound inline image remains: mediaType=%q bytes=%d err=%v", mediaType, len(data), err)
	}
}

func TestInlineImageMigrationFromVersion15PreservesHistoryAndStoresNewUploads(t *testing.T) {
	ctx := context.Background()
	dbPath := filepath.Join(t.TempDir(), "sessions.db")
	st, err := Open(dbPath)
	if err != nil {
		t.Fatal(err)
	}
	root := t.TempDir()
	sessionID, err := st.CreateProjectSession(ctx, "legacy image history", root, "vision-model")
	if err != nil {
		t.Fatal(err)
	}
	legacyPath := "browser-upload/legacy/reference.png"
	if err := st.AppendMessages(ctx, sessionID, []provider.Message{{
		Role:        provider.RoleUser,
		Content:     "legacy image prompt",
		Attachments: []string{legacyPath},
	}}); err != nil {
		t.Fatal(err)
	}
	// Model a version-15 database: message attachment references exist, while
	// the version-16 inline-image table has not yet been created.
	if _, err := st.DB().ExecContext(ctx, `DROP TABLE message_inline_images`); err != nil {
		t.Fatal(err)
	}
	if _, err := st.DB().ExecContext(ctx, `DELETE FROM schema_migrations WHERE version=16`); err != nil {
		t.Fatal(err)
	}
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}

	st, err = Open(dbPath)
	if err != nil {
		t.Fatalf("open version-15 database: %v", err)
	}
	defer st.Close()
	messages, err := st.Messages(ctx, sessionID)
	if err != nil || len(messages) != 1 || messages[0].Message.Content != "legacy image prompt" || len(messages[0].Attachments) != 1 || messages[0].Attachments[0] != legacyPath {
		t.Fatalf("legacy message after migration = %+v, err=%v", messages, err)
	}
	mediaType, data, err := st.InlineImageByPath(ctx, sessionID, legacyPath)
	if err != nil || mediaType != "" || len(data) != 0 {
		t.Fatalf("legacy upload unexpectedly recovered: mediaType=%q bytes=%d err=%v", mediaType, len(data), err)
	}

	imageBytes, err := base64.StdEncoding.DecodeString(inlineImageTestPNG)
	if err != nil {
		t.Fatal(err)
	}
	newPath := "browser-upload/new/reference.png"
	if err := st.AppendMessages(ctx, sessionID, []provider.Message{{
		Role:        provider.RoleUser,
		Content:     "new image prompt",
		Attachments: []string{newPath},
		Parts:       []provider.ContentPart{provider.TextPart("new image prompt"), provider.Base64ImagePart("image/png", inlineImageTestPNG)},
	}}); err != nil {
		t.Fatal(err)
	}
	if err := st.Close(); err != nil {
		t.Fatal(err)
	}
	st, err = Open(dbPath)
	if err != nil {
		t.Fatalf("reopen migrated database: %v", err)
	}
	defer st.Close()
	mediaType, data, err = st.InlineImageByPath(ctx, sessionID, newPath)
	if err != nil || mediaType != "image/png" || string(data) != string(imageBytes) {
		t.Fatalf("new upload after migration = (%q, %d bytes, %v), want original PNG", mediaType, len(data), err)
	}
}
