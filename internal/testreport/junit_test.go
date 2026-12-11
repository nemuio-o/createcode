package testreport

import (
	"fmt"
	"strings"
	"testing"
	"time"
)

func TestParseJUnitDerivesCaseAndSuiteCounts(t *testing.T) {
	data := []byte(`<?xml version="1.0"?>
<testsuites name="desktop" timestamp="2026-11-02T09:00:00Z" tests="999" failures="0">
  <testsuite name="unit" timestamp="2026-11-02T09:00:01Z" time="1.5">
    <testcase classname="pkg/math" name="adds" time="0.25"/>
    <testcase classname="pkg/math" name="subtracts" time="0.5"><failure message="got 4, want 5" type="AssertionError"/></testcase>
    <testcase classname="pkg/math" name="slow" time="0.75"><error type="TimeoutError">deadline exceeded</error></testcase>
    <testcase classname="pkg/math" name="platform only"><skipped message="requires Windows"/></testcase>
  </testsuite>
  <testsuite name="nested"><testsuite name="integration">
    <testcase name="opens session"/>
  </testsuite></testsuite>
</testsuites>`)

	got, err := ParseJUnit("reports/results.xml", data)
	if err != nil {
		t.Fatal(err)
	}
	want := Counts{Total: 5, Passed: 2, Failed: 1, Errors: 1, Skipped: 1}
	if got.Totals != want {
		t.Fatalf("totals = %+v, want %+v", got.Totals, want)
	}
	if got.Name != "desktop" || !got.HasTime || got.Timestamp == nil || !got.Timestamp.Equal(time.Date(2026, 11, 2, 9, 0, 0, 0, time.UTC)) {
		t.Fatalf("report identity/time = %+v", got)
	}
	if got.ID == "" || len(got.ID) != 64 {
		t.Fatalf("content report ID = %q, want SHA-256 hex", got.ID)
	}
	if got.Suites[0].Totals != (Counts{Total: 4, Passed: 1, Failed: 1, Errors: 1, Skipped: 1}) {
		t.Fatalf("unit suite counts = %+v", got.Suites[0].Totals)
	}
	if len(got.Suites[1].Suites) != 1 || got.Suites[1].Suites[0].Name != "integration" {
		t.Fatalf("nested suites = %+v", got.Suites[1].Suites)
	}
	if got.Suites[0].Cases[1].Message != "got 4, want 5" || got.Suites[0].Cases[1].FailureType != "AssertionError" {
		t.Fatalf("failure detail = %+v", got.Suites[0].Cases[1])
	}
}

func TestParseJUnitRequiresExplicitTimestampForHistory(t *testing.T) {
	got, err := ParseJUnit("run.xml", []byte(`<testsuite name="suite"><testcase name="ok"/></testsuite>`))
	if err != nil {
		t.Fatal(err)
	}
	if got.HasTime || got.Timestamp != nil {
		t.Fatalf("timestamp invented from filename or file metadata: %+v", got)
	}
}

func TestParseJUnitKeepsEmptySuiteCasesAsArray(t *testing.T) {
	got, err := ParseJUnit("empty.xml", []byte(`<testsuite name="empty"/>`))
	if err != nil {
		t.Fatal(err)
	}
	if got.Totals != (Counts{}) || got.Suites[0].Cases == nil {
		t.Fatalf("empty report = %+v, want an empty suite with an empty case array", got)
	}
}

func TestParseJUnitRejectsMalformedOrAmbiguousInput(t *testing.T) {
	deepSuites := strings.Repeat(`<testsuite name="nested">`, maxSuiteDepth+1) + `<testcase name="x"/>` + strings.Repeat(`</testsuite>`, maxSuiteDepth+1)
	for _, tc := range []struct {
		name string
		xml  string
	}{
		{name: "malformed", xml: `<testsuite`},
		{name: "wrong root", xml: `<test-results><testcase name="x"/></test-results>`},
		{name: "missing case name", xml: `<testsuite name="s"><testcase/></testsuite>`},
		{name: "conflicting case results", xml: `<testsuite name="s"><testcase name="x"><failure/><skipped/></testcase></testsuite>`},
		{name: "invalid case duration", xml: `<testsuite name="s"><testcase name="x" time="NaN"/></testsuite>`},
		{name: "invalid timestamp", xml: `<testsuite name="s" timestamp="yesterday"><testcase name="x"/></testsuite>`},
		{name: "missing suite name", xml: `<testsuite><testcase name="x"/></testsuite>`},
		{name: "multiple roots", xml: `<testsuite name="s"/><testsuite name="other"/>`},
		{name: "deep suite nesting", xml: deepSuites},
		{name: "XML directive", xml: `<!DOCTYPE testsuite><testsuite name="s"/>`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if _, err := ParseJUnit("report.xml", []byte(tc.xml)); err == nil {
				t.Fatal("ParseJUnit succeeded, want an error")
			}
		})
	}
}

func TestParseJUnitEnforcesCaseLimit(t *testing.T) {
	var xml strings.Builder
	xml.WriteString(`<testsuite name="large">`)
	for i := 0; i <= MaxCases; i++ {
		fmt.Fprintf(&xml, `<testcase name="case-%d"/>`, i)
	}
	xml.WriteString(`</testsuite>`)
	if _, err := ParseJUnit("large.xml", []byte(xml.String())); err == nil || !strings.Contains(err.Error(), "exceeds") {
		t.Fatalf("ParseJUnit error = %v, want case limit error", err)
	}
}
