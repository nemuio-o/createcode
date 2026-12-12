package knowledge

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"time"
)

const (
	IndexVersion = 1

	ChunkMaxRunes = 1200

	ChunkOverlapRunes = 200

	MaxFileBytes = 2 << 20

	DefaultLimit = 10

	MaxLimit = 100
)

type Result struct {
	Path      string  `json:"path"`
	StartLine int     `json:"startLine"`
	Heading   string  `json:"heading"`
	Snippet   string  `json:"snippet"`
	Score     float64 `json:"score"`
}

type Searcher interface {
	Name() string

	Search(ctx context.Context, query string, limit int) ([]Result, error)
}

type FileRecord struct {
	Path    string `json:"path"`
	Size    int64  `json:"size"`
	ModTime int64  `json:"mod_time"`
}

type Chunk struct {
	Path      string `json:"path"`
	StartLine int    `json:"start_line"`
	Heading   string `json:"heading"`
	Text      string `json:"text"`
}

type Index struct {
	Version   int          `json:"version"`
	Root      string       `json:"root"`
	UpdatedAt int64        `json:"updated_at"`
	Files     []FileRecord `json:"files"`
	Chunks    []Chunk      `json:"chunks"`
}

var indexExtensions = map[string]bool{
	".md":   true,
	".txt":  true,
	".go":   true,
	".ts":   true,
	".tsx":  true,
	".json": true,
	".yaml": true,
}

func supportedFile(name string) bool {
	return indexExtensions[strings.ToLower(filepath.Ext(name))]
}

func excludedDir(name string) bool {
	switch name {
	case ".git", "node_modules", "work":
		return true
	}
	return false
}

func canonicalRoot(root string) (string, error) {
	abs, err := filepath.Abs(root)
	if err != nil {
		return "", err
	}
	abs = filepath.Clean(abs)
	if real, err := filepath.EvalSymlinks(abs); err == nil {
		abs = filepath.Clean(real)
	}
	if runtime.GOOS == "windows" {
		abs = strings.ToLower(abs)
	}
	return abs, nil
}

func ProjectHash(root string) (string, error) {
	canon, err := canonicalRoot(root)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256([]byte(canon))
	return hex.EncodeToString(sum[:])[:16], nil
}

func IndexDir(root string) (string, error) {
	hash, err := ProjectHash(root)
	if err != nil {
		return "", err
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("resolve home directory: %w", err)
	}
	return filepath.Join(home, ".createcode", "knowledge", hash), nil
}

func (ix *Index) Searcher() Searcher { return &LocalSearcher{Index: ix} }

func LoadIndex(dir string) (*Index, error) {
	data, err := os.ReadFile(filepath.Join(dir, "index.json"))
	if err != nil {
		return nil, err
	}
	var ix Index
	if err := json.Unmarshal(data, &ix); err != nil {
		return nil, fmt.Errorf("decode knowledge index: %w", err)
	}
	if ix.Version != IndexVersion {
		return nil, fmt.Errorf("knowledge index version %d is not supported", ix.Version)
	}
	return &ix, nil
}

func (ix *Index) Save(dir string) error {
	ix.Version = IndexVersion
	ix.UpdatedAt = time.Now().Unix()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	data, err := json.Marshal(ix)
	if err != nil {
		return err
	}
	data = append(data, '\n')
	tmp, err := os.CreateTemp(dir, "index-*.tmp")
	if err != nil {
		return err
	}
	name := tmp.Name()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		_ = os.Remove(name)
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(name)
		return err
	}
	if err := os.Rename(name, filepath.Join(dir, "index.json")); err != nil {
		_ = os.Remove(name)
		return err
	}
	return nil
}
