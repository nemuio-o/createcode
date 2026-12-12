package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"
)

const (
	draftRecordVersion      = 1
	draftMaxCount           = 100
	draftMaxBytes           = 4 << 20
	draftNewSectionMaxBytes = 34 << 20
	draftFileMaxBytes       = 48 << 20
	draftTotalBytes         = 192 << 20
	draftRetention          = 7 * 24 * time.Hour
)

var errDraftStorageUnavailable = errors.New("secure draft recovery is unavailable on this platform")

type draftRecord struct {
	Version   int       `json:"version"`
	ID        string    `json:"id"`
	Kind      string    `json:"kind,omitempty"`
	Server    string    `json:"server"`
	Workspace string    `json:"workspace"`
	Path      string    `json:"path"`
	Base      string    `json:"base"`
	ETag      string    `json:"etag"`
	Draft     string    `json:"draft"`
	UpdatedAt time.Time `json:"updatedAt"`
}

type draftProtector interface {
	Protect([]byte) ([]byte, error)
	Unprotect([]byte) ([]byte, error)
}

type draftStore struct {
	mu        sync.Mutex
	root      string
	protector draftProtector
	now       func() time.Time
}

type encryptedDraft struct {
	Version int    `json:"version"`
	Payload []byte `json:"payload"`
}

func newDraftStore(root string, protector draftProtector) *draftStore {
	return &draftStore{root: root, protector: protector, now: time.Now}
}

func draftID(server, workspace, path string) string {
	sum := sha256.Sum256([]byte(strings.Join([]string{server, workspace, filepath.ToSlash(path)}, "\x00")))
	return hex.EncodeToString(sum[:])
}

func draftRecordID(record draftRecord) string {
	if record.Kind == "" || record.Kind == "workspace" {
		return draftID(record.Server, record.Workspace, record.Path)
	}
	sum := sha256.Sum256([]byte(strings.Join([]string{record.Server, record.Workspace, record.Kind, filepath.ToSlash(record.Path)}, "\x00")))
	return hex.EncodeToString(sum[:])
}

func validDraftIdentity(server, workspace, path string) bool {
	clean := filepath.Clean(filepath.FromSlash(path))
	return len(server) <= 4096 && len(workspace) <= 4096 && len(path) <= 4096 && server != "" && workspace != "" && path != "" && !filepath.IsAbs(clean) && clean != "." && clean != ".." && !strings.HasPrefix(clean, ".."+string(filepath.Separator)) && filepath.ToSlash(clean) == path && !strings.ContainsAny(path, ":\\\x00\r\n")
}

func (s *draftStore) save(record draftRecord) error {
	if s.protector == nil || !validDraftIdentity(record.Server, record.Workspace, record.Path) || (record.Kind != "" && record.Kind != "workspace" && record.Kind != "new-section" && record.Kind != "live-injection") {
		return errDraftStorageUnavailable
	}
	draftLimit := draftMaxBytes
	if record.Kind == "new-section" {
		draftLimit = draftNewSectionMaxBytes
	}
	if len(record.Draft) > draftLimit || len(record.Base) > draftMaxBytes || len(record.ETag) == 0 || len(record.ETag) > 1024 {
		return errors.New("draft exceeds secure recovery limits")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := os.MkdirAll(s.root, 0700); err != nil {
		return err
	}
	now := s.now()
	record.Version = draftRecordVersion
	record.ID = draftRecordID(record)
	record.UpdatedAt = now.UTC()
	plain, err := json.Marshal(record)
	if err != nil {
		return err
	}
	ciphertext, err := s.protector.Protect(plain)
	if err != nil {
		return err
	}
	encoded, err := json.Marshal(encryptedDraft{Version: draftRecordVersion, Payload: ciphertext})
	if err != nil {
		return err
	}
	if len(encoded) > draftFileMaxBytes {
		return errors.New("encrypted draft exceeds secure recovery limits")
	}
	if err := s.prune(now, record.ID, len(encoded)); err != nil {
		return err
	}
	return atomicWrite(filepath.Join(s.root, record.ID+".draft"), encoded)
}

func (s *draftStore) list(server, workspace string) ([]draftRecord, error) {
	return s.listKind(server, workspace, "workspace")
}

func (s *draftStore) listKind(server, workspace, kind string) ([]draftRecord, error) {
	if s.protector == nil {
		return nil, errDraftStorageUnavailable
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	entries, err := os.ReadDir(s.root)
	if errors.Is(err, os.ErrNotExist) {
		return []draftRecord{}, nil
	}
	if err != nil {
		return nil, err
	}
	now := s.now()
	records := make([]draftRecord, 0)
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".draft") {
			continue
		}
		path := filepath.Join(s.root, entry.Name())
		info, err := entry.Info()
		if err != nil {
			return nil, err
		}
		if info.Size() > draftFileMaxBytes {
			return nil, errors.New("secure draft record is oversized")
		}
		data, err := os.ReadFile(path)
		if err != nil {
			return nil, err
		}
		var envelope encryptedDraft
		if err := json.Unmarshal(data, &envelope); err != nil || envelope.Version != draftRecordVersion {
			return nil, errors.New("secure draft record is damaged or unsupported")
		}
		plain, err := s.protector.Unprotect(envelope.Payload)
		if err != nil {
			return nil, errors.New("secure draft record could not be decrypted")
		}
		var record draftRecord
		if err := json.Unmarshal(plain, &record); err != nil || record.Version != draftRecordVersion || record.ID != strings.TrimSuffix(entry.Name(), ".draft") || record.ID != draftRecordID(record) {
			return nil, errors.New("secure draft record failed integrity validation")
		}
		if now.Sub(record.UpdatedAt) > draftRetention {
			if err := os.Remove(path); err != nil && !errors.Is(err, os.ErrNotExist) {
				return nil, err
			}
			continue
		}
		recordKind := record.Kind
		if recordKind == "" {
			recordKind = "workspace"
		}
		draftLimit := draftMaxBytes
		if recordKind == "new-section" {
			draftLimit = draftNewSectionMaxBytes
		}
		if len(record.Draft) > draftLimit || len(record.Base) > draftMaxBytes {
			return nil, errors.New("secure draft record exceeds its recovery limits")
		}
		if record.Server == server && (workspace == "" || record.Workspace == workspace) && recordKind == kind {
			records = append(records, record)
		}
	}
	sort.Slice(records, func(i, j int) bool { return records[i].UpdatedAt.After(records[j].UpdatedAt) })
	return records, nil
}

