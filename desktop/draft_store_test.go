package main

import (
	"bytes"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
)

type testDraftProtector struct{}

func (testDraftProtector) Protect(value []byte) ([]byte, error) {
	result := append([]byte("test-protected:"), value...)
	for index := len("test-protected:"); index < len(result); index++ {
		result[index] ^= 0xA5
	}
	return result, nil
}

func (testDraftProtector) Unprotect(value []byte) ([]byte, error) {
	prefix := []byte("test-protected:")
	if !bytes.HasPrefix(value, prefix) {
		return nil, errors.New("invalid test ciphertext")
	}
	result := append([]byte(nil), value[len(prefix):]...)
	for index := range result {
		result[index] ^= 0xA5
	}
	return result, nil
}

func testStore(t *testing.T) *draftStore {
	t.Helper()
	return newDraftStore(t.TempDir(), testDraftProtector{})
}

func testRecord() draftRecord {
	return draftRecord{Server: "http://127.0.0.1:8090", Workspace: "C:/work/a", Path: "main.go", Base: "base sentinel", ETag: "\"etag-1\"", Draft: "draft sentinel"}
}

func TestDraftStoreEncryptsAndScopesRecovery(t *testing.T) {
	store := testStore(t)
	record := testRecord()
	if err := store.save(record); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(filepath.Join(store.root, draftID(record.Server, record.Workspace, record.Path)+".draft"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data), record.Draft) || strings.Contains(string(data), record.Base) {
		t.Fatal("draft content appeared in the on-disk record")
	}
	items, err := store.list(record.Server, record.Workspace)
	if err != nil || len(items) != 1 || items[0].Draft != record.Draft || items[0].Base != record.Base {
		t.Fatalf("same identity did not restore: %#v, %v", items, err)
	}
	items, err = store.list(record.Server, "C:/work/b")
	if err != nil || len(items) != 0 {
		t.Fatalf("workspace isolation failed: %#v, %v", items, err)
	}
	items, err = store.list("http://127.0.0.1:8091", record.Workspace)
	if err != nil || len(items) != 0 {
		t.Fatalf("server isolation failed: %#v, %v", items, err)
	}
}

func TestDraftStoreSeparatesWorkspaceAndNewSectionRecords(t *testing.T) {
	store := testStore(t)
	workspaceRecord := testRecord()
	newSectionRecord := draftRecord{
		Kind: "new-section", Server: workspaceRecord.Server, Workspace: workspaceRecord.Workspace,
		Path: "new-sections/section-1.json", ETag: "new-section-v1", Draft: `{"text":"private prompt"}`,
	}
	if err := store.save(workspaceRecord); err != nil {
		t.Fatal(err)
	}
	if err := store.save(newSectionRecord); err != nil {
		t.Fatal(err)
	}
	workspace, err := store.list(workspaceRecord.Server, workspaceRecord.Workspace)
	if err != nil || len(workspace) != 1 || workspace[0].Kind == "new-section" {
		t.Fatalf("workspace recovery leaked new-section record: %#v, %v", workspace, err)
	}
	sections, err := store.listKind(workspaceRecord.Server, workspaceRecord.Workspace, "new-section")
	if err != nil || len(sections) != 1 || sections[0].Draft != newSectionRecord.Draft {
		t.Fatalf("new-section recovery did not round trip: %#v, %v", sections, err)
	}
	if sections[0].ID == workspace[0].ID {
		t.Fatal("different recovery purposes shared an identifier")
	}
}

func TestDraftStoreAllowsBoundedImageRecoveryOnlyForNewSections(t *testing.T) {
	store := testStore(t)
	large := strings.Repeat("A", 5<<20)
	newSection := draftRecord{Kind: "new-section", Server: "http://127.0.0.1:8090", Workspace: "pending:section-large", Path: "new-sections/section-large.json", ETag: "new-section-v1", Draft: large}
	if err := store.save(newSection); err != nil {
		t.Fatalf("bounded new-section attachment recovery was rejected: %v", err)
	}
	recovered, err := store.listKind(newSection.Server, "", "new-section")
	if err != nil || len(recovered) != 1 || recovered[0].Draft != large {
		t.Fatalf("large encrypted recovery did not round trip: entries=%d err=%v", len(recovered), err)
	}
	workspace := testRecord()
	workspace.Draft = large
	if err := store.save(workspace); err == nil {
		t.Fatal("workspace recovery unexpectedly inherited the larger New section limit")
	}
}

