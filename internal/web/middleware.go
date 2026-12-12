package web

import (
	"log/slog"
	"net/http"
	"time"

	"github.com/Adam-Evans/ghost-stack/assets"
	"github.com/Adam-Evans/ghost-stack/internal/i18n"
	"github.com/Adam-Evans/ghost-stack/internal/obs"
	"github.com/Adam-Evans/ghost-stack/internal/view"
)

func withAssets(a *assets.Assets, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		next.ServeHTTP(w, r.WithContext(view.WithAssets(r.Context(), a.URL)))
	})
}

// securityHeaders sets a strict CSP: same-origin scripts and styles only, no inline
// code, no eval. htmx features that evaluate JS (hx-on, trigger filters, js: values)
// need the hx-csp extension under this policy.
func securityHeaders(next http.Handler) http.Handler {
	const csp = "default-src 'self'; script-src 'self'; style-src 'self'; img-src 'self' data:; " +
		"connect-src 'self'; base-uri 'self'; form-action 'self'; frame-ancestors 'none'"
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", csp)
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "same-origin")
		next.ServeHTTP(w, r)
	})
}

func logRequests(log *slog.Logger, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(rec, r)
		log.InfoContext(r.Context(), "request",
			"method", r.Method, "path", r.URL.Path, "status", rec.status, "dur", time.Since(start))
	})
}

func recoverPanics(log *slog.Logger, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		defer func() {
			if v := recover(); v != nil {
				if v == http.ErrAbortHandler {
					panic(v)
				}
				log.ErrorContext(r.Context(), "panic", "path", r.URL.Path, "value", v)
				obs.CapturePanic(r.Context(), v)
				http.Error(w, i18n.T(r.Context(), "Something went wrong."), http.StatusInternalServerError)
			}
		}()
		next.ServeHTTP(w, r)
	})
}

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (s *statusRecorder) WriteHeader(code int) {
	s.status = code
	s.ResponseWriter.WriteHeader(code)
}

// Unwrap lets http.ResponseController reach the real writer, which SSE needs to flush.
func (s *statusRecorder) Unwrap() http.ResponseWriter { return s.ResponseWriter }
