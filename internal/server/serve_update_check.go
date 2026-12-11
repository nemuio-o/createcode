package server

import (
	"net/http"

	"github.com/nemuio-o/createcode/internal/update"
)

var updateRepo = update.DefaultRepo

func (s *server) handleUpdateCheck(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writeProblem(w, http.StatusMethodNotAllowed, "method not allowed", "use GET")
		return
	}
	res, err := update.Check(r.Context(), update.Options{CurrentVersion: version, Repo: updateRepo, NoCache: r.URL.Query().Get("refresh") == "1"})
	if err != nil {
		writeProblemDetail(w, http.StatusBadGateway, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, res)
}
