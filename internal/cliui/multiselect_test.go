package cliui

import (
	"bufio"
	"errors"
	"io"
	"os"
	"reflect"
	"strings"
	"testing"
)

func multiSelectInput(t *testing.T, input string) (*Terminal, *os.File) {
	t.Helper()
	term, out := newTestTerminal(t, input)
	return term, out
}

func TestMultiSelectTogglesAndConfirms(t *testing.T) {
	term, out := multiSelectInput(t, " \x1b[B \r")
	items := []Item{{Label: "alpha"}, {Label: "beta"}}
	got, err := multiSelectKeys(bufio.NewReader(term.In), term, "Pick", items, true)
	if err != nil {
		t.Fatal(err)
	}
	if want := []int{0, 1}; !reflect.DeepEqual(got, want) {
		t.Fatalf("selected = %v, want %v", got, want)
	}
	body, _ := os.ReadFile(out.Name())
	if !strings.Contains(string(body), "[x] alpha") || !strings.Contains(string(body), "[x] beta") {
		t.Fatalf("rendered output missing checked boxes: %q", string(body))
	}
}

func TestMultiSelectRequiresOneUnlessOptional(t *testing.T) {
	term, _ := multiSelectInput(t, "\r \r")
	got, err := multiSelectKeys(bufio.NewReader(term.In), term, "Pick", []Item{{Label: "alpha"}}, true)
	if err != nil || !reflect.DeepEqual(got, []int{0}) {
		t.Fatalf("required selection = %v %v", got, err)
	}

	term, _ = multiSelectInput(t, "\r")
	got, err = multiSelectKeys(bufio.NewReader(term.In), term, "Pick", []Item{{Label: "alpha"}}, false)
	if err != nil || len(got) != 0 {
		t.Fatalf("optional empty selection = %v %v", got, err)
	}
}

func TestMultiSelectEscCancels(t *testing.T) {
	term, _ := multiSelectInput(t, "\x1b")
	_, err := multiSelectKeys(bufio.NewReader(term.In), term, "Pick", []Item{{Label: "alpha"}}, true)
	if !errors.Is(err, io.EOF) {
		t.Fatalf("err = %v, want io.EOF", err)
	}
}

func TestMultiSelectCursorBounds(t *testing.T) {
	term, _ := multiSelectInput(t, "\x1b[A \x1b[B\x1b[B \r")
	got, err := multiSelectKeys(bufio.NewReader(term.In), term, "Pick", []Item{{Label: "alpha"}, {Label: "beta"}}, false)
	if err != nil {
		t.Fatal(err)
	}
	if want := []int{0, 1}; !reflect.DeepEqual(got, want) {
		t.Fatalf("selected = %v, want both items", got)
	}
}
