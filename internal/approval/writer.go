// Package approval decides whether a tool call may run. It supports an
// interactive CLI approver and a policy overlay, and a persistent writer for
// "allow always" decisions.
package approval

import (
	"os"
	"path/filepath"
	"strings"
)

// AppendPermission appends a "key=value" line to <root>/.createcode/permissions,
// preserving existing lines/comments, via an atomic replace. It is a no-op when
// the exact line already exists (so allow-always is idempotent).
func AppendPermission(root, key, value string) error {
	line := key + "=" + value
	dir := filepath.Join(root, ".createcode")
	path := filepath.Join(dir, "permissions")
	data, err := os.ReadFile(path)
	if err != nil && !os.IsNotExist(err) {
		return err
	}
	for _, existing := range strings.Split(string(data), "\n") {
		if strings.TrimSpace(existing) == line {
			return nil
		}
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	updated := string(data)
	if updated != "" && !strings.HasSuffix(updated, "\n") {
		updated += "\n"
	}
	updated += line + "\n"
	tmp, err := os.CreateTemp(dir, "permissions-*.tmp")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	if _, err := tmp.WriteString(updated); err != nil {
		tmp.Close()
		os.Remove(tmpName)
		return err
	}
	if err := tmp.Close(); err != nil {
		os.Remove(tmpName)
		return err
	}
	return os.Rename(tmpName, path)
}