func (s *draftStore) deleteKind(id, kind string) error {
	if s.protector == nil || len(id) != 64 {
		return errDraftStorageUnavailable
	}
	if _, err := hex.DecodeString(id); err != nil {
		return errDraftStorageUnavailable
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	path := filepath.Join(s.root, id+".draft")
	data, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	var envelope encryptedDraft
	if err := json.Unmarshal(data, &envelope); err != nil || envelope.Version != draftRecordVersion {
		return errors.New("secure draft record is damaged or unsupported")
	}
	plain, err := s.protector.Unprotect(envelope.Payload)
	if err != nil {
		return errors.New("secure draft record could not be decrypted")
	}
	var record draftRecord
	if err := json.Unmarshal(plain, &record); err != nil || record.ID != id || record.ID != draftRecordID(record) {
		return errors.New("secure draft record failed integrity validation")
	}
	recordKind := record.Kind
	if recordKind == "" {
		recordKind = "workspace"
	}
	if recordKind != kind {
		return errors.New("secure draft record kind mismatch")
	}
	if err := os.Remove(path); errors.Is(err, os.ErrNotExist) {
		return nil
	} else {
		return err
	}
}

func (s *draftStore) delete(id string) error {
	if s.protector == nil || len(id) != 64 {
		return errDraftStorageUnavailable
	}
	if _, err := hex.DecodeString(id); err != nil {
		return errDraftStorageUnavailable
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	err := os.Remove(filepath.Join(s.root, id+".draft"))
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	return err
}

func (s *draftStore) prune(now time.Time, replacing string, incoming int) error {
	entries, err := os.ReadDir(s.root)
	if err != nil {
		return err
	}
	var count int
	var total int64
	for _, entry := range entries {
		if entry.IsDir() || !strings.HasSuffix(entry.Name(), ".draft") {
			continue
		}
		info, err := entry.Info()
		if err != nil {
			return err
		}
		if now.Sub(info.ModTime()) > draftRetention {
			if err := os.Remove(filepath.Join(s.root, entry.Name())); err != nil {
				return err
			}
			continue
		}
		if entry.Name() == replacing+".draft" {
			continue
		}
		count++
		total += info.Size()
	}
	if count+1 > draftMaxCount || total+int64(incoming) > draftTotalBytes {
		return fmt.Errorf("secure recovery store is full; existing drafts were kept")
	}
	return nil
}

func atomicWrite(path string, data []byte) error {
	temporary, err := os.CreateTemp(filepath.Dir(path), ".draft-*.tmp")
	if err != nil {
		return err
	}
	tempName := temporary.Name()
	defer os.Remove(tempName)
	if _, err := temporary.Write(data); err != nil {
		temporary.Close()
		return err
	}
	if err := temporary.Sync(); err != nil {
		temporary.Close()
		return err
	}
	if err := temporary.Close(); err != nil {
		return err
	}
	return replaceDraft(tempName, path)
}
