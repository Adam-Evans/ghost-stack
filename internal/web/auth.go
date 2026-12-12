package web

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/go-webauthn/webauthn/protocol"

	"github.com/Adam-Evans/ghost-stack/internal/auth"
	"github.com/Adam-Evans/ghost-stack/internal/i18n"
	"github.com/Adam-Evans/ghost-stack/internal/view"
)

// __Host- cookies must be Secure, Path=/ and have no Domain, so no subdomain
// or plain-HTTP page can set or overwrite them. Browsers treat localhost as
// secure, so this works in development too.
const (
	sessionCookie = "__Host-session"
	oidcCookie    = "__Host-oidc"
)

type userCtxKey struct{}

// currentUser is the signed-in user for this request, if any.
func currentUser(ctx context.Context) (auth.User, bool) {
	u, ok := ctx.Value(userCtxKey{}).(auth.User)
	return u, ok
}

// withSession loads the user behind the session cookie, if there is one.
func (s *server) withSession(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		c, err := r.Cookie(sessionCookie)
		if err != nil || strings.HasPrefix(r.URL.Path, "/assets/") {
			next.ServeHTTP(w, r)
			return
		}
		u, err := s.Auth.SessionUser(r.Context(), c.Value)
		switch {
		case errors.Is(err, auth.ErrNotFound):
			clearCookie(w, sessionCookie)
		case err != nil:
			s.fail(w, r, err)
			return
		default:
			ctx := context.WithValue(r.Context(), userCtxKey{}, u)
			r = r.WithContext(view.WithUser(ctx, u.Email))
		}
		next.ServeHTTP(w, r)
	})
}

// requireUser sends visitors who aren't signed in to the login page, and
// keeps signed-in pages out of shared caches.
func (s *server) requireUser(h http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		if _, ok := currentUser(r.Context()); !ok {
			login := "/login?next=" + url.QueryEscape(r.URL.RequestURI())
			if isHTMX(r) {
				w.Header().Set("HX-Redirect", login)
				return
			}
			http.Redirect(w, r, login, http.StatusSeeOther)
			return
		}
		w.Header().Set("Cache-Control", "private, no-store")
		h(w, r)
	}
}

func (s *server) loginPage(r *http.Request) view.LoginPage {
	return view.LoginPage{
		Next:       safeNext(r.FormValue("next")),
		EmailLinks: s.Auth.EmailLinks(),
		OIDCName:   s.Auth.OIDCName(),
	}
}

func (s *server) login(w http.ResponseWriter, r *http.Request) {
	if _, ok := currentUser(r.Context()); ok {
		http.Redirect(w, r, safeNext(r.FormValue("next")), http.StatusSeeOther)
		return
	}
	s.render(w, r, http.StatusOK, view.Login(s.loginPage(r)))
}

