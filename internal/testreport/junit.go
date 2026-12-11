// Package testreport parses bounded JUnit XML reports into truthful case-level
// results. It does not execute tests or infer results from process exit status.
package testreport

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"fmt"
	"io"
	"math"
	"strconv"
	"strings"
	"time"
)

const MaxCases = 10000
const maxXMLDepth = 64
const maxSuiteDepth = 16

// Report identifies the exact report artifact and contains only values present
// in the parsed JUnit document. ID is a content digest, not a runner's test-run
// identifier.
type Report struct {
	ID        string     `json:"id"`
	Name      string     `json:"name"`
	Timestamp *time.Time `json:"timestamp,omitempty"`
	HasTime   bool       `json:"hasTimestamp"`
	Totals    Counts     `json:"totals"`
	Suites    []Suite    `json:"suites"`
}

type Counts struct {
	Total   int `json:"total"`
	Passed  int `json:"passed"`
	Failed  int `json:"failed"`
	Errors  int `json:"errors"`
	Skipped int `json:"skipped"`
}

type Suite struct {
	Name      string     `json:"name"`
	Timestamp *time.Time `json:"timestamp,omitempty"`
	HasTime   bool       `json:"hasTimestamp"`
	Totals    Counts     `json:"totals"`
	Cases     []Case     `json:"cases"`
	Suites    []Suite    `json:"suites,omitempty"`
}

type Case struct {
	Name        string  `json:"name"`
	ClassName   string  `json:"className,omitempty"`
	Status      string  `json:"status"`
	Duration    float64 `json:"durationSeconds,omitempty"`
	Message     string  `json:"message,omitempty"`
	FailureType string  `json:"failureType,omitempty"`
}

type xmlReport struct {
	XMLName   xml.Name   `xml:""`
	Name      string     `xml:"name,attr"`
	ID        string     `xml:"id,attr"`
	Time      string     `xml:"time,attr"`
	Timestamp string     `xml:"timestamp,attr"`
	Cases     []xmlCase  `xml:"testcase"`
	Suites    []xmlSuite `xml:"testsuite"`
}

type xmlSuite struct {
	Name      string     `xml:"name,attr"`
	Time      string     `xml:"time,attr"`
	Timestamp string     `xml:"timestamp,attr"`
	Cases     []xmlCase  `xml:"testcase"`
	Suites    []xmlSuite `xml:"testsuite"`
}

type xmlCase struct {
	Name      string    `xml:"name,attr"`
	ClassName string    `xml:"classname,attr"`
	Time      string    `xml:"time,attr"`
	Failure   *xmlIssue `xml:"failure"`
	Error     *xmlIssue `xml:"error"`
	Skipped   *xmlIssue `xml:"skipped"`
}

type xmlIssue struct {
	Message string `xml:"message,attr"`
	Type    string `xml:"type,attr"`
	Text    string `xml:",chardata"`
}

