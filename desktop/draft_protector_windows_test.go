//go:build windows

package main

import (
	"bytes"
	"os"
	"path/filepath"
	"testing"
	"unsafe"

	"golang.org/x/sys/windows"
)

func TestDPAPIProtectsDraftForCurrentUser(t *testing.T) {
	plain := []byte("private recovery sentinel")
	ciphertext, err := protectDraft(plain)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(ciphertext, plain) {
		t.Fatal("DPAPI ciphertext contains the plaintext")
	}
	opened, err := unprotectDraft(ciphertext)
	if err != nil || !bytes.Equal(opened, plain) {
		t.Fatalf("current-user DPAPI round trip failed: %q, %v", opened, err)
	}
	ciphertext[len(ciphertext)/2] ^= 0xFF
	if _, err := unprotectDraft(ciphertext); err == nil {
		t.Fatal("tampered ciphertext was accepted")
	}
}

func TestDraftRecoveryDirectoryHasCurrentUserOnlyDACL(t *testing.T) {
	root := filepath.Join(t.TempDir(), "Recovery")
	if err := secureDraftDirectory(root); err != nil {
		t.Fatal(err)
	}
	sd, err := windows.GetNamedSecurityInfo(root, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION|windows.OWNER_SECURITY_INFORMATION)
	if err != nil {
		t.Fatal(err)
	}
	dacl, _, err := sd.DACL()
	if err != nil {
		t.Fatal(err)
	}
	if dacl == nil || dacl.AceCount != 1 {
		t.Fatalf("expected one explicit user ACE, got %#v", dacl)
	}
	var ace *windows.ACCESS_ALLOWED_ACE
	if err := windows.GetAce(dacl, 0, &ace); err != nil {
		t.Fatal(err)
	}
	if ace.Header.AceType != windows.ACCESS_ALLOWED_ACE_TYPE || !(*windows.SID)(unsafe.Pointer(&ace.SidStart)).Equals(userSID(t)) {
		t.Fatal("recovery directory access is not limited to the current user")
	}
	owner, _, err := sd.Owner()
	if err != nil {
		t.Fatal(err)
	}
	if !owner.Equals(userSID(t)) {
		t.Fatal("recovery directory owner is not the current user")
	}
	control, _, err := sd.Control()
	if err != nil {
		t.Fatal(err)
	}
	if control&windows.SE_DACL_PROTECTED == 0 {
		t.Fatal("recovery directory DACL inherits from its parent")
	}
}

func userSID(t *testing.T) *windows.SID {
	t.Helper()
	user, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		t.Fatal(err)
	}
	return user.User.Sid
}

func TestNativeDraftStoreRoundTripsEncryptedAtomicFile(t *testing.T) {
	root := filepath.Join(t.TempDir(), "Recovery")
	if err := secureDraftDirectory(root); err != nil {
		t.Fatal(err)
	}
	store := newDraftStore(root, userDraftProtector{})
	record := testRecord()
	record.ID = draftID(record.Server, record.Workspace, record.Path)
	if err := store.save(record); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, record.ID+".draft")
	onDisk, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(onDisk, []byte(record.Draft)) || bytes.Contains(onDisk, []byte(record.Base)) {
		t.Fatal("plaintext draft was written to disk")
	}
	record.Draft = "second version"
	if err := store.save(record); err != nil {
		t.Fatal(err)
	}
	items, err := store.list(record.Server, record.Workspace)
	if err != nil || len(items) != 1 || items[0].Draft != record.Draft {
		t.Fatalf("atomic replacement did not restore latest content: %#v %v", items, err)
	}
	entries, err := os.ReadDir(root)
	if err != nil || len(entries) != 1 || entries[0].Name() != record.ID+".draft" {
		t.Fatalf("temporary data remained after commit: %#v %v", entries, err)
	}
	if err := store.delete(record.ID); err != nil {
		t.Fatal(err)
	}
	items, err = store.list(record.Server, record.Workspace)
	if err != nil || len(items) != 0 {
		t.Fatalf("delete failed: %#v %v", items, err)
	}
}
