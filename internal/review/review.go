// Package review stores review comments on changed files, keyed by path and
// line, in <root>/.createcode/comments.json.
package review

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"time"
)

// Comment is one review note on a file (line 0 means file-level).
type Comment struct {
	ID      int    `json:"id"`
	Path    string `json:"path"`
	Line    int    `json:"line"`
	Text    string `json:"text"`
	Created int64  `json:"created"`
}

func storePath(root string) string {
	return filepath.Join(root, ".createcode", "comments.json")
}

// Load reads all comments (missing/invalid => empty).
func Load(root string) []Comment {
	data, err := os.ReadFile(storePath(root))
	if err != nil {
		return nil
	}
	var out []Comment
	if json.Unmarshal(data, &out) != nil {
		return nil
	}
	return out
}

// Save atomically writes comments to <root>/.createcode/comments.json.
func Save(root string, comments []Comment) error {
	data, err := json.MarshalIndent(comments, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	dir := filepath.Join(root, ".createcode")
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, "comments-*.tmp")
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
	if err := os.Rename(name, storePath(root)); err != nil {
		_ = os.Remove(name)
		return err
	}
	return nil
}

// Add appends a comment (assigning the next id) and persists it.
func Add(root, path string, line int, text string, now time.Time) (Comment, error) {
	if path == "" || text == "" {
		return Comment{}, fmt.Errorf("path and text are required")
	}
	comments := Load(root)
	max := 0
	for _, c := range comments {
		if c.ID > max {
			max = c.ID
		}
	}
	c := Comment{ID: max + 1, Path: filepath.ToSlash(path), Line: line, Text: text, Created: now.UnixMilli()}
	comments = append(comments, c)
	if err := Save(root, comments); err != nil {
		return Comment{}, err
	}
	return c, nil
}

// List returns comments, optionally filtered to one path.
func List(root, path string) []Comment {
	all := Load(root)
	if path == "" {
		return all
	}
	path = filepath.ToSlash(path)
	var out []Comment
	for _, c := range all {
		if c.Path == path {
			out = append(out, c)
		}
	}
	return out
}
