package main

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestRunIncludeErrors(t *testing.T) {
	t.Setenv("CREATECODE_USER_CONFIG", filepath.Join(t.TempDir(), "none"))
	if err := runCmd([]string{"--include"}); err == nil {
		t.Fatal("missing value = nil error")
	}
	if err := runCmd([]string{"--include", "definitely-missing-xyz.txt", "hi"}); err == nil || !strings.Contains(err.Error(), "include") {
		t.Fatalf("missing file err = %v", err)
	}
	if err := runCmd([]string{"--include", "../escape.txt", "hi"}); err == nil || !strings.Contains(err.Error(), "escape") {
		t.Fatalf("escape err = %v", err)
	}
	if err := runCmd([]string{"--include=", "hi"}); err == nil {
		t.Fatal("empty value = nil error")
	}
}
