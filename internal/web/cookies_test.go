package web_test

import (
	"net/http"
	"net/url"
	"testing"

	"github.com/Adam-Evans/ghost-stack/internal/web"
)

// By default every cookie is Secure, and the session and flash are __Host-.
// On a plain-http dev server (InsecureCookies) a phone on the LAN would drop
// both, so they're left off there and signing in still works.
func TestCookieSecurityFollowsTheServer(t *testing.T) {
	for _, tc := range []struct {
		name     string
		insecure bool
		session  string
		flash    string
		secure   bool
	}{
		{"production", false, "__Host-session", "__Host-flash", true},
		{"plain-http dev", true, "session", "flash", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := newServer(t, func(d *web.Deps) { d.InsecureCookies = tc.insecure })
			res := form(t, srv.URL, "/signup", "", url.Values{"email": {"ada@example.com"}, "password": {pw}})
			wantStatus(t, res, http.StatusSeeOther)
			lang := form(t, srv.URL, "/language", "", url.Values{"lang": {"es"}, "next": {"/"}})
			got := map[string]*http.Cookie{}
			for _, c := range append(res.Cookies(), lang.Cookies()...) {
				got[c.Name] = c
			}
			for _, name := range []string{tc.session, tc.flash, "lang"} {
				c, ok := got[name]
				if !ok {
					t.Fatalf("no %s cookie; got %v", name, res.Header["Set-Cookie"])
				}
				if c.Secure != tc.secure || !c.HttpOnly || c.Path != "/" || c.SameSite != http.SameSiteLaxMode {
					t.Errorf("%s: Secure=%v HttpOnly=%v Path=%q SameSite=%v", name, c.Secure, c.HttpOnly, c.Path, c.SameSite)
				}
			}
			res, body := getWith(t, srv.URL, "/account", tc.session+"="+got[tc.session].Value, false)
			wantStatus(t, res, http.StatusOK)
			wantContains(t, body, "ada@example.com")
		})
	}
}
