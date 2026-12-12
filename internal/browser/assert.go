package browser

import "strings"

type Check struct {
	Contains    string
	NotContains string
}

type Assertion struct {
	Check  Check
	Passed bool
}

type AssertResult struct {
	Assertions []Assertion
	Passed     bool
	Failures   []string
}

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
