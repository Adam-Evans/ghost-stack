package web

import (
	"net/http"

	"github.com/Adam-Evans/ghost-stack/internal/view"
)

func (s *server) uiGallery(w http.ResponseWriter, r *http.Request) {
	s.render(w, r, http.StatusOK, view.UIGallery())
}

func (s *server) uiSample(w http.ResponseWriter, r *http.Request) {
	s.render(w, r, http.StatusOK, view.UISample())
}
