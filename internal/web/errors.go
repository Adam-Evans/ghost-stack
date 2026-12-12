package web

import (
	"bytes"
	"encoding/base64"
	"net/http"
	"strings"

	"github.com/Adam-Evans/ghost-stack/internal/obs"
	"github.com/Adam-Evans/ghost-stack/internal/view"
)

// styleErrors turns the plain-text errors that http.Error, http.NotFound and
// the mux's own 404/405 write into the app's error page, so handlers keep using
// those calls. Status and headers (such as Allow on a 405) are kept.
func (s *server) styleErrors(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		p := r.URL.Path
		if strings.HasPrefix(p, "/api/") || strings.HasPrefix(p, "/assets/") || p == "/healthz" {
			next.ServeHTTP(w, r)
			return
		}
		next.ServeHTTP(&errorWriter{ResponseWriter: w, s: s, r: r}, r)
	})
}

type errorWriter struct {
	http.ResponseWriter
	s       *server
	r       *http.Request
	started bool
	styled  bool
}

func (e *errorWriter) WriteHeader(code int) {
	if code < 200 { // 1xx (e.g. 103 Early Hints) may come before the real status
		e.ResponseWriter.WriteHeader(code)
		return
	}
	if e.started {
		return
	}
	e.started = true
	h := e.Header()
	if code < 400 || !strings.HasPrefix(h.Get("Content-Type"), "text/plain") {
		e.ResponseWriter.WriteHeader(code)
		return
	}
	e.styled = true
	var buf bytes.Buffer
	ctx := e.r.Context()
	page := view.ErrorPage(code, obs.RequestID(ctx))
	if isHTMX(e.r) && e.r.Header.Get("HX-Request-Type") != "full" {
		// htmx swaps error responses too; without this the page would land inside
		// whatever element made the request.
		page = view.ErrorAlert(code, obs.RequestID(ctx))
		h.Set("HX-Retarget", "#flash")
		h.Set("HX-Reswap", "innerHTML")
	}
	if err := page.Render(ctx, &buf); err != nil {
		e.s.Log.ErrorContext(ctx, "error page failed to render", "err", err)
		e.ResponseWriter.WriteHeader(code)
		return
	}
	h.Set("Content-Type", "text/html; charset=utf-8")
	h.Del("Content-Length")
	h.Set("Cache-Control", "no-store")
	e.ResponseWriter.WriteHeader(code)
	e.ResponseWriter.Write(buf.Bytes())
}

func (e *errorWriter) Write(b []byte) (int, error) {
	if !e.started {
		e.WriteHeader(http.StatusOK)
	}
	if e.styled {
		return len(b), nil // the plain-text body, already replaced
	}
	return e.ResponseWriter.Write(b)
}

// Unwrap lets http.ResponseController reach the real writer to flush SSE.
func (e *errorWriter) Unwrap() http.ResponseWriter { return e.ResponseWriter }

// __Host- means only this origin can set it, so the text is the app's own.
const flashCookie = "__Host-flash"

// setFlash shows msg once, on the page the browser loads next (normally after
// a redirect). It works the same with or without JavaScript.
func setFlash(w http.ResponseWriter, msg string) {
	http.SetCookie(w, &http.Cookie{Name: flashCookie, Value: base64.RawURLEncoding.EncodeToString([]byte(msg)),
		Path: "/", MaxAge: 60, HttpOnly: true, Secure: true, SameSite: http.SameSiteLaxMode})
}

// withFlash moves a pending flash message into the page being rendered and
// clears it. htmx fragment requests leave it for the next full page, because
// fragments don't render the layout's flash region.
func withFlash(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := r.Cookie(flashCookie)
		fragment := isHTMX(r) && r.Header.Get("HX-Request-Type") != "full"
		if err != nil || fragment || strings.HasPrefix(r.URL.Path, "/assets/") {
			next.ServeHTTP(w, r)
			return
		}
		clearCookie(w, flashCookie)
		if msg, err := base64.RawURLEncoding.DecodeString(c.Value); err == nil && len(msg) > 0 {
			r = r.WithContext(view.WithFlash(r.Context(), string(msg)))
		}
		next.ServeHTTP(w, r)
	})
}
