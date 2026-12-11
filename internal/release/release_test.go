package release

import (
	"strings"
	"testing"
)

func TestParseChangelog(t *testing.T) {
	src := "# Changelog\n\n## [0.0.3] - 2026-10-12\n- add release notes\n- fix bug\n\n## 0.0.2 - 2026-10-01\n- initial\n"
	entries, err := ParseChangelog(strings.NewReader(src))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 2 {
		t.Fatalf("entries = %d, want 2", len(entries))
	}
	if entries[0].Version != "0.0.3" || entries[0].Date != "2026-10-12" {
		t.Fatalf("first = %+v", entries[0])
	}
	if len(entries[0].Notes) != 2 || entries[0].Notes[0] != "add release notes" {
		t.Fatalf("notes = %v", entries[0].Notes)
	}
	if entries[1].Version != "0.0.2" || entries[1].Date != "2026-10-01" {
		t.Fatalf("second = %+v", entries[1])
	}
}

func TestParseChangelogNoDate(t *testing.T) {
	entries, err := ParseChangelog(strings.NewReader("## 1.0.0\n- thing\n"))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Version != "1.0.0" || entries[0].Date != "" || len(entries[0].Notes) != 1 {
		t.Fatalf("entries = %+v", entries)
	}
}

func TestCompareVersions(t *testing.T) {
	cases := []struct {
		a, b string
		want int
	}{
		{"1.2.3", "1.2.3", 0},
		{"1.3", "1.2.9", 1},
		{"0.0.3", "0.1.0", -1},
		{"v1.2", "1.2.0", 0},
		{"1.2.0", "1.2", 0},
		{"2.0.0-rc1", "2.0.0", 0},
	}
	for _, tc := range cases {
		if got := CompareVersions(tc.a, tc.b); got != tc.want {
			t.Fatalf("CompareVersions(%q,%q) = %d, want %d", tc.a, tc.b, got, tc.want)
		}
	}
}

func TestNewer(t *testing.T) {
	if !Newer("0.0.3", "0.0.4") {
		t.Fatal("0.0.4 should be newer than 0.0.3")
	}
	if Newer("0.1.0", "0.0.9") {
		t.Fatal("0.0.9 should not be newer than 0.1.0")
	}
	if Newer("1.0.0", "1.0.0") {
		t.Fatal("equal versions: not newer")
	}
}
