package skill

import (
	"strings"
	"testing"
)

func TestValidateName(t *testing.T) {
	valid := []string{
		"hello",
		"a1-b2",
		strings.Repeat("a", 64),
	}
	for _, name := range valid {
		if err := Validate(Skill{Name: name, nameDeclared: true}); err != nil {
			t.Fatalf("%q should be valid: %v", name, err)
		}
	}
	invalid := []string{
		"Hello",
		"has_underscore",
		"-leading",
		strings.Repeat("a", 65),
		"",
	}
	for _, name := range invalid {
		if err := Validate(Skill{Name: name, nameDeclared: true}); err == nil {
			t.Fatalf("%q should be invalid", name)
		}
	}
}

func TestValidateDescription(t *testing.T) {
	if err := Validate(Skill{Name: "ok", nameDeclared: true, descDeclared: true}); err == nil {
		t.Fatal("empty description should be invalid")
	}
	if err := Validate(Skill{Description: strings.Repeat("a", 1025), descDeclared: true}); err == nil {
		t.Fatal("oversized description should be invalid")
	}
	if err := Validate(Skill{Description: strings.Repeat("a", 1024), descDeclared: true}); err != nil {
		t.Fatalf("1024-character description should be valid: %v", err)
	}
	if err := Validate(Skill{Name: "no-frontmatter"}); err != nil {
		t.Fatalf("undeclared fields should not be validated: %v", err)
	}
}

func TestDiscoverLoadsSkillWithoutFrontmatter(t *testing.T) {
	root := t.TempDir()
	writeSkill(t, root, "PlainSkill", "plain body\n")

	skills := Discover(root)
	if len(skills) != 1 {
		t.Fatalf("found %d skills", len(skills))
	}
	if skills[0].Name != "PlainSkill" || !strings.Contains(skills[0].Body, "plain body") {
		t.Fatalf("skill = %+v", skills[0])
	}
}

func TestDiscoverSkipsInvalidDeclaredName(t *testing.T) {
	root := t.TempDir()
	writeSkill(t, root, "bad", "---\nname: Bad_Name\ndescription: broken\n---\nbody\n")
	writeSkill(t, root, "good", "---\nname: good-skill\ndescription: fine\n---\nbody\n")

	skills := Discover(root)
	if len(skills) != 1 {
		t.Fatalf("found %d skills, want 1: %+v", len(skills), skills)
	}
	if skills[0].Name != "good-skill" {
		t.Fatalf("kept %q, want good-skill", skills[0].Name)
	}
}
