package cliui

import (
	"reflect"
	"testing"
)

func TestFilterItemsKeepsHeaderBeforeGroup(t *testing.T) {
	items := []Item{
		{Header: true, Label: "alpha"},
		{Label: "A1"},
		{Label: "A2", Detail: "a-detail"},
		{Header: true, Label: "beta"},
		{Label: "B1", Detail: "b-detail"},
	}
	rows, selectable := filterItems(items, "")
	if want := []int{0, 1, 2, 3, 4}; !reflect.DeepEqual(rows, want) {
		t.Fatalf("rows = %v, want %v", rows, want)
	}
	if want := []int{1, 2, 4}; !reflect.DeepEqual(selectable, want) {
		t.Fatalf("selectable = %v, want %v", selectable, want)
	}

	rows, selectable = filterItems(items, "B1")
	if want := []int{3, 4}; !reflect.DeepEqual(rows, want) {
		t.Fatalf("filtered rows = %v, want %v", rows, want)
	}
	if want := []int{1}; !reflect.DeepEqual(selectable, want) {
		t.Fatalf("filtered selectable = %v, want %v", selectable, want)
	}

	rows, selectable = filterItems(items, "zzz")
	if len(rows) != 0 || len(selectable) != 0 {
		t.Fatalf("no-match rows = %v selectable = %v", rows, selectable)
	}
}
