package browser

import "strings"

// Check is one assertion against a rendered DOM. Contains and NotContains may
// each be empty; a check passes when all set conditions hold.
type Check struct {
	Contains    string
	NotContains string
}

// Assertion is the outcome of a single check.
type Assertion struct {
	Check  Check
	Passed bool
}

// AssertResult is the outcome of a set of DOM assertions.
type AssertResult struct {
	Assertions []Assertion
	Passed     bool
	Failures   []string
}

// AssertDOM evaluates checks against a rendered DOM string.
func AssertDOM(dom string, checks []Check) AssertResult {
	res := AssertResult{Passed: true}
	for _, c := range checks {
		if c.Contains == "" && c.NotContains == "" {
			continue
		}
		passed := true
		if c.Contains != "" && !strings.Contains(dom, c.Contains) {
			passed = false
			res.Failures = append(res.Failures, "missing text: "+c.Contains)
		}
		if c.NotContains != "" && strings.Contains(dom, c.NotContains) {
			passed = false
			res.Failures = append(res.Failures, "unexpected text: "+c.NotContains)
		}
		res.Assertions = append(res.Assertions, Assertion{Check: c, Passed: passed})
		if !passed {
			res.Passed = false
		}
	}
	return res
}
