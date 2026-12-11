package taskgraph

import "testing"

func TestValidateRejectsBadGraphs(t *testing.T) {
	if err := Validate([]Task{{ID: "a"}, {ID: "a"}}); err == nil {
		t.Error("expected duplicate id to fail")
	}
	if err := Validate([]Task{{ID: "a", Deps: []string{"missing"}}}); err == nil {
		t.Error("expected unknown dep to fail")
	}
	if err := Validate([]Task{{ID: "a", Deps: []string{"a"}}}); err == nil {
		t.Error("expected self dep to fail")
	}
	if err := Validate([]Task{{ID: "a", Deps: []string{"b"}}, {ID: "b", Deps: []string{"a"}}}); err == nil {
		t.Error("expected cycle to fail")
	}
	if err := Validate([]Task{{ID: "a"}, {ID: "b", Deps: []string{"a"}}, {ID: "c", Deps: []string{"a"}}}); err != nil {
		t.Errorf("valid DAG rejected: %v", err)
	}
}

func TestOrderRespectsDependencies(t *testing.T) {
	order, err := Order([]Task{{ID: "c", Deps: []string{"b"}}, {ID: "a"}, {ID: "b", Deps: []string{"a"}}})
	if err != nil {
		t.Fatal(err)
	}
	pos := map[string]int{}
	for i, id := range order {
		pos[id] = i
	}
	if !(pos["a"] < pos["b"] && pos["b"] < pos["c"]) {
		t.Fatalf("order = %v", order)
	}
}
