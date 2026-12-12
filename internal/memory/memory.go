package memory

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

func Path(root string) string {
	return filepath.Join(root, ".createcode", "memory.md")
}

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
