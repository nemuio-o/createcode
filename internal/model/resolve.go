package model

// ResolveID maps a catalog display name to its API ID (IDs pass through).
func ResolveID(nameOrID string) string {
	if m, ok := Resolve(nameOrID); ok {
		return m.ID
	}
	return nameOrID
}
