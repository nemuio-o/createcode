package main

import (
	"strings"
	"testing"
)

func TestRunLangFlagLocalizesUsageError(t *testing.T) {
	prev := uiLang
	defer func() { uiLang = prev }()

	err := runCmd([]string{"--lang", "ja"})
	if err == nil {
		t.Fatal("runCmd(--lang ja) without a prompt = nil error")
	}
	if uiLang != "ja" {
		t.Fatalf("uiLang = %q, want ja", uiLang)
	}
	if !strings.Contains(err.Error(), "使い方") {
		t.Fatalf("error = %q, want the Japanese usage text", err.Error())
	}
}

func TestRunLangFlagEqualsForm(t *testing.T) {
	prev := uiLang
	defer func() { uiLang = prev }()

	err := runCmd([]string{"--lang=ja"})
	if err == nil || !strings.Contains(err.Error(), "使い方") {
		t.Fatalf("error = %v, want the Japanese usage text", err)
	}
}

func TestResolveLangFlagUsesEnvironmentFallback(t *testing.T) {
	prev := uiLang
	defer func() { uiLang = prev }()
	t.Setenv("CREATECODE_LANG", "ja")
	t.Setenv("LANG", "en_US.UTF-8")

	if got := resolveLangFlag(nil); got != "ja" {
		t.Fatalf("resolveLangFlag(nil) = %q, want ja from CREATECODE_LANG", got)
	}
	if got := resolveLangFlag([]string{"--lang", "en"}); got != "en" {
		t.Fatalf("resolveLangFlag(--lang en) = %q, want en", got)
	}
}
