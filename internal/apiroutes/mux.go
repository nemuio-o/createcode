package apiroutes

import (
	"net/http"
	"slices"
)

// Mux records the patterns registered on it so tests can compare the live
// routing table with Routes() without parsing source.
type Mux struct {
	*http.ServeMux
	patterns []string
}

func NewMux() *Mux {
	return &Mux{ServeMux: http.NewServeMux()}
}

func (m *Mux) HandleFunc(pattern string, handler func(http.ResponseWriter, *http.Request)) {
	m.patterns = append(m.patterns, pattern)
	m.ServeMux.HandleFunc(pattern, handler)
}

// Patterns returns the registered patterns in registration order.
func (m *Mux) Patterns() []string {
	return slices.Clone(m.patterns)
}
