package web_test

import (
	"context"
	"net/http"
	"net/url"
	"strings"
	"testing"
	"time"
)

func TestTodosPageRendersWithLiveStream(t *testing.T) {
	srv := newServer(t)
	res, body := get(t, srv, "/todos")
	wantStatus(t, res, http.StatusOK)
	wantContains(t, body, "<!doctype html>", "GHOST", `hx-sse:connect="/todos/stream"`, "/assets/vendor/htmx.min.js?v=")
	if csp := res.Header.Get("Content-Security-Policy"); !strings.Contains(csp, "script-src 'self'") {
		t.Fatalf("CSP = %q", csp)
	}
}

func TestCreateWithoutJavaScriptRedirectsToTodos(t *testing.T) {
	srv := newServer(t)
	res, _ := post(t, srv, "/todos", url.Values{"title": {"buy milk"}}, false)
	wantStatus(t, res, http.StatusSeeOther)
	if loc := res.Header.Get("Location"); loc != "/todos" {
		t.Fatalf("Location = %q", loc)
	}
	_, body := get(t, srv, "/todos")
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

func TestStreamsAreNotGzipped(t *testing.T) {
	srv := newServer(t)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL+"/todos/stream", nil)
	req.Header.Set("Accept-Encoding", "gzip")
	res, err := (&http.Client{Transport: &http.Transport{DisableCompression: true}}).Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if enc := res.Header.Get("Content-Encoding"); enc != "" {
		t.Fatalf("Content-Encoding = %q; streams must stay uncompressed", enc)
	}
}
