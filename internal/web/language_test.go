package web_test

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
)

func getLang(t *testing.T, base, path, cookie, accept string) (*http.Response, string) {
	t.Helper()
	req, _ := http.NewRequest(http.MethodGet, base+path, nil)
	if cookie != "" {
		req.Header.Set("Cookie", cookie)
	}
	if accept != "" {
		req.Header.Set("Accept-Language", accept)
	}
	return do(t, req)
}

func TestPageLanguageFollowsTheBrowserThenTheCookie(t *testing.T) {
	srv := newServer(t)

	res, body := getLang(t, srv.URL, "/login", "", "")
	wantContains(t, body, `<html lang="en" dir="ltr"`, `>Sign in</a>`)
	if v := strings.Join(res.Header.Values("Vary"), ","); !strings.Contains(v, "Accept-Language") || !strings.Contains(v, "Cookie") {
		t.Errorf("Vary = %q: shared caches would mix languages", v)
	}

	_, body = getLang(t, srv.URL, "/login", "", "es-ES,es;q=0.9")
	wantContains(t, body, `<html lang="es" dir="ltr"`, `>Iniciar sesión</a>`, `>Saltar al contenido</a>`,
		`<option value="es" lang="es" translate="no" selected>Español</option>`)

	_, body = getLang(t, srv.URL, "/login", "lang=en", "es")
	wantContains(t, body, `<html lang="en"`)

	_, body = getLang(t, srv.URL, "/login", "lang=xx-nope", "es")
	wantContains(t, body, `<html lang="es"`) // an unknown cookie is ignored
}

func TestChoosingALanguage(t *testing.T) {
	srv := newServer(t)

	res := form(t, srv.URL, "/language", "", url.Values{"lang": {"es"}, "next": {"/ui/table?page=2"}})
	wantStatus(t, res, http.StatusSeeOther)
	if loc := res.Header.Get("Location"); loc != "/ui/table?page=2" {
		t.Errorf("came back to %q, want the page the picker was on", loc)
	}
	cookie := cookieFrom(t, res, "lang")
	if cookie != "lang=es" {
		t.Errorf("cookie = %q", cookie)
	}
	_, body := getLang(t, srv.URL, "/ui/table", cookie, "en")
	wantContains(t, body, `<html lang="es"`, `Página 1 de`)

	for _, next := range []string{"//evil.example", "https://evil.example", "/\\evil"} {
		res := form(t, srv.URL, "/language", "", url.Values{"lang": {"es"}, "next": {next}})
		if loc := res.Header.Get("Location"); loc != "/" {
			t.Errorf("next=%q redirected to %q, want /", next, loc)
		}
	}
	wantStatus(t, form(t, srv.URL, "/language", "", url.Values{"lang": {"tlh"}}), http.StatusBadRequest)
}

// A signed-in user's choice follows them to a browser with no cookie.
func TestSavedLanguageBeatsTheCookie(t *testing.T) {
	srv := newServer(t)
	session := signUp(t, srv.URL, "ada@example.com")
	wantStatus(t, form(t, srv.URL, "/language", session, url.Values{"lang": {"es"}, "next": {"/account"}}), http.StatusSeeOther)

	_, body := getLang(t, srv.URL, "/account", session+"; lang=en", "en")
	wantContains(t, body, `<html lang="es"`, `>Cerrar sesión</button>`)
}
