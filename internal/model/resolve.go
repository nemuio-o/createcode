package model

func ResolveID(nameOrID string) string {
	if m, ok := Resolve(nameOrID); ok {
		return m.ID
	}
	return nameOrID
}
