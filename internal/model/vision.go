package model

func SupportsVision(nameOrID string) bool {
	m, ok := Resolve(nameOrID)
	return ok && m.Vision
}