// ParseJUnit accepts a single <testsuite> or a <testsuites> document. Declared
// aggregate counters are not trusted; totals are derived from testcase nodes.
func ParseJUnit(name string, data []byte) (Report, error) {
	if len(data) == 0 {
		return Report{}, errors.New("JUnit report is empty")
	}
	if err := validateXMLStructure(data); err != nil {
		return Report{}, err
	}
	var doc xmlReport
	decoder := xml.NewDecoder(bytes.NewReader(data))
	decoder.Strict = true
	if err := decoder.Decode(&doc); err != nil {
		return Report{}, fmt.Errorf("parse JUnit report: %w", err)
	}
	if doc.XMLName.Local != "testsuite" && doc.XMLName.Local != "testsuites" {
		return Report{}, fmt.Errorf("unsupported XML root %q: expected testsuite or testsuites", doc.XMLName.Local)
	}
	if len(doc.Cases) > MaxCases {
		return Report{}, fmt.Errorf("JUnit report exceeds %d test cases", MaxCases)
	}
	if doc.XMLName.Local == "testsuites" && len(doc.Cases) > 0 {
		return Report{}, errors.New("JUnit testsuites container contains cases outside a named suite")
	}

	report := Report{ID: digest(data), Name: strings.TrimSpace(doc.Name)}
	if report.Name == "" {
		report.Name = strings.TrimSpace(name)
	}
	if report.Name == "" {
		report.Name = "JUnit report"
	}
	if doc.Timestamp != "" {
		timestamp, err := parseTimestamp(doc.Timestamp)
		if err != nil {
			return Report{}, fmt.Errorf("invalid JUnit report timestamp: %w", err)
		}
		report.Timestamp, report.HasTime = &timestamp, true
	}
	if doc.XMLName.Local == "testsuite" {
		suite, err := parseSuite(xmlSuite{Name: doc.Name, Time: doc.Time, Timestamp: doc.Timestamp, Cases: doc.Cases, Suites: doc.Suites}, 0)
		if err != nil {
			return Report{}, err
		}
		report.Suites = []Suite{suite}
	} else {
		for _, raw := range doc.Suites {
			suite, err := parseSuite(raw, 0)
			if err != nil {
				return Report{}, err
			}
			report.Suites = append(report.Suites, suite)
		}
	}
	if len(report.Suites) == 0 {
		return Report{}, errors.New("JUnit report has no test suites")
	}
	for _, suite := range report.Suites {
		addCounts(&report.Totals, suite.Totals)
	}
	if report.Totals.Total > MaxCases {
		return Report{}, fmt.Errorf("JUnit report exceeds %d test cases", MaxCases)
	}
	return report, nil
}

func parseSuite(raw xmlSuite, depth int) (Suite, error) {
	if depth >= maxSuiteDepth {
		return Suite{}, fmt.Errorf("JUnit suite nesting exceeds %d levels", maxSuiteDepth)
	}
	// Keep collection fields as JSON arrays when a suite is empty. The Home
	// adapter distinguishes an empty report from a malformed response and
	// expects testcase collections to be arrays, including in the zero-case case.
	suite := Suite{Name: strings.TrimSpace(raw.Name), Cases: []Case{}}
	if suite.Name == "" {
		return Suite{}, errors.New("JUnit suite has no name")
	}
	if raw.Timestamp != "" {
		timestamp, err := parseTimestamp(raw.Timestamp)
		if err != nil {
			return Suite{}, fmt.Errorf("invalid timestamp in suite %q: %w", suite.Name, err)
		}
		suite.Timestamp, suite.HasTime = &timestamp, true
	}
	if raw.Time != "" {
		if _, err := parseDuration(raw.Time); err != nil {
			return Suite{}, fmt.Errorf("invalid duration in suite %q: %w", suite.Name, err)
		}
	}
	for _, rawCase := range raw.Cases {
		name := strings.TrimSpace(rawCase.Name)
		if name == "" {
			return Suite{}, fmt.Errorf("suite %q contains a test case without a name", suite.Name)
		}
		item := Case{Name: name, ClassName: strings.TrimSpace(rawCase.ClassName), Status: "passed"}
		if rawCase.Time != "" {
			duration, err := parseDuration(rawCase.Time)
			if err != nil {
				return Suite{}, fmt.Errorf("invalid duration for %s.%s: %w", suite.Name, name, err)
			}
			item.Duration = duration
		}
		issues := 0
		for _, issue := range []*xmlIssue{rawCase.Failure, rawCase.Error, rawCase.Skipped} {
			if issue != nil {
				issues++
			}
		}
		if issues > 1 {
			return Suite{}, fmt.Errorf("test case %s.%s has conflicting result elements", suite.Name, name)
		}
		switch {
		case rawCase.Error != nil:
			item.Status = "error"
			item.Message, item.FailureType = issueText(rawCase.Error)
		case rawCase.Failure != nil:
			item.Status = "failed"
			item.Message, item.FailureType = issueText(rawCase.Failure)
		case rawCase.Skipped != nil:
			item.Status = "skipped"
			item.Message, item.FailureType = issueText(rawCase.Skipped)
		}
		suite.Cases = append(suite.Cases, item)
		addCase(&suite.Totals, item.Status)
		if suite.Totals.Total > MaxCases {
			return Suite{}, fmt.Errorf("JUnit report exceeds %d test cases", MaxCases)
		}
	}
	for _, rawChild := range raw.Suites {
		child, err := parseSuite(rawChild, depth+1)
		if err != nil {
			return Suite{}, err
		}
		suite.Suites = append(suite.Suites, child)
		addCounts(&suite.Totals, child.Totals)
	}
	return suite, nil
}

