package model

import "strings"

func SupportsVision(nameOrID string) bool {
	id := stripProviderPrefix(nameOrID)
	if m, ok := Resolve(id); ok {
		return m.Vision
	}
	if learned, ok := learnedModel(id); ok {
		return learned.Vision
	}
	return false
}

// RejectsImages reports that a model is known not to read images. An unknown
// model may: the provider answers for it.
func RejectsImages(nameOrID string) bool {
	id := stripProviderPrefix(nameOrID)
	if m, ok := Resolve(id); ok && m.ID == id {
		return !m.Vision
	}
	if learned, ok := learnedModel(id); ok {
		return learned.VisionKnown && !learned.Vision
	}
	return false
}

func stripProviderPrefix(input string) string {
	trimmed := strings.TrimSpace(input)
	if i := strings.Index(trimmed, "::"); i >= 0 {
		return strings.TrimSpace(trimmed[i+2:])
	}
	return trimmed
}
