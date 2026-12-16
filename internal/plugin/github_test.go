package plugin

import (
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

func TestReadSkillMeta(t *testing.T) {
	for name, tc := range map[string]struct{ in, name, desc, body string }{
		"plain":   {"---\nname: pdf\ndescription: Read: and write\n---\n\nText", "pdf", "Read: and write", "Text"},
		"quoted":  {"---\r\nname: \"pdf\"\r\ndescription: 'It''s good'\r\n---\r\nText", "pdf", "It's good", "Text"},
		"folded":  {"---\nname: pdf\ndescription: >-\n  One\n  two\n\n  three\nlicense: MIT\n---\nText", "pdf", "One two three", "Text"},
		"nested":  {"---\nname: pdf\ndescription: Ok\nmetadata:\n  name: other\n  description: wrong\n---\nText", "pdf", "Ok", "Text"},
		"carried": {"---\nname: pdf\ndescription: One\n  two\n---\nText", "pdf", "One two", "Text"},
		"none":    {"Text", "", "", "Text"},
		"open":    {"---\nname: pdf\n", "", "", "---\nname: pdf\n"},
	} {
		got := ReadSkillMeta(tc.in)
		if got.Name != tc.name || got.Description != tc.desc || got.Body != tc.body {
			t.Errorf("%s: %+v", name, got)
		}
	}
}

func TestSearchGitHubKeepsToItsTopics(t *testing.T) {
	isolateSourceEnv(t)
	clear(githubSearchCache)
	var queries []string
	status := http.StatusOK
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		q := r.URL.Query().Get("q")
		queries = append(queries, q)
		if r.Header.Get("Authorization") != "" {
			t.Error("a search must not carry credentials")
		}
		w.WriteHeader(status)
		items := []map[string]any{{"full_name": "a/both", "description": "Both\n lists", "stargazers_count": 5}}
		if strings.HasSuffix(q, "topic:claude-skills") {
			items = append(items, map[string]any{"full_name": "a/old", "archived": true}, map[string]any{"full_name": "../bad"}, map[string]any{"full_name": "a/second"})
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"items": items})
	}))
	defer ts.Close()
	pointBasesAt(t, ts.URL)

	items, err := SearchGitHub("skills", `pdf user:evil "x`)
	if err != nil {
		t.Fatal(err)
	}
	if len(items) != 2 || items[0].Repo != "a/both" || items[0].Description != "Both lists" || items[1].Repo != "a/second" {
		t.Fatalf("items = %+v", items)
	}
	if len(queries) != 2 || queries[0] != "pdf user evil x topic:agent-skills" {
		t.Fatalf("queries = %q", queries)
	}
	if _, err := SearchGitHub("skills", "PDF user evil x"); err != nil || len(queries) != 2 {
		t.Fatalf("the same search must not be sent again: %v %q", err, queries)
	}
	for _, words := range []string{"", ` :" `, strings.Repeat("x", 121)} {
		if _, err := SearchGitHub("plugins", words); !errors.Is(err, ErrInvalidSearch) {
			t.Fatalf("SearchGitHub(%q) = %v", words, err)
		}
	}
	if _, err := SearchGitHub("other", "pdf"); !errors.Is(err, ErrInvalidSearch) {
		t.Fatalf("kind: %v", err)
	}
	status = http.StatusForbidden
	if _, err := SearchGitHub("plugins", "pdf"); !errors.Is(err, ErrGitHubBusy) {
		t.Fatalf("limit: %v", err)
	}
}

// repoServer stands in for a GitHub repository made of the given files.
func repoServer(t *testing.T, files map[string]string, treeDown *atomic.Bool) {
	t.Helper()
	ts := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasPrefix(r.URL.Path, "/repos/"):
			if treeDown != nil && treeDown.Load() {
				w.WriteHeader(http.StatusForbidden)
				return
			}
			tree := []map[string]string{{"path": "linked/SKILL.md", "type": "blob", "mode": "120000"}}
			for path := range files {
				tree = append(tree, map[string]string{"path": path, "type": "blob", "mode": "100644"})
			}
			_ = json.NewEncoder(w).Encode(map[string]any{"tree": tree})
		case strings.Contains(r.URL.Path, "/zip/"):
			entries := []testZipEntry{}
			for path, content := range files {
				entries = append(entries, testZipEntry{Name: "repo-HEAD/" + path, Content: content})
			}
			_, _ = w.Write(buildTestZip(t, entries))
		default:
			_, path, _ := strings.Cut(r.URL.Path, "/HEAD/")
			if content, ok := files[path]; ok {
				_, _ = w.Write([]byte(content))
				return
			}
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(ts.Close)
	pointBasesAt(t, ts.URL)
}

