package browser

import "testing"

func TestAssertDOM(t *testing.T) {
	dom := "<html><body><h1>Welcome</h1><p>Ready</p></body></html>"

	res := AssertDOM(dom, []Check{{Contains: "Welcome"}, {NotContains: "Error"}})
	if !res.Passed || len(res.Failures) != 0 || len(res.Assertions) != 2 {
		t.Fatalf("res = %+v, want all passing", res)
	}

	res = AssertDOM(dom, []Check{{Contains: "Welcome"}, {Contains: "Missing"}})
	if res.Passed || len(res.Failures) != 1 {
		t.Fatalf("res = %+v, want one failure", res)
	}

	res = AssertDOM(dom, []Check{{NotContains: "Ready"}})
	if res.Passed || len(res.Failures) != 1 {
		t.Fatalf("res = %+v, want unexpected-text failure", res)
	}
	if res.Assertions[0].Passed {
		t.Fatalf("assertion should be failed: %+v", res.Assertions[0])
	}

	// Empty checks are ignored.
	res = AssertDOM(dom, []Check{{}})
	if !res.Passed || len(res.Assertions) != 0 {
		t.Fatalf("empty check res = %+v, want no assertions and pass", res)
	}
}
