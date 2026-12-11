package model

// SupportsVision reports whether a catalog model is flagged for image input.
// Unknown names return false so image requests fail closed.
func SupportsVision(nameOrID string) bool {
	m, ok := Resolve(nameOrID)
	return ok && m.Vision
}