func (s *server) loginPassword(w http.ResponseWriter, r *http.Request) {
	email := r.FormValue("email")
	u, err := s.Auth.PasswordLogin(r.Context(), email, r.FormValue("password"), s.clientIP(r))
	if status, msg, ok := authError(r.Context(), err); ok {
		p := s.loginPage(r)
		p.Email, p.Error = email, msg
		s.render(w, r, status, view.Login(p))
		return
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.signIn(w, r, u, safeNext(r.FormValue("next")))
}

func (s *server) sendLoginLink(w http.ResponseWriter, r *http.Request) {
	if !s.Auth.EmailLinks() {
		http.NotFound(w, r)
		return
	}
	err := s.Auth.SendLoginLink(r.Context(), r.FormValue("email"), s.clientIP(r))
	if status, msg, ok := authError(r.Context(), err); ok {
		p := s.loginPage(r)
		p.Email, p.Error = r.FormValue("email"), msg
		s.render(w, r, status, view.Login(p))
		return
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	setFlash(w, i18n.T(r.Context(), "If that email has an account, a sign-in link is on its way. It works once, for 15 minutes."))
	http.Redirect(w, r, "/login", http.StatusSeeOther)
}

// confirmLoginLink shows a button rather than signing in on GET: mail scanners
// open every link in a message, and would spend the one-time token first.
func (s *server) confirmLoginLink(w http.ResponseWriter, r *http.Request) {
	s.render(w, r, http.StatusOK, view.LinkConfirm(r.URL.Query().Get("token")))
}

func (s *server) useLoginLink(w http.ResponseWriter, r *http.Request) {
	u, err := s.Auth.UseLoginLink(r.Context(), r.FormValue("token"))
	if errors.Is(err, auth.ErrNotFound) {
		p := s.loginPage(r)
		p.Error = i18n.T(r.Context(), "That link has expired or was already used. Ask for a new one below.")
		s.render(w, r, http.StatusBadRequest, view.Login(p))
		return
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.signIn(w, r, u, "/account")
}

func (s *server) signupForm(w http.ResponseWriter, r *http.Request) {
	s.render(w, r, http.StatusOK, view.SignUp(view.SignUpPage{}))
}

func (s *server) signup(w http.ResponseWriter, r *http.Request) {
	email := r.FormValue("email")
	u, err := s.Auth.SignUp(r.Context(), email, r.FormValue("password"))
	if status, msg, ok := authError(r.Context(), err); ok {
		s.render(w, r, status, view.SignUp(view.SignUpPage{Email: email, Error: msg}))
		return
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	setFlash(w, i18n.T(r.Context(), "Your account is ready. Add a passkey so you can sign in without a password."))
	s.signIn(w, r, u, "/account")
}

func (s *server) logout(w http.ResponseWriter, r *http.Request) {
	if c, err := r.Cookie(sessionCookie); err == nil {
		if err := s.Auth.EndSession(r.Context(), c.Value); err != nil {
			s.fail(w, r, err)
			return
		}
	}
	clearCookie(w, sessionCookie)
	http.Redirect(w, r, "/", http.StatusSeeOther)
}

func (s *server) account(w http.ResponseWriter, r *http.Request) {
	s.renderAccount(w, r, http.StatusOK, "")
}

func (s *server) renderAccount(w http.ResponseWriter, r *http.Request, status int, errMsg string) {
	u, _ := currentUser(r.Context())
	keys, err := s.Auth.Passkeys(r.Context(), u.ID)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	token := ""
	if c, err := r.Cookie(sessionCookie); err == nil {
		token = c.Value
	}
	sessions, err := s.Auth.Sessions(r.Context(), u.ID, token)
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.render(w, r, status, view.Account(view.AccountPage{User: u, Passkeys: keys, Sessions: sessions, Error: errMsg}))
}

func (s *server) setPassword(w http.ResponseWriter, r *http.Request) {
	u, _ := currentUser(r.Context())
	err := s.Auth.SetPassword(r.Context(), u.ID, r.FormValue("password"))
	if status, msg, ok := authError(r.Context(), err); ok {
		s.renderAccount(w, r, status, msg)
		return
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	setFlash(w, i18n.T(r.Context(), "Password saved."))
	http.Redirect(w, r, "/account", http.StatusSeeOther)
}

func (s *server) endOtherSessions(w http.ResponseWriter, r *http.Request) {
	u, _ := currentUser(r.Context())
	c, _ := r.Cookie(sessionCookie)
	if _, err := s.Auth.EndOtherSessions(r.Context(), u.ID, c.Value); err != nil {
		s.fail(w, r, err)
		return
	}
	setFlash(w, i18n.T(r.Context(), "Signed out everywhere else."))
	http.Redirect(w, r, "/account", http.StatusSeeOther)
}

func (s *server) deletePasskey(w http.ResponseWriter, r *http.Request) {
	u, _ := currentUser(r.Context())
	err := s.Auth.DeletePasskey(r.Context(), u.ID, r.PathValue("id"))
	if errors.Is(err, auth.ErrNotFound) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	setFlash(w, i18n.T(r.Context(), "Passkey removed."))
	http.Redirect(w, r, "/account", http.StatusSeeOther)
}

// The passkey endpoints speak JSON to assets/js/passkeys.js.

func (s *server) passkeyRegisterBegin(w http.ResponseWriter, r *http.Request) {
	u, _ := currentUser(r.Context())
	opts, flow, err := s.Auth.BeginPasskeyRegistration(r.Context(), u.ID)
	if err != nil {
		s.failJSON(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"flow": flow, "options": opts})
}

func (s *server) passkeyRegisterFinish(w http.ResponseWriter, r *http.Request) {
	u, _ := currentUser(r.Context())
	parsed, err := protocol.ParseCredentialCreationResponseBody(http.MaxBytesReader(w, r.Body, 64<<10))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"message": i18n.T(r.Context(), "Your browser sent a reply we couldn't read.")})
		return
	}
	if err := s.Auth.FinishPasskeyRegistration(r.Context(), u.ID, r.URL.Query().Get("flow"), parsed, r.UserAgent()); err != nil {
		s.failJSON(w, r, err)
		return
	}
	setFlash(w, i18n.T(r.Context(), "Passkey added. Next time, sign in with it."))
	writeJSON(w, http.StatusOK, map[string]string{"redirect": "/account"})
}

func (s *server) passkeyLoginBegin(w http.ResponseWriter, r *http.Request) {
	opts, flow, err := s.Auth.BeginPasskeyLogin()
	if err != nil {
		s.failJSON(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"flow": flow, "options": opts})
}

func (s *server) passkeyLoginFinish(w http.ResponseWriter, r *http.Request) {
	parsed, err := protocol.ParseCredentialRequestResponseBody(http.MaxBytesReader(w, r.Body, 64<<10))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"message": i18n.T(r.Context(), "Your browser sent a reply we couldn't read.")})
		return
	}
	u, err := s.Auth.FinishPasskeyLogin(r.Context(), r.URL.Query().Get("flow"), parsed)
	if err != nil {
		s.failJSON(w, r, err)
		return
	}
	if err := s.startSession(w, r, u); err != nil {
		s.failJSON(w, r, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"redirect": safeNext(r.URL.Query().Get("next"))})
}

