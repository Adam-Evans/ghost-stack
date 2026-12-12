package web_test

import (
	"bufio"
	"compress/gzip"
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"net/url"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
	"time"

	"github.com/Adam-Evans/ghost-stack/assets"
	"github.com/Adam-Evans/ghost-stack/internal/auth"
	"github.com/Adam-Evans/ghost-stack/internal/db"
	"github.com/Adam-Evans/ghost-stack/internal/jobs"
	"github.com/Adam-Evans/ghost-stack/internal/web"

	// demo:start
	"github.com/Adam-Evans/ghost-stack/internal/events"
	"github.com/Adam-Evans/ghost-stack/internal/ops"
	"github.com/Adam-Evans/ghost-stack/internal/todo"
	"github.com/Adam-Evans/ghost-stack/internal/traffic"
	"github.com/Adam-Evans/ghost-stack/internal/view"
	// demo:end
)

func newServer(t *testing.T, opts ...func(*web.Deps)) *httptest.Server {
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
	queue := jobs.New(conn, jobs.Options{Poll: 10 * time.Millisecond})
	authSvc, err := auth.NewService(conn, auth.Config{BaseURL: "http://localhost", Mailer: testOutbox, Jobs: queue})
	if err != nil {
		t.Fatal(err)
	}
	// The real worker loop, stopped before the database closes (cleanups run last-in, first-out).
	ctx, stop := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { queue.Run(ctx); close(done) }()
	t.Cleanup(func() { stop(); <-done })
	deps := web.Deps{
		Assets: a,
		Log:    slog.New(slog.NewTextHandler(io.Discard, nil)),
		Health: conn.PingContext,
		Auth:   authSvc,
	}
	// demo:start
	broker := events.NewBroker()
	sim := traffic.NewSimulator(1, broker)
	sim.Step(time.Unix(0, 0))
	deps.Todos = todo.NewService(conn, broker)
	deps.Traffic = sim
	deps.Ops = ops.New(1, broker, time.Unix(1_800_000_000, 0))
	deps.About = view.About{GoVersion: "go-test", SQLiteVersion: "test", DBPath: "test.db"}
	// demo:end
	for _, o := range opts {
		o(&deps)
	}
	srv := httptest.NewServer(web.New(deps))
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

func TestHomeRendersWithStrictCSP(t *testing.T) {
	srv := newServer(t)
	res, body := get(t, srv, "/")
	wantStatus(t, res, http.StatusOK)
	wantContains(t, body, "<!doctype html>", "/assets/vendor/htmx.min.js?v=")
	if csp := res.Header.Get("Content-Security-Policy"); !strings.Contains(csp, "script-src 'self'") {
		t.Fatalf("CSP = %q", csp)
	}
	if res.Header.Get("Server-Timing") == "" {
		t.Fatal("no Server-Timing header")
	}
}

func TestHealthz(t *testing.T) {
	srv := newServer(t)
	res, body := get(t, srv, "/healthz")
	wantStatus(t, res, http.StatusOK)
	wantContains(t, body, "ok")
}

func TestCrossOriginPostIsRejected(t *testing.T) {
	srv := newServer(t)
	req, _ := http.NewRequest(http.MethodPost, srv.URL+"/", strings.NewReader("x=1"))
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	req.Header.Set("Sec-Fetch-Site", "cross-site")
	res, _ := do(t, req)
	wantStatus(t, res, http.StatusForbidden)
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

func TestGzipWhenAccepted(t *testing.T) {
	srv := newServer(t)
	req, _ := http.NewRequest(http.MethodGet, srv.URL+"/", nil)
	req.Header.Set("Accept-Encoding", "gzip")
	// A transport that doesn't transparently decompress, so we see the wire format.
	res, err := (&http.Client{Transport: &http.Transport{DisableCompression: true}}).Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	if res.Header.Get("Content-Encoding") != "gzip" {
		t.Fatalf("Content-Encoding = %q", res.Header.Get("Content-Encoding"))
	}
	zr, err := gzip.NewReader(res.Body)
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(zr)
	wantContains(t, string(b), "<!doctype html>")
}

// htmx must not be deferred: deferred, it starts on a timer that can run
// before the deferred SSE extension registers, and live updates never
// connect. Parser-blocking, it waits for DOMContentLoaded, after the
// extensions.
func TestHTMXStartsAfterItsExtensions(t *testing.T) {
	srv := newServer(t)
	_, body := get(t, srv, "/")
	tag := regexp.MustCompile(`<script[^>]*vendor/htmx\.min\.js[^>]*>`).FindString(body)
	if tag == "" {
		t.Fatal("no htmx script tag")
	}
	if strings.Contains(tag, "defer") || strings.Contains(tag, "async") {
		t.Fatalf("htmx is loaded with defer or async: %s", tag)
	}
	if strings.Index(body, tag) > strings.Index(body, "vendor/hx-sse.min.js") {
		t.Fatal("htmx must come before its extensions")
	}
}
