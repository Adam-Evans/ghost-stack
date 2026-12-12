package web

import (
	"net/http"
	"strings"

	"github.com/Adam-Evans/ghost-stack/internal/i18n"
	"github.com/Adam-Evans/ghost-stack/internal/view"
)

const languageCookie = "lang"

// withLocale picks each request's language (saved choice, cookie, browser,
// English) and puts it, with the picker's choices, in the request context.
// It runs inside withSession, which loads the saved choice.
func (s *server) withLocale(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/assets/") {
			next.ServeHTTP(w, r)
			return
		}
		var saved, cookie string
		if u, ok := currentUser(r.Context()); ok {
			saved = u.Locale
		}
		if c, err := r.Cookie(languageCookie); err == nil {
			cookie = c.Value
		}
		l := s.I18n.Resolve(saved, cookie, r.Header.Get("Accept-Language"))
		// The same URL serves different languages, so shared caches must key on these.
		w.Header().Add("Vary", "Accept-Language, Cookie")
		ctx := i18n.WithLocale(r.Context(), l)
		ctx = view.WithLanguages(ctx, s.I18n.Locales(), r.URL.RequestURI())
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// setLanguage remembers the reader's choice in a cookie, and on their account
// when signed in, then sends them back to the page they were on.
func (s *server) setLanguage(w http.ResponseWriter, r *http.Request) {
	l, ok := s.I18n.Lookup(r.FormValue("lang"))
	if !ok {
		http.Error(w, "unknown language", http.StatusBadRequest)
		return
	}
	http.SetCookie(w, &http.Cookie{
		Name: languageCookie, Value: l.Code, Path: "/", MaxAge: 365 * 24 * 60 * 60,
		HttpOnly: true, Secure: true, SameSite: http.SameSiteLaxMode,
	})
	if u, ok := currentUser(r.Context()); ok {
		if err := s.Auth.SetLocale(r.Context(), u.ID, l.Code); err != nil {
			s.fail(w, r, err)
			return
		}
	}
	http.Redirect(w, r, safeNext(r.FormValue("next")), http.StatusSeeOther)
}