func (s *server) oidcStart(w http.ResponseWriter, r *http.Request) {
	redirect, flow, err := s.Auth.StartOIDC(r.Context())
	if errors.Is(err, auth.ErrNotFound) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	next := base64.RawURLEncoding.EncodeToString([]byte(safeNext(r.URL.Query().Get("next"))))
	// Lax lets the cookie ride along on the provider's top-level redirect back.
	http.SetCookie(w, &http.Cookie{Name: oidcCookie, Value: flow + "." + next, Path: "/", MaxAge: 600,
		HttpOnly: true, Secure: true, SameSite: http.SameSiteLaxMode})
	http.Redirect(w, r, redirect, http.StatusFound)
}

func (s *server) oidcCallback(w http.ResponseWriter, r *http.Request) {
	c, err := r.Cookie(oidcCookie)
	clearCookie(w, oidcCookie)
	q := r.URL.Query()
	if err != nil || q.Get("error") != "" {
		p := s.loginPage(r)
		p.Error = i18n.T(r.Context(), "Sign-in with %s didn't finish. Try again.", s.Auth.OIDCName())
		s.render(w, r, http.StatusBadRequest, view.Login(p))
		return
	}
	flow, next, _ := strings.Cut(c.Value, ".")
	nextPath, _ := base64.RawURLEncoding.DecodeString(next)
	u, err := s.Auth.FinishOIDC(r.Context(), flow, q.Get("state"), q.Get("code"))
	if status, msg, ok := authError(r.Context(), err); ok {
		p := s.loginPage(r)
		p.Error = msg
		s.render(w, r, status, view.Login(p))
		return
	}
	if err != nil {
		s.fail(w, r, err)
		return
	}
	s.signIn(w, r, u, safeNext(string(nextPath)))
}

// signIn starts a fresh session and redirects; a session token from before
// sign-in is never reused (that would allow session fixation).
func (s *server) signIn(w http.ResponseWriter, r *http.Request, u auth.User, next string) {
	if err := s.startSession(w, r, u); err != nil {
		s.fail(w, r, err)
		return
	}
	http.Redirect(w, r, next, http.StatusSeeOther)
}

func (s *server) startSession(w http.ResponseWriter, r *http.Request, u auth.User) error {
	if c, err := r.Cookie(sessionCookie); err == nil {
		s.Auth.EndSession(r.Context(), c.Value)
	}
	token, err := s.Auth.StartSession(r.Context(), u.ID, r.UserAgent())
	if err != nil {
		return err
	}
	http.SetCookie(w, &http.Cookie{Name: sessionCookie, Value: token, Path: "/", MaxAge: int(auth.MaxAge / time.Second),
		HttpOnly: true, Secure: true, SameSite: http.SameSiteLaxMode})
	return nil
}

func clearCookie(w http.ResponseWriter, name string) {
	http.SetCookie(w, &http.Cookie{Name: name, Value: "", Path: "/", MaxAge: -1, HttpOnly: true, Secure: true, SameSite: http.SameSiteLaxMode})
}

// authError maps feature errors to a status and a message safe to show.
func authError(ctx context.Context, err error) (int, string, bool) {
	if inv, ok := errors.AsType[*auth.InvalidError](err); ok {
		return http.StatusUnprocessableEntity, i18n.Translate(ctx, inv.Message, inv.Args...), true
	}
	switch {
	case errors.Is(err, auth.ErrBadCredentials):
		return http.StatusUnprocessableEntity, i18n.Translate(ctx, auth.ErrBadCredentials.Error()), true
	case errors.Is(err, auth.ErrRateLimited):
		return http.StatusTooManyRequests, i18n.Translate(ctx, auth.ErrRateLimited.Error()), true
	}
	return 0, "", false
}

func (s *server) failJSON(w http.ResponseWriter, r *http.Request, err error) {
	if status, msg, ok := authError(r.Context(), err); ok {
		writeJSON(w, status, map[string]string{"message": msg})
		return
	}
	s.Log.ErrorContext(r.Context(), "request failed", "path", r.URL.Path, "err", err)
	writeJSON(w, http.StatusInternalServerError, map[string]string{"message": i18n.T(r.Context(), "Something went wrong on our side.")})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	json.NewEncoder(w).Encode(v)
}

// safeNext allows only paths on this site, so ?next= can't send someone elsewhere.
func safeNext(next string) string {
	if !strings.HasPrefix(next, "/") || strings.HasPrefix(next, "//") || strings.HasPrefix(next, "/\\") {
		return "/"
	}
	return next
}

// clientIP is the address rate limits count against. Behind a reverse proxy
// every request comes from the proxy, so with TrustProxy the last
// X-Forwarded-For entry (the one the proxy added) is used instead.
func (s *server) clientIP(r *http.Request) string {
	if s.TrustProxy {
		if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
			parts := strings.Split(xff, ",")
			return strings.TrimSpace(parts[len(parts)-1])
		}
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}
