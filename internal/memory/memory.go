// Package memory stores notes that are loaded into the agent's system prompt
// on every run. Notes resolve from session to project to global (see
// hierarchy.go for the layered API).
package memory

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// Path returns <root>/.createcode/memory.md.
func Path(root string) string {
	return filepath.Join(root, ".createcode", "memory.md")
}

// Load returns the memory file's contents, or "" when it does not exist.
func Load(root string) (string, error) {
	b, err := os.ReadFile(Path(root))
	if err != nil {
		if os.IsNotExist(err) {
			return "", nil
		}
		return "", err
	}
	return string(b), nil
}

// Append adds "- <text>" to the memory file, creating it with a header if needed.
// Existing content is preserved. A blank text is an error.
func Append(root, text string) error {
	text = strings.Join(strings.Fields(text), " ")
	if text == "" {
		return fmt.Errorf("empty memory text")
	}
	if err := os.MkdirAll(filepath.Dir(Path(root)), 0o755); err != nil {
		return err
	}
	existing, err := os.ReadFile(Path(root))
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	content := string(existing)
	if strings.TrimSpace(content) == "" {
		content = "# Memory\n"
	} else if !strings.Contains(content, "# Memory") {
		content = "# Memory\n\n" + strings.TrimLeft(content, "\n")
	}
	if !strings.HasSuffix(content, "\n") {
		content += "\n"
	}
	content += "- " + text + "\n"
	return writeFileAtomic(Path(root), []byte(content), 0o644)
}
