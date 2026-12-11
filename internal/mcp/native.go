package mcp

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"strings"
)

const maxNativeName = 64

// NativeName builds the tool name exposed to the agent for a server tool:
// mcp__<server>__<tool>, sanitized so it is a valid tool identifier.
func NativeName(server, tool string) string {
	name := "mcp__" + sanitizeName(server) + "__" + sanitizeName(tool)
	if len(name) > maxNativeName {
		sum := sha256.Sum256([]byte(name))
		name = name[:maxNativeName-9] + "_" + hex.EncodeToString(sum[:4])
	}
	return name
}

func sanitizeName(in string) string {
	var sb strings.Builder
	for _, r := range in {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9', r == '_', r == '-':
			sb.WriteRune(r)
		default:
			sb.WriteByte('_')
		}
	}
	out := strings.Trim(sb.String(), "_")
	if out == "" {
		return "tool"
	}
	return out
}

// DedupeName appends a numeric suffix until the name is unused.
func DedupeName(name string, taken map[string]bool) string {
	if !taken[name] {
		taken[name] = true
		return name
	}
	for i := 2; ; i++ {
		candidate := fmt.Sprintf("%s_%d", name, i)
		if !taken[candidate] {
			taken[candidate] = true
			return candidate
		}
	}
}
