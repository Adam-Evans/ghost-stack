package web

import (
	"net/http"
	"strings"
)

// Every cookie goes through these, so they all get the same flags. Browsers
// drop Secure cookies, and any named __Host-, over plain http to anything but
// localhost: with InsecureCookies (BASE_URL is http://, as on a LAN dev
// server) both are left off so phones on the network can sign in.

func (s *server) cookieName(name string) string {
	if s.InsecureCookies {
		return strings.TrimPrefix(name, "__Host-")
	}
	return name
}

func (s *server) setCookie(w http.ResponseWriter, c *http.Cookie) {
	c.Name = s.cookieName(c.Name)
	c.Path = "/"
	c.HttpOnly = true
	c.Secure = !s.InsecureCookies
	c.SameSite = http.SameSiteLaxMode
	http.SetCookie(w, c)
}

func (s *server) readCookie(r *http.Request, name string) (*http.Cookie, error) {
	return r.Cookie(s.cookieName(name))
}

func (s *server) clearCookie(w http.ResponseWriter, name string) {
	s.setCookie(w, &http.Cookie{Name: name, MaxAge: -1})
}
