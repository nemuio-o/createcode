// Package knowledge builds a local search index over a project's documents and
// answers ranked queries. The default backend is entirely local; the Searcher
// interface leaves room for remote backends (e.g. Cloudflare AI Search).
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
	// IndexVersion is bumped when the persisted layout changes.
	IndexVersion = 1
	// ChunkMaxRunes is the maximum size of one chunk.
	ChunkMaxRunes = 1200
	// ChunkOverlapRunes is how much neighbouring chunks of a long section share.
	ChunkOverlapRunes = 200
	// MaxFileBytes skips files larger than 2 MiB.
	MaxFileBytes = 2 << 20
	// DefaultLimit is the default number of results.
	DefaultLimit = 10
	// MaxLimit caps the number of results returned by the local searcher.
	MaxLimit = 100
)

// Result is one ranked chunk.
type Result struct {
	Path      string  `json:"path"`
	StartLine int     `json:"startLine"`
	Heading   string  `json:"heading"`
	Snippet   string  `json:"snippet"`
	Score     float64 `json:"score"`
}

// Searcher is the pluggable query backend.
type Searcher interface {
	// Name identifies the backend.
	Name() string
	// Search returns at most limit results, best first.
	Search(ctx context.Context, query string, limit int) ([]Result, error)
}

// FileRecord ties a source file to the chunks indexed from it so unchanged
// files can be skipped on the next update.
type FileRecord struct {
	Path    string `json:"path"`
	Size    int64  `json:"size"`
	ModTime int64  `json:"mod_time"`
}

// Chunk is one indexed section fragment.
type Chunk struct {
	Path      string `json:"path"`
	StartLine int    `json:"start_line"`
	Heading   string `json:"heading"`
	Text      string `json:"text"`
}

// Index is the persisted document index.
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

// excludedDir reports directories that are never indexed.
func excludedDir(name string) bool {
	switch name {
	case ".git", "node_modules", "work":
		return true
	}
	return false
}

// canonicalRoot makes the project path stable so the same checkout gets the
// same index directory.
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

// ProjectHash is the short, filesystem-safe hash of a project root.
func ProjectHash(root string) (string, error) {
	canon, err := canonicalRoot(root)
	if err != nil {
		return "", err
	}
	sum := sha256.Sum256([]byte(canon))
	return hex.EncodeToString(sum[:])[:16], nil
}

// IndexDir returns ~/.createcode/knowledge/<projectHash>.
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

// Searcher returns a local backend over the index.
func (ix *Index) Searcher() Searcher { return &LocalSearcher{Index: ix} }

// LoadIndex reads an index from dir. A corrupt or incompatible index is an
// error; callers rebuilding the index treat it as empty.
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

// Save writes the index atomically to dir/index.json.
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
