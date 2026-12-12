package cliui

import (
	"os"
	"path/filepath"
	"strings"
)

const maxHistoryEntries = 1000

type History struct {
	entries []string
	pos     int
	draft   string
	path    string
}

func DefaultHistoryPath() string {
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".createcode", "cli-history")
}

func LoadHistory() *History {
	h := &History{path: DefaultHistoryPath()}
	if h.path == "" {
		return h
	}
	data, err := os.ReadFile(h.path)
	if err != nil {
		return h
	}
	for _, line := range strings.Split(string(data), "\n") {
		line = strings.TrimSpace(line)
		if line != "" {
			h.entries = append(h.entries, line)
		}
	}
	if len(h.entries) > maxHistoryEntries {
		h.entries = h.entries[len(h.entries)-maxHistoryEntries:]
	}
	h.pos = len(h.entries)
	return h
}

func (h *History) Add(line string) {
	line = strings.TrimSpace(line)
	if line == "" {
		return
	}
	if len(h.entries) > 0 && h.entries[len(h.entries)-1] == line {
		h.pos = len(h.entries)
		return
	}
	h.entries = append(h.entries, line)
	if len(h.entries) > maxHistoryEntries {
		h.entries = h.entries[len(h.entries)-maxHistoryEntries:]
	}
	h.pos = len(h.entries)
}

func (h *History) Prev(current string) string {
	if len(h.entries) == 0 {
		return current
	}
	if h.pos == len(h.entries) {
		h.draft = current
	}
	if h.pos > 0 {
		h.pos--
	}
	return h.entries[h.pos]
}

func (h *History) Next() string {
	if len(h.entries) == 0 {
		return ""
	}
	if h.pos < len(h.entries)-1 {
		h.pos++
		return h.entries[h.pos]
	}
	h.pos = len(h.entries)
	return h.draft
}

func (h *History) Save() error {
	if h.path == "" {
		return nil
	}
	if err := os.MkdirAll(filepath.Dir(h.path), 0o700); err != nil {
		return err
	}
	body := strings.Join(h.entries, "\n")
	if body != "" {
		body += "\n"
	}
	return os.WriteFile(h.path, []byte(body), 0o600)
}
