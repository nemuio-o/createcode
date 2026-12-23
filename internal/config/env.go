package config

import (
	"os"
	"strconv"
	"strings"
)

func BudgetFromEnv() int {
	if v := strings.TrimSpace(os.Getenv("CREATECODE_BUDGET")); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			return n
		}
	}
	return 0
}

func CompactFromEnv() int {
	if v := strings.TrimSpace(os.Getenv("CREATECODE_COMPACT")); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n >= 0 {
			return n
		}
	}
	return 60
}

// RetriesConfigured reports whether the operator chose a retry count, 0 included.
func RetriesConfigured() bool { return strings.TrimSpace(os.Getenv("CREATECODE_RETRIES")) != "" }

func RetriesFromEnv() int {
	if v := strings.TrimSpace(os.Getenv("CREATECODE_RETRIES")); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			return n
		}
	}
	return 0
}