// validateXMLStructure bounds nesting before encoding/xml recursively builds
// the report and rejects multiple roots or non-whitespace data after the root.
func validateXMLStructure(data []byte) error {
	decoder := xml.NewDecoder(bytes.NewReader(data))
	decoder.Strict = true
	depth, suiteDepth, roots, cases := 0, 0, 0, 0
	for {
		token, err := decoder.Token()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return fmt.Errorf("parse JUnit XML structure: %w", err)
		}
		switch value := token.(type) {
		case xml.StartElement:
			if depth == 0 {
				roots++
				if roots > 1 {
					return errors.New("JUnit report must contain exactly one XML root")
				}
			}
			depth++
			if depth > maxXMLDepth {
				return fmt.Errorf("JUnit XML nesting exceeds %d levels", maxXMLDepth)
			}
			if value.Name.Local == "testsuite" {
				suiteDepth++
				if suiteDepth > maxSuiteDepth {
					return fmt.Errorf("JUnit suite nesting exceeds %d levels", maxSuiteDepth)
				}
			}
			if value.Name.Local == "testcase" {
				cases++
				if cases > MaxCases {
					return fmt.Errorf("JUnit report exceeds %d test cases", MaxCases)
				}
			}
		case xml.EndElement:
			if value.Name.Local == "testsuite" {
				suiteDepth--
			}
			depth--
		case xml.CharData:
			if depth == 0 && strings.TrimSpace(string(value)) != "" {
				return errors.New("JUnit report contains data outside its XML root")
			}
		case xml.Directive:
			return errors.New("JUnit XML directives are not supported")
		}
	}
	if roots != 1 || depth != 0 || suiteDepth != 0 {
		return errors.New("JUnit report must contain one complete XML root")
	}
	return nil
}

func issueText(issue *xmlIssue) (string, string) {
	message := strings.TrimSpace(issue.Message)
	if message == "" {
		message = strings.TrimSpace(issue.Text)
	}
	if len(message) > 500 {
		message = message[:500] + "…"
	}
	failureType := strings.TrimSpace(issue.Type)
	if len(failureType) > 120 {
		failureType = failureType[:120]
	}
	return message, failureType
}

func parseDuration(raw string) (float64, error) {
	value, err := strconv.ParseFloat(strings.TrimSpace(raw), 64)
	if err != nil || math.IsNaN(value) || math.IsInf(value, 0) || value < 0 {
		return 0, errors.New("expected a finite non-negative number of seconds")
	}
	return value, nil
}

func parseTimestamp(raw string) (time.Time, error) {
	parsed, err := time.Parse(time.RFC3339Nano, strings.TrimSpace(raw))
	if err != nil {
		return time.Time{}, fmt.Errorf("expected RFC3339 timestamp: %w", err)
	}
	return parsed, nil
}

func addCase(counts *Counts, status string) {
	counts.Total++
	switch status {
	case "passed":
		counts.Passed++
	case "failed":
		counts.Failed++
	case "error":
		counts.Errors++
	case "skipped":
		counts.Skipped++
	}
}

func addCounts(target *Counts, source Counts) {
	target.Total += source.Total
	target.Passed += source.Passed
	target.Failed += source.Failed
	target.Errors += source.Errors
	target.Skipped += source.Skipped
}

func digest(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}
