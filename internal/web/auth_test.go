package web_test

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"testing"
	"time"
)

const pw = "correct horse battery staple"

// outbox records sign-in emails for every test server.
type outbox struct {
	mu   sync.Mutex
	last string
}

func (o *outbox) Send(_ context.Context, to, subject, body string) error {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.last = body
	return nil
}

func (o *outbox) token() string {
	o.mu.Lock()
	defer o.mu.Unlock()
	_, after, _ := strings.Cut(o.last, "token=")
	tok, _, _ := strings.Cut(after, "\n")
	return tok
}

func (o *outbox) reset() {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.last = ""
}

func (o *outbox) wait(t *testing.T) string {
	t.Helper()
	for range 200 {
		if tok := o.token(); tok != "" {
			return tok
		}
		time.Sleep(10 * time.Millisecond)
	}
	t.Fatal("no sign-in email within 2 s")
	return ""
}

var testOutbox = &outbox{}

// form posts without htmx, carrying cookie if set, and doesn't follow redirects.
func form(t *testing.T, base, path, cookie string, v url.Values) *http.Response {
	t.Helper()
	req, _ := http.NewRequest(http.MethodPost, base+path, strings.NewReader(v.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	if cookie != "" {
		req.Header.Set("Cookie", cookie)
	}
	res, _ := do(t, req)
	return res
}

func getWith(t *testing.T, base, path, cookie string, htmx bool) (*http.Response, string) {
	t.Helper()
	req, _ := http.NewRequest(http.MethodGet, base+path, nil)
	if cookie != "" {
		req.Header.Set("Cookie", cookie)
	}
	if htmx {
		req.Header.Set("HX-Request", "true")
	}
	return do(t, req)
}

// sessionFrom returns "name=value" for the session cookie a response set.
func sessionFrom(t *testing.T, res *http.Response) string {
	t.Helper()
	for _, c := range res.Cookies() {
		if c.Name == "__Host-session" && c.Value != "" {
			if !c.HttpOnly || !c.Secure || c.SameSite != http.SameSiteLaxMode || c.Path != "/" {
				t.Fatalf("session cookie flags: %+v", c)
			}
			return c.Name + "=" + c.Value
		}
	}
	t.Fatalf("no session cookie in %v", res.Header["Set-Cookie"])
	return ""
}

func signUp(t *testing.T, base, email string) string {
	t.Helper()
	res := form(t, base, "/signup", "", url.Values{"email": {email}, "password": {pw}})
	wantStatus(t, res, http.StatusSeeOther)
	if loc := res.Header.Get("Location"); loc != "/account" {
		t.Fatalf("signup redirect = %q", loc)
	}
	return sessionFrom(t, res)
}

func TestSignUpThenAccountNeedsTheSession(t *testing.T) {
	srv := newServer(t)
	res := form(t, srv.URL, "/signup", "", url.Values{"email": {"ada@example.com"}, "password": {pw}})
	cookie := sessionFrom(t, res)
	flash := cookieFrom(t, res, "__Host-flash")

	res, body := getWith(t, srv.URL, "/account", cookie+"; "+flash, false)
	wantStatus(t, res, http.StatusOK)
	wantContains(t, body, "ada@example.com", "Your account is ready", "Sign out")
	if cc := res.Header.Get("Cache-Control"); !strings.Contains(cc, "no-store") {
		t.Fatalf("account page Cache-Control = %q", cc)
	}

	res, _ = getWith(t, srv.URL, "/account", "", false)
	wantStatus(t, res, http.StatusSeeOther)
	if loc := res.Header.Get("Location"); loc != "/login?next=%2Faccount" {
		t.Fatalf("redirect = %q", loc)
	}
	res, _ = getWith(t, srv.URL, "/account", "", true)
	if res.Header.Get("HX-Redirect") == "" {
		t.Fatal("htmx request wasn't told to redirect")
	}
}

func TestPasswordLoginAndSafeNext(t *testing.T) {
	srv := newServer(t)
	signUp(t, srv.URL, "ada@example.com")

	res := form(t, srv.URL, "/login", "", url.Values{"email": {"ada@example.com"}, "password": {"wrong password entirely"}})
	wantStatus(t, res, http.StatusUnprocessableEntity)

	for next, want := range map[string]string{"/account": "/account", "//evil.example": "/", "https://evil.example": "/", "/\\evil": "/"} {
		res := form(t, srv.URL, "/login", "", url.Values{"email": {"ada@example.com"}, "password": {pw}, "next": {next}})
		wantStatus(t, res, http.StatusSeeOther)
		if loc := res.Header.Get("Location"); loc != want {
			t.Errorf("next=%q redirected to %q, want %q", next, loc, want)
		}
	}
}

func TestLogoutEndsTheSessionServerSide(t *testing.T) {
	srv := newServer(t)
	cookie := signUp(t, srv.URL, "ada@example.com")
	res := form(t, srv.URL, "/logout", cookie, nil)
	wantStatus(t, res, http.StatusSeeOther)
	res, _ = getWith(t, srv.URL, "/account", cookie, false) // the old cookie, replayed
	wantStatus(t, res, http.StatusSeeOther)
}

func TestLoginIsRateLimited(t *testing.T) {
	srv := newServer(t)
	signUp(t, srv.URL, "ada@example.com")
	var res *http.Response
	for range 11 {
		res = form(t, srv.URL, "/login", "", url.Values{"email": {"ada@example.com"}, "password": {"wrong password entirely"}})
	}
	wantStatus(t, res, http.StatusTooManyRequests)
}

func TestEmailLinkNeedsAClickNotJustAVisit(t *testing.T) {
	srv := newServer(t)
	signUp(t, srv.URL, "link@example.com")

	testOutbox.reset()
	res := form(t, srv.URL, "/login/link", "", url.Values{"email": {"link@example.com"}})
	wantStatus(t, res, http.StatusSeeOther)
	token := testOutbox.wait(t) // sent by the background worker, not the request

	// A mail scanner opening the link must not spend it.
	res, body := getWith(t, srv.URL, "/login/link?token="+token, "", false)
	wantStatus(t, res, http.StatusOK)
	wantContains(t, body, "Finish signing in")

	res = form(t, srv.URL, "/login/link/use", "", url.Values{"token": {token}})
	wantStatus(t, res, http.StatusSeeOther)
	sessionFrom(t, res)

	res = form(t, srv.URL, "/login/link/use", "", url.Values{"token": {token}})
	wantStatus(t, res, http.StatusBadRequest)
}

func TestPasskeyLoginBeginsWithoutAnEmail(t *testing.T) {
	srv := newServer(t)
	req, _ := http.NewRequest(http.MethodPost, srv.URL+"/auth/passkeys/login/begin", nil)
	res, body := do(t, req)
	wantStatus(t, res, http.StatusOK)
	wantContains(t, body, `"flow":"`, `"publicKey":`, `"challenge":"`, `"rpId":"localhost"`)
}

func TestLoginPageWorksWithoutJavaScript(t *testing.T) {
	srv := newServer(t)
	res, body := get(t, srv, "/login")
	wantStatus(t, res, http.StatusOK)
	// Passkey controls start hidden; the password and link forms are plain HTML.
	wantContains(t, body, `data-passkey hidden`, `action="/login"`, `action="/login/link"`)
}
