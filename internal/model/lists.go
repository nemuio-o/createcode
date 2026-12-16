package model

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sort"
	"sync"
	"time"

	"github.com/nemuio-o/createcode/internal/config"
)

type listEntry struct {
	UpdatedAt time.Time `json:"updatedAt"`
	Models    []Listed  `json:"models"`
}

type listFile struct {
	Providers map[string]listEntry `json:"providers"`
}

var (
	listsMu    sync.Mutex
	listsCache struct {
		path    string
		modTime time.Time
		size    int64
		data    listFile
		loaded  bool
	}
)

func modelListsPath() string {
	cfg := config.UserConfigPath()
	if cfg == "" {
		return ""
	}
	return filepath.Join(filepath.Dir(cfg), "model-lists.json")
}

func emptyListFile() listFile {
	return listFile{Providers: map[string]listEntry{}}
}

func copyListed(models []Listed) []Listed {
	if models == nil {
		return nil
	}
	return append([]Listed(nil), models...)
}

func loadListsLocked() listFile {
	path := modelListsPath()
	if path == "" {
		return emptyListFile()
	}
	info, err := os.Stat(path)
	if err != nil {
		listsCache.path = path
		listsCache.modTime = time.Time{}
		listsCache.size = 0
		listsCache.data = emptyListFile()
		listsCache.loaded = true
		return listsCache.data
	}
	if listsCache.loaded && listsCache.path == path && listsCache.modTime.Equal(info.ModTime()) && listsCache.size == info.Size() {
		return listsCache.data
	}
	raw, err := os.ReadFile(path)
	data := emptyListFile()
	if err == nil {
		var parsed listFile
		if json.Unmarshal(raw, &parsed) == nil && parsed.Providers != nil {
			data = parsed
		}
	}
	listsCache.path = path
	listsCache.modTime = info.ModTime()
	listsCache.size = info.Size()
	listsCache.data = data
	listsCache.loaded = true
	return data
}

func writeListsLocked(data listFile) error {
	path := modelListsPath()
	if path == "" {
		return errors.New("cannot locate the user config directory")
	}
	if data.Providers == nil {
		data.Providers = map[string]listEntry{}
	}
	raw, err := json.Marshal(data)
	if err != nil {
		return err
	}
	dir := filepath.Dir(path)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".model-lists-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer os.Remove(tmpName)
	if err = tmp.Chmod(0o600); err == nil {
		_, err = tmp.Write(raw)
	}
	if err == nil {
		err = tmp.Sync()
	}
	closeErr := tmp.Close()
	if err == nil {
		err = closeErr
	}
	if err != nil {
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		return err
	}
	info, err := os.Stat(path)
	if err == nil {
		listsCache.path = path
		listsCache.modTime = info.ModTime()
		listsCache.size = info.Size()
		listsCache.data = data
		listsCache.loaded = true
	}
	return nil
}

func SaveList(provider string, models []Listed) error {
	listsMu.Lock()
	defer listsMu.Unlock()
	data := loadListsLocked()
	next := make(map[string]listEntry, len(data.Providers)+1)
	for name, entry := range data.Providers {
		next[name] = entry
	}
	next[provider] = listEntry{UpdatedAt: time.Now().UTC(), Models: copyListed(models)}
	return writeListsLocked(listFile{Providers: next})
}

func List(provider string) ([]Listed, time.Time, bool) {
	listsMu.Lock()
	defer listsMu.Unlock()
	data := loadListsLocked()
	entry, ok := data.Providers[provider]
	if !ok {
		return nil, time.Time{}, false
	}
	return copyListed(entry.Models), entry.UpdatedAt, true
}

func DropList(provider string) error {
	listsMu.Lock()
	defer listsMu.Unlock()
	data := loadListsLocked()
	if _, ok := data.Providers[provider]; !ok {
		return nil
	}
	next := make(map[string]listEntry, len(data.Providers))
	for name, entry := range data.Providers {
		if name == provider {
			continue
		}
		next[name] = entry
	}
	return writeListsLocked(listFile{Providers: next})
}

func learnedModel(id string) (Listed, bool) {
	if id == "" {
		return Listed{}, false
	}
	listsMu.Lock()
	defer listsMu.Unlock()
	data := loadListsLocked()
	names := make([]string, 0, len(data.Providers))
	for name := range data.Providers {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		for _, listed := range data.Providers[name].Models {
			if listed.ID == id {
				return listed, true
			}
		}
	}
	return Listed{}, false
}