func TestDraftStoreSeparatesLiveInjectionRecovery(t *testing.T) {
	store := testStore(t)
	workspaceRecord := testRecord()
	injection := draftRecord{
		Kind: "live-injection", Server: workspaceRecord.Server, Workspace: "session:ses-1",
		Path: "live-injections/request-1.json", ETag: "live-injection-v1", Draft: `{"text":"private instruction"}`,
	}
	if err := store.save(injection); err != nil {
		t.Fatal(err)
	}
	items, err := store.list(injection.Server, injection.Workspace)
	if err != nil || len(items) != 0 {
		t.Fatalf("workspace recovery leaked live-injection record: %#v, %v", items, err)
	}
	items, err = store.listKind(injection.Server, "", "live-injection")
	if err != nil || len(items) != 1 || items[0].Draft != injection.Draft || items[0].Workspace != injection.Workspace {
		t.Fatalf("live-injection recovery did not round trip: %#v, %v", items, err)
	}
	if err := store.deleteKind(items[0].ID, "new-section"); err == nil {
		t.Fatal("live-injection record was deleted through a different recovery kind")
	}
}

func TestDraftStoreRejectsCorruptionAndTraversal(t *testing.T) {
	store := testStore(t)
	if err := store.save(testRecord()); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(store.root, draftID("http://127.0.0.1:8090", "C:/work/a", "main.go")+".draft")
	if err := os.WriteFile(path, []byte("truncated"), 0600); err != nil {
		t.Fatal(err)
	}
	if _, err := store.list("http://127.0.0.1:8090", "C:/work/a"); err == nil {
		t.Fatal("corrupted record was accepted")
	}
	record := testRecord()
	record.Path = "../private.txt"
	if err := store.save(record); err == nil {
		t.Fatal("path traversal identity was accepted")
	}
}

func TestDraftStoreExpiresAndDeletesRecords(t *testing.T) {
	store := testStore(t)
	record := testRecord()
	if err := store.save(record); err != nil {
		t.Fatal(err)
	}
	store.now = func() time.Time { return time.Now().Add(draftRetention + time.Hour) }
	items, err := store.list(record.Server, record.Workspace)
	if err != nil || len(items) != 0 {
		t.Fatalf("expired draft remained visible: %#v, %v", items, err)
	}
	if err := store.delete(draftID(record.Server, record.Workspace, record.Path)); err != nil {
		t.Fatal(err)
	}
}

func TestDraftStoreIsUnavailableWithoutProtector(t *testing.T) {
	store := newDraftStore(t.TempDir(), nil)
	if err := store.save(testRecord()); !errors.Is(err, errDraftStorageUnavailable) {
		t.Fatalf("save should fail closed, got %v", err)
	}
	if _, err := store.list("server", "workspace"); !errors.Is(err, errDraftStorageUnavailable) {
		t.Fatalf("list should fail closed, got %v", err)
	}
}

func TestNativeDraftStorageFailsClosedOutsideWindows(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows uses current-user DPAPI storage")
	}
	if _, err := newNativeDraftStore(); !errors.Is(err, errDraftStorageUnavailable) {
		t.Fatalf("native storage should fail closed, got %v", err)
	}
}

func TestDraftStoreDoesNotEvictUnexpiredDraftsWhenFull(t *testing.T) {
	store := testStore(t)
	for index := 0; index < draftMaxCount; index++ {
		record := testRecord()
		record.Path = fmt.Sprintf("file-%d.txt", index)
		if err := store.save(record); err != nil {
			t.Fatalf("save draft %d: %v", index, err)
		}
	}
	record := testRecord()
	record.Path = "last.txt"
	if err := store.save(record); err == nil {
		t.Fatal("full recovery store accepted another draft")
	}
	items, err := store.list("http://127.0.0.1:8090", "C:/work/a")
	if err != nil || len(items) != draftMaxCount {
		t.Fatalf("full-store failure removed existing drafts: %d, %v", len(items), err)
	}
}
