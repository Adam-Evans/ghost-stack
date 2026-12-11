// Package web wires routes, handlers and middleware.
package web

import (
	"bytes"
	"database/sql"
	"log/slog"
	"net/http"

	"github.com/a-h/templ"

	"github.com/Adam-Evans/ghost-stack/assets"
	"github.com/Adam-Evans/ghost-stack/internal/events"
	"github.com/Adam-Evans/ghost-stack/internal/store"
)

// Deps are the long-lived things handlers share.
type Deps struct {
	DB     *sql.DB
	Events *events.Broker
	Assets *assets.Assets
	Log    *slog.Logger
}

type server struct {
	Deps
	q *store.Queries
}

// New returns the full HTTP handler: routes plus middleware.
func New(d Deps) http.Handler {
	s := &server{Deps: d, q: store.New(d.DB)}

	mux := http.NewServeMux()
	mux.Handle("GET /assets/", d.Assets.Handler())
	mux.HandleFunc("GET /healthz", s.health)
	mux.HandleFunc("GET /{$}", s.home)
	mux.HandleFunc("POST /todos", s.createTodo)
	mux.HandleFunc("POST /todos/{id}/toggle", s.toggleTodo)
	mux.HandleFunc("POST /todos/{id}/delete", s.deleteTodo)
	mux.HandleFunc("GET /todos/stream", s.streamTodos)

	var h http.Handler = mux
	h = withAssets(d.Assets, h)
	h = http.NewCrossOriginProtection().Handler(h)
	h = securityHeaders(h)
	h = logRequests(d.Log, h)
	h = recoverPanics(d.Log, h)
	return h
}

func (s *server) health(w http.ResponseWriter, r *http.Request) {
	if err := s.DB.PingContext(r.Context()); err != nil {
		http.Error(w, "db unavailable", http.StatusServiceUnavailable)
		return
	}
	w.Write([]byte("ok"))
}

// isHTMX reports whether htmx sent the request. Plain form posts and links get
// full pages and redirects instead, so everything works without JavaScript.
func isHTMX(r *http.Request) bool {
	return r.Header.Get("HX-Request") == "true"
}

// respond sends fragment to htmx requests that swap part of the page, and page
// to everything else (first loads, boosted navigation, no-JS form posts).
func (s *server) respond(w http.ResponseWriter, r *http.Request, status int, page, fragment templ.Component) {
	w.Header().Add("Vary", "HX-Request, HX-Request-Type")
	c := page
	if isHTMX(r) && r.Header.Get("HX-Request-Type") != "full" {
		c = fragment
	}
	s.render(w, r, status, c)
}

// render buffers so a template error becomes a clean 500, not half a page.
func (s *server) render(w http.ResponseWriter, r *http.Request, status int, c templ.Component) {
	var buf bytes.Buffer
	if err := c.Render(r.Context(), &buf); err != nil {
		s.fail(w, r, err)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	w.Write(buf.Bytes())
}

func (s *server) fail(w http.ResponseWriter, r *http.Request, err error) {
	s.Log.ErrorContext(r.Context(), "request failed", "method", r.Method, "path", r.URL.Path, "err", err)
	http.Error(w, "Something went wrong.", http.StatusInternalServerError)
}
