package audit

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestParseYAMLBlockAndFlowCommands(t *testing.T) {
	data := []byte(`# independent completion audit
goal: "ship it"
checks:
- name: tests
  command: ["go", "version"]
  cwd: .
  expect_exit: 0
  timeout_sec: 30
- name: vet
  command:
    - go
    - vet
    - ./...
  timeout_sec: 60
- name: scalar
  command: echo ok
`)
	spec, err := parseYAML(data)
	if err != nil {
		t.Fatal(err)
	}
	if spec.Goal != "ship it" || len(spec.Checks) != 3 {
		t.Fatalf("spec = %+v", spec)
	}
	if got := spec.Checks[0]; got.Name != "tests" || got.Cwd != "." || got.TimeoutSec != 30 || strings.Join(got.Command, " ") != "go version" {
		t.Fatalf("check 0 = %+v", got)
	}
	if got := spec.Checks[1]; got.Name != "vet" || got.TimeoutSec != 60 || strings.Join(got.Command, " ") != "go vet ./..." {
		t.Fatalf("check 1 = %+v", got)
	}
	if got := spec.Checks[2]; got.Name != "scalar" || len(got.Command) < 3 {
		t.Fatalf("scalar check = %+v", got)
	}
}

func TestLoadFileYAML(t *testing.T) {
	path := filepath.Join(t.TempDir(), "audit.yaml")
	data := []byte("goal: ship\nchecks:\n  - name: ok\n    command: [\"go\", \"version\"]\n")
	if err := os.WriteFile(path, data, 0o600); err != nil {
		t.Fatal(err)
	}
	spec, err := LoadFile(path)
	if err != nil || spec.Goal != "ship" || len(spec.Checks) != 1 || spec.Checks[0].Name != "ok" {
		t.Fatalf("spec = %+v, err = %v", spec, err)
	}
}

func TestParseYAMLRequiresCommand(t *testing.T) {
	if _, err := parseYAML([]byte("checks:\n  - name: missing\n")); err == nil {
		t.Fatal("a check without a command was accepted")
	}
}
