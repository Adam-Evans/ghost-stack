package web

import (
	"net/http"
	"time"

	"github.com/Adam-Evans/ghost-stack/internal/arch"
	"github.com/Adam-Evans/ghost-stack/internal/i18n"
	"github.com/Adam-Evans/ghost-stack/internal/view"
)

// The first-run pages. Delete this file, internal/view/welcome.templ and the
// welcome routes in server.go once the app has its own home page.

func (s *server) welcome(w http.ResponseWriter, r *http.Request) {
	s.renderWelcome(w, r, "")
}

// welcomePing answers the ping button: a fragment for htmx, the whole page with
// the answer filled in when JavaScript is off.
func (s *server) welcomePing(w http.ResponseWriter, r *http.Request) {
	start := time.Now()
	msg := i18n.T(r.Context(), "Go rendered this at %s in %s. htmx swapped it in.",
		start.Format("15:04:05.000"), time.Since(start).Round(time.Microsecond))
	if isHTMX(r) {
		s.render(w, r, http.StatusOK, view.Ping(msg))
		return
	}
	s.renderWelcome(w, r, msg)
}

func (s *server) renderWelcome(w http.ResponseWriter, r *http.Request, ping string) {
	n, err := s.Todos.Count(r.Context())
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.render(w, r, http.StatusOK, view.Welcome(s.About, n, ping))
}

func (s *server) architecture(w http.ResponseWriter, r *http.Request) {
	s.render(w, r, http.StatusOK, view.Architecture(arch.Tiers, arch.ByTier()))
}
