package web

import (
	"net/http"

	"github.com/Adam-Evans/ghost-stack/internal/view"
)

// home is the starter home page `task init` routes / to once the demos are gone.
func (s *server) home(w http.ResponseWriter, r *http.Request) {
	s.render(w, r, http.StatusOK, view.Home())
}
