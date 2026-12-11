package tool

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"github.com/nemuio-o/createcode/internal/skill"
)

// SkillTool lists available skills, or returns one by name.
type SkillTool struct{ WS *Workspace }

func (SkillTool) Name() string { return "skill" }
func (SkillTool) Description() string {
	return "List skills, or fetch one by name. Skills live in .createcode/skills/<name>/SKILL.md."
}
func (SkillTool) RequiresApproval() bool { return false }
func (SkillTool) Parameters() json.RawMessage {
	return json.RawMessage(`{"type":"object","properties":{"name":{"type":"string"}}}`)
}

func (t SkillTool) roots() []string {
	roots := []string{filepath.Join(t.WS.Root, ".createcode", "skills")}
	if home, err := os.UserHomeDir(); err == nil {
		roots = append(roots, filepath.Join(home, ".createcode", "skills"))
	}
	return roots
}

func (t SkillTool) Run(_ context.Context, raw json.RawMessage) (Result, error) {
	var a struct {
		Name string `json:"name"`
	}
	if len(raw) > 0 {
		if err := json.Unmarshal(raw, &a); err != nil {
			return Result{}, err
		}
	}
	skills := skill.Discover(t.roots()...)
	if strings.TrimSpace(a.Name) == "" {
		if len(skills) == 0 {
			return Result{Title: "skills", Output: "(no skills found)"}, nil
		}
		var lines []string
		for _, s := range skills {
			lines = append(lines, fmt.Sprintf("%s — %s", s.Name, s.Description))
		}
		return Result{Title: "skills", Output: strings.Join(lines, "\n")}, nil
	}
	for _, s := range skills {
		if s.Name == a.Name {
			return Result{Title: s.Name, Output: s.Body}, nil
		}
	}
	return Result{}, fmt.Errorf("skill %q not found", a.Name)
}
