package web

import (
	"context"
	"net/http"

	"github.com/a-h/templ"

	"github.com/Adam-Evans/ghost-stack/internal/view"
)

func (s *server) traffic(w http.ResponseWriter, r *http.Request) {
	s.render(w, r, http.StatusOK, view.Traffic(s.Traffic.Metrics(), s.Traffic.Feed()))
}

// streamTraffic pushes fresh metrics to each open tab every time the simulator ticks.
func (s *server) streamTraffic(w http.ResponseWriter, r *http.Request) {
	changes := s.Traffic.Changes(r.Context())
	stream(w, r, changes, func(context.Context) (templ.Component, error) {
		return view.TrafficUpdate(s.Traffic.Metrics()), nil
	})
}

// trafficFeed answers the poller. The feed's version travels as HX-PTag: if the
// browser already has this version, a bodyless 304 tells htmx to skip the swap.
func (s *server) trafficFeed(w http.ResponseWriter, r *http.Request) {
	f := s.Traffic.Feed()
	w.Header().Set("Cache-Control", "no-cache")
	w.Header().Set("HX-PTag", f.Version)
	if isHTMX(r) && r.Header.Get("HX-PTag") == f.Version {
		w.WriteHeader(http.StatusNotModified)
		return
	}
	s.respond(w, r, http.StatusOK, view.Traffic(s.Traffic.Metrics(), f), view.TrafficFeed(f))
}
