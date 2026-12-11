package web_test

import (
	"bufio"
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Adam-Evans/ghost-stack/assets"
	"github.com/Adam-Evans/ghost-stack/internal/db"
	"github.com/Adam-Evans/ghost-stack/internal/events"
	"github.com/Adam-Evans/ghost-stack/internal/web"
)

func newServer(t *testing.T) *httptest.Server {
	t.Helper()
	conn, err := db.Open(context.Background(), filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	a, err := assets.New(false)
	if err != nil {
		t.Fatal(err)
	}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	srv := httptest.NewServer(web.New(web.Deps{DB: conn, Events: events.NewBroker(), Assets: a, Log: log}))
	t.Cleanup(srv.Close)
	return srv
}

// noRedirect lets tests see the 303 itself.
var noRedirect = &http.Client{CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}

func post(t *testing.T, srv *httptest.Server, path string, form url.Values, htmx bool) (*http.Response, string) {
	t.Helper()
	req, _ := http.NewRequest(http.MethodPost, srv.URL+path, strings.NewReader(form.Encode()))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Sec-Fetch-Site", "same-origin")
	if htmx {
		req.Header.Set("HX-Request", "true")
		req.Header.Set("HX-Request-Type", "partial")
	}
	return do(t, req)
}

func get(t *testing.T, srv *httptest.Server, path string) (*http.Response, string) {
	t.Helper()
	req, _ := http.NewRequest(http.MethodGet, srv.URL+path, nil)
	return do(t, req)
}

func do(t *testing.T, req *http.Request) (*http.Response, string) {
	t.Helper()
	res, err := noRedirect.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b, _ := io.ReadAll(res.Body)
	return res, string(b)
}

func wantStatus(t *testing.T, res *http.Response, want int) {
	t.Helper()
	if res.StatusCode != want {
		t.Fatalf("status = %d, want %d", res.StatusCode, want)
	}
}

func wantContains(t *testing.T, body string, subs ...string) {
	t.Helper()
	for _, s := range subs {
		if !strings.Contains(body, s) {
			t.Fatalf("body missing %q\n%s", s, body)
		}
	}
}

func TestHomeRendersFullPageWithStrictCSP(t *testing.T) {
	srv := newServer(t)
	res, body := get(t, srv, "/")
	wantStatus(t, res, http.StatusOK)
	wantContains(t, body, "<!doctype html>", "GHOST", `hx-sse:connect="/todos/stream"`, "/assets/vendor/htmx.min.js?v=")
	if csp := res.Header.Get("Content-Security-Policy"); !strings.Contains(csp, "script-src 'self'") {
		t.Fatalf("CSP = %q", csp)
	}
}

func TestCreateWithoutJavaScriptRedirectsHome(t *testing.T) {
	srv := newServer(t)
	res, _ := post(t, srv, "/todos", url.Values{"title": {"buy milk"}}, false)
	wantStatus(t, res, http.StatusSeeOther)
	if loc := res.Header.Get("Location"); loc != "/" {
		t.Fatalf("Location = %q", loc)
	}
	_, body := get(t, srv, "/")
	wantContains(t, body, "buy milk", "1 open")
}

func TestCreateWithHTMXReturnsFreshFormAndPartials(t *testing.T) {
	srv := newServer(t)
	res, body := post(t, srv, "/todos", url.Values{"title": {"buy milk"}}, true)
	wantStatus(t, res, http.StatusOK)
	wantContains(t, body, `id="add-form"`, `<hx-partial hx-target="#todo-list"`, "buy milk", `<hx-partial hx-target="#open-count"`)
	if strings.Contains(strings.ToLower(body), "<!doctype") {
		t.Fatal("htmx request got a full page")
	}
}

func TestInvalidTitleIs422InBothModes(t *testing.T) {
	srv := newServer(t)

	res, body := post(t, srv, "/todos", url.Values{"title": {"   "}}, true)
	wantStatus(t, res, http.StatusUnprocessableEntity)
	wantContains(t, body, `id="add-form"`, "Give it a name first.")
	if strings.Contains(strings.ToLower(body), "<!doctype") {
		t.Fatal("htmx 422 should be the form fragment")
	}

	res, body = post(t, srv, "/todos", url.Values{"title": {strings.Repeat("x", 201)}}, false)
	wantStatus(t, res, http.StatusUnprocessableEntity)
	wantContains(t, body, "<!doctype html>", "Keep it under 200 characters.")
}

func TestToggleAndDelete(t *testing.T) {
	srv := newServer(t)
	post(t, srv, "/todos", url.Values{"title": {"one"}}, false)

	res, body := post(t, srv, "/todos/1/toggle", nil, true)
	wantStatus(t, res, http.StatusOK)
	wantContains(t, body, `aria-pressed="true"`, "0 open")

	res, _ = post(t, srv, "/todos/99/toggle", nil, true)
	wantStatus(t, res, http.StatusNotFound)

	res, body = post(t, srv, "/todos/1/delete", nil, true)
	wantStatus(t, res, http.StatusOK)
	wantContains(t, body, "Nothing to do.")
}

func TestCrossOriginPostIsRejected(t *testing.T) {
	srv := newServer(t)
	req, _ := http.NewRequest(http.MethodPost, srv.URL+"/todos", strings.NewReader("title=pwned"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Sec-Fetch-Site", "cross-site")
	res, _ := do(t, req)
	wantStatus(t, res, http.StatusForbidden)
}

func TestStreamPushesChangesFromOtherClients(t *testing.T) {
	srv := newServer(t)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL+"/todos/stream", nil)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if ct := res.Header.Get("Content-Type"); ct != "text/event-stream" {
		t.Fatalf("Content-Type = %q", ct)
	}
	events := sseEvents(res.Body)

	first := <-events // sync-on-connect snapshot
	wantContains(t, first, "Nothing to do.")

	post(t, srv, "/todos", url.Values{"title": {"from another tab"}}, false)

	select {
	case ev := <-events:
		wantContains(t, ev, `<hx-partial hx-target="#todo-list"`, "from another tab")
	case <-ctx.Done():
		t.Fatal("no event after another client's change")
	}
}

// sseEvents yields the joined data lines of each event.
func sseEvents(r io.Reader) <-chan string {
	out := make(chan string)
	go func() {
		defer close(out)
		sc := bufio.NewScanner(r)
		sc.Buffer(make([]byte, 0, 64*1024), 1<<20)
		var data []string
		for sc.Scan() {
			line := sc.Text()
			switch {
			case strings.HasPrefix(line, "data: "):
				data = append(data, strings.TrimPrefix(line, "data: "))
			case line == "" && len(data) > 0:
				out <- strings.Join(data, "\n")
				data = nil
			}
		}
	}()
	return out
}

func TestAssetsAreVersionedAndNotListed(t *testing.T) {
	srv := newServer(t)
	a, _ := assets.New(false)

	res, _ := get(t, srv, a.URL("vendor/htmx.min.js"))
	wantStatus(t, res, http.StatusOK)
	if cc := res.Header.Get("Cache-Control"); !strings.Contains(cc, "immutable") {
		t.Fatalf("Cache-Control = %q", cc)
	}

	res, _ = get(t, srv, "/assets/vendor/")
	wantStatus(t, res, http.StatusNotFound)
}
