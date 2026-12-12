package apiroutes

import (
	"net/http"
	"slices"
)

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

func (m *Mux) Patterns() []string {
	return slices.Clone(m.patterns)
}
