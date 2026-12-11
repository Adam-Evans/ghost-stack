package web_test

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"
)

func TestTrafficPageShowsBothPatterns(t *testing.T) {
	srv := newServer(t)
	res, body := get(t, srv, "/traffic")
	wantStatus(t, res, http.StatusOK)
	wantContains(t, body, `hx-sse:connect="/traffic/stream"`, `hx-trigger="every 2s"`, `hx-ptag="`, `id="traffic-metrics"`, "<svg")
}

func TestFeedPollSkipsWhenUnchanged(t *testing.T) {
	srv := newServer(t)
	poll := func(ptag string) (*http.Response, string) {
		req, _ := http.NewRequest(http.MethodGet, srv.URL+"/traffic/feed", nil)
		req.Header.Set("HX-Request", "true")
		req.Header.Set("HX-Request-Type", "partial")
		if ptag != "" {
			req.Header.Set("HX-PTag", ptag)
		}
		return do(t, req)
	}

	res, body := poll("")
	wantStatus(t, res, http.StatusOK)
	tag := res.Header.Get("HX-PTag")
	if tag == "" || strings.Contains(body, "<!doctype") {
		t.Fatalf("first poll: tag %q, body %q", tag, body)
	}

	res, body = poll(tag)
	wantStatus(t, res, http.StatusNotModified)
	if body != "" {
		t.Fatalf("304 had a body: %q", body)
	}

	res, _ = poll(`"stale"`)
	wantStatus(t, res, http.StatusOK)
}

func TestTrafficStreamSendsMetrics(t *testing.T) {
	srv := newServer(t)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL+"/traffic/stream", nil)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	select {
	case ev := <-sseEvents(res.Body):
		wantContains(t, ev, `<hx-partial hx-target="#traffic-metrics"`, "Requests/s")
	case <-ctx.Done():
		t.Fatal("no snapshot on connect")
	}
}