func names(src MarketplaceSource) string {
	out := []string{}
	for _, p := range src.Plugins {
		name := p.Name
		if p.Kind == EntrySkill {
			name += "(skill)"
		}
		out = append(out, name)
	}
	return strings.Join(out, " ")
}

func TestSkillFromRepositoryWithoutMarketplace(t *testing.T) {
	root := isolateSourceEnv(t)
	repoServer(t, map[string]string{
		"README.md":                         "x",
		"skills/pdf/SKILL.md":               "---\nname: \"pdf\"\ndescription: Work with PDF files\n---\nUse it",
		"skills/pdf/scripts/run.py":         "print()",
		"skills/Shout/SKILL.md":             "---\nname: Not A Name\ndescription: x\n---\n",
		".cursor/skills/other/SKILL.md":     "---\nname: other\n---\n",
		"packages/copy/skills/pdf/SKILL.md": "copy",
		"tool/.claude-plugin/plugin.json":   `{"name":"tool","description":"A tool","version":"2"}`,
		"tests/golden/sample/SKILL.md":      "x",
		"tool/skills/inner/SKILL.md":        "inside the plugin",
	}, nil)

	preview, err := PreviewGitHubRepo("https://github.com/O/R")
	if err != nil {
		t.Fatal(err)
	}
	if got := names(preview); got != "tool Shout(skill) pdf(skill)" {
		t.Fatalf("found = %q", got)
	}
	if preview.Plugins[0].Description != "A tool" || preview.Plugins[2].Description != "Work with PDF files" || preview.Plugins[1].Installable {
		t.Fatalf("entries = %+v", preview.Plugins)
	}
	if list, err := ListMarketplaceSources(); err != nil || len(list) != 0 {
		t.Fatalf("looking must not save anything: %v %v", list, err)
	}

	if _, err := AddMarketplaceSource("O/R"); err != nil {
		t.Fatal(err)
	}
	project := t.TempDir()
	p, err := InstallMarketplacePlugin("o~r", "pdf", project)
	if err != nil {
		t.Fatal(err)
	}
	if p.Trusted || strings.Join(p.SkillNames, ",") != "pdf" || p.Description != "Work with PDF files" {
		t.Fatalf("installed = %+v", p)
	}
	for _, rel := range []string{"skills/pdf/SKILL.md", "skills/pdf/scripts/run.py", ".claude-plugin/plugin.json"} {
		if _, err := os.Stat(filepath.Join(root, "pdf", filepath.FromSlash(rel))); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := os.Stat(filepath.Join(root, "pdf", "README.md")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("only the skill's folder is taken: %v", err)
	}
}

func TestMarketplaceKeepsSkillsWhenGitHubIsBusy(t *testing.T) {
	isolateSourceEnv(t)
	var down atomic.Bool
	repoServer(t, map[string]string{
		".claude-plugin/marketplace.json": `{"name":"M","owner":{"name":"O"},"plugins":[{"name":"whole","source":"./"},{"name":"part","source":"./plugins/part"}]}`,
		"skills/pdf/SKILL.md":             "---\nname: pdf\ndescription: d\n---\n",
		"plugins/part/skills/x/SKILL.md":  "---\nname: x\n---\n",
	}, &down)
	src, err := AddMarketplaceSource("o/r")
	if err != nil {
		t.Fatal(err)
	}
	if got := names(src); got != "whole part pdf(skill)" || src.Name != "M" {
		t.Fatalf("entries = %q", got)
	}
	down.Store(true)
	if src, err = RefreshMarketplaceSource("o~r"); err != nil || names(src) != "whole part pdf(skill)" {
		t.Fatalf("refresh = %q %v", names(src), err)
	}
}

func TestRepositoryWithNothingToAdd(t *testing.T) {
	isolateSourceEnv(t)
	repoServer(t, map[string]string{"README.md": "x"}, nil)
	if _, err := PreviewGitHubRepo("o/r"); !errors.Is(err, ErrMarketplaceNotFound) {
		t.Fatalf("err = %v", err)
	}
}
