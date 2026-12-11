package skill

import (
	"fmt"
	"regexp"
	"strings"
	"unicode/utf8"
)

var skillNamePattern = regexp.MustCompile(`^[a-z0-9]+(-[a-z0-9]+)*$`)

// Validate checks only frontmatter values that were explicitly declared; a
// missing name falls back to the directory name and is left unchecked.
func Validate(s Skill) error {
	if s.nameDeclared {
		if s.Name == "" || len(s.Name) > 64 || !skillNamePattern.MatchString(s.Name) {
			return fmt.Errorf("invalid skill name %q", s.Name)
		}
	}
	if s.descDeclared {
		if strings.TrimSpace(s.Description) == "" {
			return fmt.Errorf("skill %q has an empty description", s.Name)
		}
		if utf8.RuneCountInString(s.Description) > 1024 {
			return fmt.Errorf("skill %q description exceeds 1024 characters", s.Name)
		}
	}
	return nil
}
