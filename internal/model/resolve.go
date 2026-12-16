package model

import (
	"strings"

	"github.com/nemuio-o/createcode/internal/config"
)

func ResolveID(nameOrID string) string {
	if strings.Contains(nameOrID, "::") {
		return nameOrID
	}
	m, ok := Resolve(nameOrID)
	if !ok || m.ID == strings.TrimSpace(nameOrID) || ownNames() {
		return nameOrID
	}
	return m.ID
}

// ownNames reports that the endpoint in use is a provider whose model names are
// its own, so "glm-5" must not become the catalog's "zai/glm-5".
func ownNames() bool {
	baseURL := config.UserBaseURL()
	return config.ProtocolForBaseURL(baseURL) != "" && config.KeyNameForBaseURL(baseURL) != config.DefaultSecretName
}
