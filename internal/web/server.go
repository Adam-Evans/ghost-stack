// Package web is the HTTP layer: routes, handlers and middleware. Handlers turn
// requests into feature calls and results into HTML; the rules live in the
// feature packages. internal/arch enforces the boundaries.
package web

import (
	"bytes"
	"context"
	"log/slog"
	"net/http"

	"github.com/a-h/templ"

	"github.com/Adam-Evans/ghost-stack/assets"
	"github.com/Adam-Evans/ghost-stack/internal/todo"
	"github.com/Adam-Evans/ghost-stack/internal/traffic"
	"github.com/Adam-Evans/ghost-stack/internal/view"
)

// Deps are the long-lived things handlers share.
type Deps struct {
	Todos   *todo.Service
	Traffic *traffic.Simulator
	Assets  *assets.Assets
	Log     *slog.Logger
	Health  func(context.Context) error // nil error means ready to serve
	About   view.About                  // facts about this build, shown on the welcome page
}

type server struct{ Deps }

// New returns the full HTTP handler: routes plus middleware.
func New(d Deps) http.Handler {
	s := &server{Deps: d}

	mux := http.NewServeMux()
	mux.Handle("GET /assets/", d.Assets.Handler())
	mux.HandleFunc("GET /healthz", s.health)
	mux.HandleFunc("GET /{$}", s.welcome)
	mux.HandleFunc("GET /welcome/ping", s.welcomePing)
	mux.HandleFunc("GET /architecture", s.architecture)
	mux.HandleFunc("GET /traffic", s.traffic)
	mux.HandleFunc("GET /traffic/feed", s.trafficFeed)
	mux.HandleFunc("GET /traffic/stream", s.streamTraffic)
	mux.HandleFunc("GET /todos", s.todos)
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
	if err := s.Health(r.Context()); err != nil {
		http.Error(w, "not ready", http.StatusServiceUnavailable)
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
