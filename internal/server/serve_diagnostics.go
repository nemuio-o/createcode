package server

import (
	"fmt"
	"net/http"
	"os"
	"strings"

	"github.com/nemuio-o/createcode/internal/diagnostics"
)

// handleDiagnostics runs the read-only diagnostic checks. GET only; the normal
// read scope applies. ?format=text returns a human-readable report.
func (s *server) handleDiagnostics(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use GET")
		return
	}
	cwd, err := os.Getwd()
	if err != nil {
		writeProblem(w, http.StatusInternalServerError, "diagnostics unavailable", err.Error())
		return
	}
	report := diagnostics.Collect(r.Context(), currentDiagnosticsOptions(cwd))
	if strings.EqualFold(r.URL.Query().Get("format"), "text") {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		fmt.Fprint(w, diagnostics.FormatText(report))
		return
	}
	writeJSON(w, http.StatusOK, report)
}
