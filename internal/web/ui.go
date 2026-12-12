package web

import (
	"net/http"
	"slices"

	"github.com/Adam-Evans/ghost-stack/internal/view"
)

func (s *server) uiGallery(w http.ResponseWriter, r *http.Request) {
	tab := r.URL.Query().Get("tab")
	if !slices.Contains([]string{"invoices", "methods", "usage"}, tab) {
		tab = "invoices"
	}
	s.render(w, r, http.StatusOK, view.UIGallery(tab))
}

func (s *server) uiSample(w http.ResponseWriter, r *http.Request) {
	s.render(w, r, http.StatusOK, view.UISample())
}

func (s *server) uiToast(w http.ResponseWriter, r *http.Request) {
	setFlash(w, "Saved. This notice fades on its own.")
	http.Redirect(w, r, "/ui#toasts", http.StatusSeeOther)
}
