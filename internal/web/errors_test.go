package web_test

import (
	"net/http"
	"net/url"
	"strings"
	"testing"
)

// cookieFrom returns "name=value" for a cookie the response set.
func cookieFrom(t *testing.T, res *http.Response, name string) string {
	t.Helper()
	for _, c := range res.Cookies() {
		if c.Name == name && c.Value != "" {
			return c.Name + "=" + c.Value
		}
	}
	t.Fatalf("no %s cookie in %v", name, res.Header["Set-Cookie"])
	return ""
}

func TestUnknownPathsGetTheStyledNotFoundPage(t *testing.T) {
	srv := newServer(t)
	res, body := get(t, srv, "/no/such/page")
	wantStatus(t, res, http.StatusNotFound)
	if ct := res.Header.Get("Content-Type"); !strings.HasPrefix(ct, "text/html") {
		t.Fatalf("Content-Type = %q", ct)
	}
	wantContains(t, body, "<title>Page not found</title>", "Go home", `id="flash"`)
	if strings.Contains(body, "404 page not found") {
		t.Fatal("the mux's plain-text body leaked through")
	}
}

func TestWrongMethodKeepsItsAllowHeader(t *testing.T) {
	srv := newServer(t)
	req, _ := http.NewRequest(http.MethodPut, srv.URL+"/signup", nil)
	res, body := do(t, req)
	wantStatus(t, res, http.StatusMethodNotAllowed)
	if allow := res.Header.Get("Allow"); !strings.Contains(allow, "POST") {
		t.Fatalf("Allow = %q", allow)
	}
	wantContains(t, body, "available here")
}

func TestHTMXErrorsGoToTheFlashRegion(t *testing.T) {
	srv := newServer(t)
	res, body := getWith(t, srv.URL, "/no/such/fragment", "", true)
	wantStatus(t, res, http.StatusNotFound)
	if res.Header.Get("HX-Retarget") != "#flash" || res.Header.Get("HX-Reswap") != "innerHTML" {
		t.Fatalf("retarget headers = %q %q", res.Header.Get("HX-Retarget"), res.Header.Get("HX-Reswap"))
	}
	if strings.Contains(body, "<html") || !strings.Contains(body, `role="alert"`) {
		t.Fatalf("htmx got %q, want just the alert fragment", body)
	}
}

// The JSON API's own 404 body is tested in internal/api; here, nothing under
// /api/ or /assets/ may be turned into an HTML page.
func TestAPIAndAssetsAreNeverRestyled(t *testing.T) {
	srv := newServer(t)
	for _, path := range []string{"/api/v1/nope", "/assets/nope.css"} {
		res, _ := get(t, srv, path)
		wantStatus(t, res, http.StatusNotFound)
		if strings.HasPrefix(res.Header.Get("Content-Type"), "text/html") {
			t.Errorf("%s got an HTML error page", path)
		}
	}
}

func TestFlashShowsOnceAfterARedirect(t *testing.T) {
	srv := newServer(t)
	cookie := signUp(t, srv.URL, "flash@example.com")
	res := form(t, srv.URL, "/account/password", cookie, url.Values{"password": {"a brand new long password"}})
	wantStatus(t, res, http.StatusSeeOther)
	flash := cookieFrom(t, res, "__Host-flash")

	res, body := getWith(t, srv.URL, "/account", cookie+"; "+flash, false)
	wantContains(t, body, "Password saved.")
	cleared := false
	for _, c := range res.Cookies() {
		cleared = cleared || (c.Name == "__Host-flash" && c.MaxAge < 0)
	}
	if !cleared {
		t.Fatal("showing the flash didn't clear it")
	}
	_, body = getWith(t, srv.URL, "/account", cookie, false)
	if strings.Contains(body, "Password saved.") {
		t.Fatal("flash shown twice")
	}
}

func TestFlashWaitsForAFullPage(t *testing.T) {
	srv := newServer(t)
	cookie := signUp(t, srv.URL, "frag@example.com")
	res := form(t, srv.URL, "/account/password", cookie, url.Values{"password": {"a brand new long password"}})
	flash := cookieFrom(t, res, "__Host-flash")
	res, _ = getWith(t, srv.URL, "/todos", cookie+"; "+flash, true) // an htmx fragment request
	for _, c := range res.Cookies() {
		if c.Name == "__Host-flash" {
			t.Fatal("a fragment consumed the flash it can't show")
		}
	}
}
