// Package web is the HTTP layer: routes, handlers and middleware. Handlers turn
// requests into feature calls and results into HTML; the rules live in the
// feature packages. internal/arch enforces the boundaries.
package web

import (
	"bytes"
	"context"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/a-h/templ"

	"github.com/Adam-Evans/ghost-stack/assets"
	"github.com/Adam-Evans/ghost-stack/internal/auth"
	"github.com/Adam-Evans/ghost-stack/internal/cms"
	"github.com/Adam-Evans/ghost-stack/internal/i18n"
	"github.com/Adam-Evans/ghost-stack/internal/obs"

	// demo:start
	"github.com/Adam-Evans/ghost-stack/internal/ops"
	"github.com/Adam-Evans/ghost-stack/internal/todo"
	"github.com/Adam-Evans/ghost-stack/internal/traffic"
	"github.com/Adam-Evans/ghost-stack/internal/view"
	// demo:end
)

// Deps are the long-lived things handlers share.
type Deps struct {
	Assets *assets.Assets
	Log    *slog.Logger
	Health func(context.Context) error // nil error means ready to serve
	API    http.Handler                // the JSON API from internal/api, mounted at /api/
	Auth   *auth.Service               // accounts and sessions
	I18n   *i18n.Catalog               // languages on offer; nil means English and Spanish
	CMS    *cms.Service                // the optional CMS; nil turns it off
	// Editors are the emails (lower case) that may use the CMS editor.
	Editors []string
	// TrustProxy reads the client address from X-Forwarded-For; set it only
	// behind a reverse proxy that sets that header (Caddy, nginx, an ingress).
	TrustProxy bool
	// InsecureCookies leaves Secure and the __Host- prefix off cookies, for
	// plain-http dev servers reached by IP or .local name. Never in production.
	InsecureCookies bool

	// demo:start
	Todos   *todo.Service
	Traffic *traffic.Simulator
	Ops     *ops.Console
	About   view.About // facts about this build, shown on the welcome page
	// demo:end
}

type server struct{ Deps }

// New returns the full HTTP handler: routes plus middleware.
func New(d Deps) http.Handler {
	if d.I18n == nil {
		c, err := i18n.New(false)
		if err != nil {
			panic(err) // the catalogues are embedded, and their own tests load them
		}
		d.I18n = c
	}
	s := &server{Deps: d}

	mux := http.NewServeMux()
	mux.Handle("GET /assets/", d.Assets.Handler())
	mux.HandleFunc("GET /healthz", s.health)
	if d.CMS != nil {
		mux.HandleFunc("GET /media/{name}", s.media)
		s.cmsRoutes(mux)
	}
	if d.API != nil {
		mux.Handle("/api/", d.API)
	}

	mux.HandleFunc("GET /login", s.login)
	mux.HandleFunc("POST /login", s.loginPassword)
	mux.HandleFunc("POST /login/link", s.sendLoginLink)
	mux.HandleFunc("GET /login/link", s.confirmLoginLink)
	mux.HandleFunc("POST /login/link/use", s.useLoginLink)
	mux.HandleFunc("GET /signup", s.signupForm)
	mux.HandleFunc("POST /signup", s.signup)
	mux.HandleFunc("POST /logout", s.logout)
	mux.HandleFunc("POST /language", s.setLanguage)
	mux.HandleFunc("GET /account", s.requireUser(s.account))
	mux.HandleFunc("POST /account/password", s.requireUser(s.setPassword))
	mux.HandleFunc("POST /account/sessions/end-others", s.requireUser(s.endOtherSessions))
	mux.HandleFunc("POST /account/passkeys/{id}/delete", s.requireUser(s.deletePasskey))
	mux.HandleFunc("POST /auth/passkeys/register/begin", s.requireUser(s.passkeyRegisterBegin))
	mux.HandleFunc("POST /auth/passkeys/register/finish", s.requireUser(s.passkeyRegisterFinish))
	mux.HandleFunc("POST /auth/passkeys/login/begin", s.passkeyLoginBegin)
	mux.HandleFunc("POST /auth/passkeys/login/finish", s.passkeyLoginFinish)
	mux.HandleFunc("GET /auth/oidc/start", s.oidcStart)
	mux.HandleFunc("GET /auth/oidc/callback", s.oidcCallback)
	mux.HandleFunc("GET /ui", s.uiGallery)
	mux.HandleFunc("GET /ui/sample", s.uiSample)
	mux.HandleFunc("POST /ui/toast", s.uiToast)
	mux.HandleFunc("GET /ui/table", s.uiTable)
	mux.HandleFunc("POST /ui/table/{id}/paid", s.uiInvoicePaid)
	mux.HandleFunc("GET /ui/photos/{n}", s.uiPhoto)
	// demo:replace mux.HandleFunc("GET /{$}", s.home)

	// Demo routes. `task init` removes them along with the demo packages.
	// demo:start
	mux.HandleFunc("GET /{$}", s.welcome)
	mux.HandleFunc("GET /welcome/ping", s.welcomePing)
	mux.HandleFunc("GET /architecture", s.architecture)
	mux.HandleFunc("GET /traffic", s.traffic)
	mux.HandleFunc("GET /traffic/feed", s.trafficFeed)
	mux.HandleFunc("GET /traffic/stream", s.streamTraffic)
	mux.HandleFunc("GET /ops", s.ops)
	mux.HandleFunc("GET /ops/tasks", s.opsTasks)
	mux.HandleFunc("POST /ops/tasks/{id}/{action}", s.opsAction)
	mux.HandleFunc("GET /ops/stream", s.streamOps)
	mux.HandleFunc("GET /ops/speed", s.opsSpeed)
	mux.HandleFunc("GET /todos", s.todos)
	mux.HandleFunc("POST /todos", s.createTodo)
	mux.HandleFunc("POST /todos/{id}/toggle", s.toggleTodo)
	mux.HandleFunc("POST /todos/{id}/delete", s.deleteTodo)
	mux.HandleFunc("GET /todos/stream", s.streamTodos)
	// demo:end

	var h http.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.HasPrefix(r.URL.Path, "/api/") { // the API names its own routes
			_, pattern := mux.Handler(r)
			obs.Route(r.Context(), pattern)
		}
		mux.ServeHTTP(w, r)
	})
	// Panics are recovered inside styleErrors so they get the error page, and
	// styleErrors sits inside compress so it never replaces an already-gzipped body.
	h = recoverPanics(d.Log, h)
	h = s.styleErrors(h)
	h = s.withFlash(h)
	h = withAssets(d.Assets, h)
	h = s.withLocale(h)
	h = s.withSession(h)
	h = http.NewCrossOriginProtection().Handler(h)
	h = securityHeaders(h)
	h = compress(h)
	h = logRequests(d.Log, h)
	h = obs.Middleware(h)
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
	start := time.Now()
	if err := c.Render(r.Context(), &buf); err != nil {
		s.fail(w, r, err)
		return
	}
	// Visible in the browser's network panel, so render cost is always one click away.
	w.Header().Set("Server-Timing", fmt.Sprintf("render;dur=%.3f", float64(time.Since(start).Microseconds())/1000))
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	w.Write(buf.Bytes())
}

func (s *server) fail(w http.ResponseWriter, r *http.Request, err error) {
	s.Log.ErrorContext(r.Context(), "request failed", "method", r.Method, "path", r.URL.Path, "err", err)
	obs.CaptureError(r.Context(), err)
	http.Error(w, i18n.T(r.Context(), "Something went wrong."), http.StatusInternalServerError)
}
