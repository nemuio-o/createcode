package gates

import (
	"encoding/json"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

func TestReleaseRegistryHasAllPBGates(t *testing.T) {
	data, err := os.ReadFile(filepath.Join("..", "..", "docs", "release-gates.json"))
	if err != nil {
		t.Fatal(err)
	}
	if HasBOM(data) {
		t.Fatal("release-gates.json must not have a BOM")
	}
	list, err := ValidateRegistry(data)
	if err != nil {
		t.Fatal(err)
	}
	if len(list) != len(RequiredIDs) {
		t.Fatalf("got %d PB gates, want %d", len(list), len(RequiredIDs))
	}
	seen := map[string]bool{}
	for _, g := range list {
		if seen[g.ID] {
			t.Fatalf("duplicate gate id %s", g.ID)
		}
		seen[g.ID] = true
		if strings.TrimSpace(g.Title) == "" || strings.TrimSpace(g.Phase) == "" || strings.TrimSpace(g.Requirement) == "" {
			t.Fatalf("%s has an empty required field: %+v", g.ID, g)
		}
		if g.Status != "unverified" && g.Status != "pass" && g.Status != "fail" && g.Status != "deferred" {
			t.Fatalf("%s has unsupported status %q", g.ID, g.Status)
		}
	}
	for _, id := range RequiredIDs {
		if !seen[id] {
			t.Fatalf("missing %s", id)
		}
	}
}

func TestValidateRegistryDetectsMissingKey(t *testing.T) {
	data := registryJSON(t, func(m map[string]any) {
		delete(m, "title")
	})
	if _, err := ValidateRegistry(data); err == nil || !strings.Contains(err.Error(), `missing required key "title"`) {
		t.Fatalf("got %v, want missing title error", err)
	}
}

func TestValidateRegistryDetectsDuplicateID(t *testing.T) {
	data := registryJSON(t, nil)
	var doc map[string]any
	if err := json.Unmarshal(data, &doc); err != nil {
		t.Fatal(err)
	}
	gateList := doc["gates"].([]any)
	doc["gates"] = append(gateList, gateList[0])
	dup, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ValidateRegistry(dup); err == nil || !strings.Contains(err.Error(), "duplicate gate id") {
		t.Fatalf("got %v, want duplicate error", err)
	}
}

func registryJSON(t *testing.T, mutate func(map[string]any)) []byte {
	t.Helper()
	gates := make([]any, 0, len(RequiredIDs))
	for i, id := range RequiredIDs {
		g := map[string]any{
			"id":          id,
			"title":       "gate",
			"phase":       "RM-P1B",
			"requirement": fmt.Sprintf("PB-A%d", i+1),
			"evidence":    []any{},
			"status":      "unverified",
		}
		gates = append(gates, g)
	}
	if mutate != nil {
		mutate(gates[0].(map[string]any))
	}
	doc := map[string]any{"schemaVersion": 1, "gates": gates}
	data, err := json.Marshal(doc)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func TestAppendHistoryKeepsPreviousRecords(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "gates", "G-PB-01.json")
	head := HEAD{Commit: "abc123", Tree: "def456", Branch: "unit/gates"}
	first := NewRecord("G-PB-01", head, []CommandResult{{
		Command: "go test ./internal/gates", ExitCode: 0,
	}}, "first")
	if _, err := AppendHistory(path, first); err != nil {
		t.Fatal(err)
	}
	second := NewRecord("G-PB-01", head, []CommandResult{{
		Command: "go vet ./...", ExitCode: 0,
	}}, "second")
	h, err := AppendHistory(path, second)
	if err != nil {
		t.Fatal(err)
	}
	if len(h.History) != 2 {
		t.Fatalf("history length = %d, want 2", len(h.History))
	}
	if h.History[0].Note != "first" || h.History[1].Note != "second" {
		t.Fatalf("history order was not preserved: %+v", h.History)
	}
	loaded, err := LoadHistory(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(loaded.History) != 2 || loaded.Gate != "G-PB-01" || loaded.SchemaVersion != SchemaVersion {
		t.Fatalf("unexpected saved history: %+v", loaded)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if HasBOM(data) || strings.Contains(string(data), "\r\n") {
		t.Fatal("evidence file must be UTF-8 without BOM and use LF endings")
	}
}

func TestStatusRequiresEvidenceAtSameHEAD(t *testing.T) {
	h := History{SchemaVersion: SchemaVersion, Gate: "G-PB-01"}
	h.History = append(h.History, NewRecord("G-PB-01", HEAD{Commit: "aaa", Tree: "t1"}, []CommandResult{{
		Command: "true", ExitCode: 0,
	}}, ""))
	if got := StatusAt(h, "aaa"); got != "pass" {
		t.Fatalf("StatusAt(same) = %q, want pass", got)
	}
	if got := StatusAt(h, "bbb"); got != "unverified" {
		t.Fatalf("StatusAt(other) = %q, want unverified", got)
	}
	h.History = append(h.History, NewRecord("G-PB-01", HEAD{Commit: "aaa", Tree: "t1"}, []CommandResult{{
		Command: "false", ExitCode: 1,
	}}, ""))
	if got := StatusAt(h, "aaa"); got != "fail" {
		t.Fatalf("StatusAt(after failure) = %q, want fail", got)
	}
}

func TestAppendHistoryRejectsFakePass(t *testing.T) {
	path := filepath.Join(t.TempDir(), "G-PB-01.json")
	record := NewRecord("G-PB-01", HEAD{Commit: "aaa", Tree: "t1"}, nil, "")
	record.Result = "pass"
	if _, err := AppendHistory(path, record); err == nil || !strings.Contains(err.Error(), "at least one executed command") {
		t.Fatalf("got %v, want fake pass rejection", err)
	}
}

func TestCurrentHEADAndRecordMatchRepository(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git is not available")
	}
	dir := t.TempDir()
	runGit(t, dir, "init", "-q")
	runGit(t, dir, "config", "user.email", "gates@example.test")
	runGit(t, dir, "config", "user.name", "Gates Test")
	if err := os.WriteFile(filepath.Join(dir, "file.txt"), []byte("one\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	runGit(t, dir, "add", "-A")
	runGit(t, dir, "commit", "-q", "-m", "init")

	head, err := CurrentHEAD(dir)
	if err != nil {
		t.Fatal(err)
	}
	if head.Commit != runGit(t, dir, "rev-parse", "HEAD") {
		t.Fatalf("commit = %q", head.Commit)
	}
	if head.Tree != runGit(t, dir, "rev-parse", "HEAD^{tree}") {
		t.Fatalf("tree = %q", head.Tree)
	}
	if head.Dirty {
		t.Fatal("clean repo reported dirty")
	}

	path := filepath.Join(dir, "docs", "gates", "G-PB-01.json")
	record := NewRecord("G-PB-01", head, []CommandResult{{Command: "go test ./...", ExitCode: 0}}, "")
	h, err := AppendHistory(path, record)
	if err != nil {
		t.Fatal(err)
	}
	if h.History[0].Head.Commit != head.Commit || h.History[0].Head.Tree != head.Tree {
		t.Fatalf("recorded head %+v does not match %+v", h.History[0].Head, head)
	}
	if got := StatusAt(h, head.Commit); got != "pass" {
		t.Fatalf("status = %q, want pass", got)
	}

	if err := os.WriteFile(filepath.Join(dir, "dirty.txt"), []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	dirty, err := CurrentHEAD(dir)
	if err != nil {
		t.Fatal(err)
	}
	if !dirty.Dirty {
		t.Fatal("untracked file did not mark the worktree dirty")
	}
}

func runGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	cmd := exec.Command("git", args...)
	cmd.Dir = dir
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("git %s: %v\n%s", strings.Join(args, " "), err, out)
	}
	return strings.TrimSpace(string(out))
}
