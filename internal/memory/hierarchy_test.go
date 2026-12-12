package memory

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestResolvePriority(t *testing.T) {
	home := t.TempDir()
	root := t.TempDir()
	write(t, filepath.Join(home, "memory", "global.md"), "- shared note\n\n## Build\n\nrun make globally\n- global only\n")
	write(t, Path(root), "- shared note\n\n## Build\n\nrun make in project\n- project only\n")
	write(t, filepath.Join(home, "memory", "sessions", "s1", "memory.md"), "- shared note\n\n## Build\n\nrun make in session\n- session only\n")

	r := Resolver{Root: root, SessionID: "s1", Home: home}
	entries, err := r.Resolve()
	if err != nil {
		t.Fatalf("Resolve: %v", err)
	}
	byKey := map[string]string{}
	for _, entry := range entries {
		byKey[entry.Key] = entry.Text
	}
	if byKey["shared note"] != "shared note" {
		t.Fatalf("shared note = %q", byKey["shared note"])
	}
	if !strings.Contains(byKey["Build"], "run make in session") {
		t.Fatalf("Build = %q, want session text", byKey["Build"])
	}
	for _, shadowed := range []string{"run make in project", "run make globally"} {
		for _, entry := range entries {
			if strings.Contains(entry.Text, shadowed) {
				t.Fatalf("entry %q kept shadowed text %q", entry.Key, shadowed)
			}
		}
	}
	if _, ok := byKey["project only"]; !ok {
		t.Fatal("project only missing")
	}
	if _, ok := byKey["global only"]; !ok {
		t.Fatal("global only missing")
	}
	if len(entries) != 5 {
		t.Fatalf("entries = %d, want 5 (%+v)", len(entries), entries)
	}
}

func TestLayersOrder(t *testing.T) {
	home := t.TempDir()
	root := t.TempDir()
	write(t, filepath.Join(home, "memory", "global.md"), "- g\n")
	write(t, Path(root), "- p\n")
	write(t, filepath.Join(home, "memory", "sessions", "s1", "memory.md"), "- s\n")
	layers, err := (Resolver{Root: root, SessionID: "s1", Home: home}).Layers()
	if err != nil {
		t.Fatal(err)
	}
	if len(layers) != 3 {
		t.Fatalf("layers = %d, want 3", len(layers))
	}
	want := []Scope{ScopeSession, ScopeProject, ScopeGlobal}
	for i, scope := range want {
		if layers[i].Scope != scope {
			t.Fatalf("layer %d = %q, want %q", i, layers[i].Scope, scope)
		}
	}
}

func TestParseNormalizesBOMAndCRLF(t *testing.T) {
	home := t.TempDir()
	root := t.TempDir()
	write(t, Path(root), "\ufeff- first\r\n- second\r\n")
	entries, err := (Resolver{Root: root, Home: home}).Resolve()
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 2 {
		t.Fatalf("entries = %+v", entries)
	}
	for _, entry := range entries {
		if strings.Contains(entry.Text, "\r") {
			t.Fatalf("entry has CR: %q", entry.Text)
		}
	}
	if entries[0].Key != "first" || entries[1].Key != "second" {
		t.Fatalf("entries = %+v", entries)
	}
}

func TestImportKeepsProvenance(t *testing.T) {
	home := t.TempDir()
	root := t.TempDir()
	src := filepath.Join(t.TempDir(), "notes.md")
	write(t, src, "# Setup\n\nUse pnpm.\n\n- Always run tests\n- Zero warnings\n")

	r := Resolver{Root: root, Home: home}
	res, err := r.Import(ScopeProject, src)
	if err != nil {
		t.Fatalf("Import: %v", err)
	}
	if res.Imported != 3 || res.Skipped != 0 {
		t.Fatalf("import = %+v", res)
	}
	if res.Path != Path(root) {
		t.Fatalf("path = %q, want %q", res.Path, Path(root))
	}
	data, err := os.ReadFile(res.Path)
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	for _, want := range []string{"<!-- source: notes.md:1 -->", "<!-- source: notes.md:5 -->", "Use pnpm.", "Always run tests"} {
		if !strings.Contains(text, want) {
			t.Fatalf("target missing %q:\n%s", want, text)
		}
	}
	if res.Entries[0].Source != src || res.Entries[0].Line != 5 {
		t.Fatalf("provenance = %+v", res.Entries[0])
	}
	var heading *Entry
	for i := range res.Entries {
		if res.Entries[i].Key == "Setup" {
			heading = &res.Entries[i]
		}
	}
	if heading == nil || heading.Line != 1 || heading.Text != "Use pnpm." {
		t.Fatalf("heading provenance = %+v", heading)
	}

	entries, err := r.Resolve()
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, entry := range entries {
		if strings.Contains(entry.Text, "source:") {
			t.Fatalf("comment leaked into entry: %+v", entry)
		}
		if entry.Key == "Setup" && entry.Text == "Use pnpm." {
			found = true
		}
	}
	if !found {
		t.Fatalf("heading entry missing: %+v", entries)
	}

	again, err := r.Import(ScopeProject, src)
	if err != nil {
		t.Fatal(err)
	}
	if again.Imported != 0 || again.Skipped != 3 {
		t.Fatalf("second import = %+v", again)
	}
	after, err := os.ReadFile(res.Path)
	if err != nil {
		t.Fatal(err)
	}
	if string(after) != text {
		t.Fatalf("second import changed the file:\n%s", after)
	}
}

