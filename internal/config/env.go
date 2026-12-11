package config

import (
	"os"
	"strconv"
	"strings"
)

// BudgetFromEnv returns the token budget from CREATECODE_BUDGET (0 disables).
func BudgetFromEnv() int {
	if v := strings.TrimSpace(os.Getenv("CREATECODE_BUDGET")); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			return n
		}
	}
	return 0
}

// CompactFromEnv returns the history size at which compaction runs
// (CREATECODE_COMPACT, default 60; 0 disables).
func CompactFromEnv() int {
	if v := strings.TrimSpace(os.Getenv("CREATECODE_COMPACT")); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n >= 0 {
			return n
		}
	}
	return 60
}

// RetriesFromEnv returns the per-request retry limit for a failing model
// (CREATECODE_RETRIES, default 0; negative is treated as 0).
func RetriesFromEnv() int {
	if v := strings.TrimSpace(os.Getenv("CREATECODE_RETRIES")); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			return n
		}
	}
	return 0
}
