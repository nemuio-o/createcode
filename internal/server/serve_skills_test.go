package server

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestSkillsEndpoint(t *testing.T) {
	// Skills are also read from the user's home (~/.claude/skills and the like);
	// an empty temp home keeps the developer's own skills out of the count.
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("USERPROFILE", home)
	s := newTestServer(t, 2, time.Second)
	dir := t.TempDir()
	skillDir := filepath.Join(dir, ".createcode", "skills", "greeter")
	if err := os.MkdirAll(skillDir, 0o755); err != nil {
		t.Fatal(err)
	}
	content := "---\nname: greeter\ndescription: greet people\n---\nSay hello.\n"
	if err := os.WriteFile(filepath.Join(skillDir, "SKILL.md"), []byte(content), 0o644); err != nil {
		t.Fatal(err)
	}
	ts := httptest.NewServer(s.handler())
	defer ts.Close()

	resp, err := http.Get(ts.URL + "/api/v1/skills?cwd=" + dir)
	if err != nil {
		t.Fatal(err)
	}
	var page struct {
		Items []struct {
			Name string `json:"Name"`
		} `json:"items"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&page); err != nil || len(page.Items) != 1 || page.Items[0].Name != "greeter" {
		t.Fatalf("skills = %+v, err = %v", page.Items, err)
	}
	resp.Body.Close()
}