func TestAddDecisionsAndFeedbackIdempotent(t *testing.T) {
	home := t.TempDir()
	root := t.TempDir()
	r := Resolver{Root: root, Home: home}

	path, added, err := r.Add(ScopeProject, CategoryDecisions, "use sqlite")
	if err != nil || !added {
		t.Fatalf("Add decisions = %q, %v, %v", path, added, err)
	}
	if path != filepath.Join(root, ".createcode", "memory", "decisions.md") {
		t.Fatalf("path = %q", path)
	}
	if _, added, err := r.Add(ScopeProject, CategoryDecisions, "use sqlite"); err != nil || added {
		t.Fatalf("duplicate decisions added = %v, %v", added, err)
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	text := string(data)
	if strings.Count(text, "use sqlite") != 1 {
		t.Fatalf("decisions = %q", text)
	}
	if !strings.Contains(text, "- "+time.Now().Format("2006-01-02")+" use sqlite") {
		t.Fatalf("decisions missing date: %q", text)
	}

	fpath, added, err := r.Add(ScopeProject, CategoryFeedback, "shorter answers")
	if err != nil || !added {
		t.Fatalf("Add feedback = %q, %v, %v", fpath, added, err)
	}
	if _, added, err := r.Add(ScopeProject, CategoryFeedback, "shorter answers"); err != nil || added {
		t.Fatalf("duplicate feedback added = %v, %v", added, err)
	}
	fdata, err := os.ReadFile(fpath)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Count(string(fdata), "shorter answers") != 1 {
		t.Fatalf("feedback = %q", fdata)
	}
}

func TestAddMemoryUsesLegacyProjectPath(t *testing.T) {
	home := t.TempDir()
	root := t.TempDir()
	path, added, err := (Resolver{Root: root, Home: home}).Add(ScopeProject, CategoryMemory, "project fact")
	if err != nil || !added {
		t.Fatalf("Add = %q, %v, %v", path, added, err)
	}
	if path != Path(root) {
		t.Fatalf("path = %q, want legacy %q", path, Path(root))
	}
	got, err := Load(root)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(got, "# Memory") || !strings.Contains(got, "- project fact") {
		t.Fatalf("content = %q", got)
	}
}

func TestRejectsEscapingPaths(t *testing.T) {
	home := t.TempDir()
	root := t.TempDir()
	r := Resolver{Root: root, Home: home}
	for _, name := range []string{"../outside.md", "sub/../../outside.md", "..", "."} {
		if _, err := r.File(ScopeProject, name); err == nil {
			t.Fatalf("File(%q) = nil error", name)
		}
	}
	abs := filepath.Join(home, "outside.md")
	if !filepath.IsAbs(abs) {
		t.Fatal("test setup: path is not absolute")
	}
	if _, err := r.File(ScopeProject, abs); err == nil {
		t.Fatal("absolute path accepted")
	}
	if _, err := r.File(ScopeProject, "  "); err == nil {
		t.Fatal("blank name accepted")
	}
	bad := Resolver{Root: root, Home: home, SessionID: "../evil"}
	if _, err := bad.Dir(ScopeSession); err == nil {
		t.Fatal("escaping session id accepted")
	}
	if _, err := bad.Layers(); err == nil {
		t.Fatal("escaping session id accepted by Layers")
	}
}

func TestRender(t *testing.T) {
	entries := []Entry{
		{Key: "bullet", Text: "bullet", Scope: ScopeSession},
		{Key: "Build", Text: "run make", Scope: ScopeProject},
	}
	got := Render(entries)
	if !strings.Contains(got, "# Memory") || !strings.Contains(got, "- bullet") || !strings.Contains(got, "## Build") || !strings.Contains(got, "run make") {
		t.Fatalf("Render = %q", got)
	}
	if Render(nil) != "" {
		t.Fatal("Render(nil) should be empty")
	}
}

func TestFormatForPromptIncludesLayers(t *testing.T) {
	home := t.TempDir()
	root := t.TempDir()
	write(t, filepath.Join(home, "memory", "global.md"), "- global fact\n")
	write(t, Path(root), "- project fact\n")
	got := (Resolver{Root: root, Home: home}).Prompt()
	if !strings.Contains(got, "project fact") || !strings.Contains(got, "global fact") {
		t.Fatalf("Prompt = %q", got)
	}
	if got := FormatForPrompt(root, ""); !strings.Contains(got, "project fact") {
		t.Fatalf("FormatForPrompt = %q", got)
	}
}

func TestParseScope(t *testing.T) {
	for _, name := range []string{"global", "PROJECT", " session "} {
		if _, err := ParseScope(name); err != nil {
			t.Fatalf("ParseScope(%q): %v", name, err)
		}
	}
	if _, err := ParseScope("elsewhere"); err == nil {
		t.Fatal("ParseScope(elsewhere) = nil error")
	}
}
