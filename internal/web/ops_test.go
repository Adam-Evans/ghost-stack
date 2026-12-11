package web_test

import (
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
	"github.com/Adam-Evans/ghost-stack/internal/ops"
	"github.com/Adam-Evans/ghost-stack/internal/web"
)

func TestOpsConsoleRendersEveryRegion(t *testing.T) {
	srv := newServer(t)
	res, body := get(t, srv, "/ops")
	wantStatus(t, res, http.StatusOK)
	wantContains(t, body, `hx-sse:connect="/ops/stream"`, `id="ops-kpis"`, `id="ops-task-rows"`,
		`hx-trigger="tasks from:#ops-live"`, `id="ops-services"`, `id="ops-team"`, `id="ops-activity"`, `id="ops-load"`, `id="ops-speed"`)
}

func TestOpsFilterReturnsRowsAndCounts(t *testing.T) {
	srv := newServer(t)
	req, _ := http.NewRequest(http.MethodGet, srv.URL+"/ops/tasks?status=running&q=&p=0", nil)
	req.Header.Set("HX-Request", "true")
	req.Header.Set("HX-Request-Type", "partial")
	res, body := do(t, req)
	wantStatus(t, res, http.StatusOK)
	wantContains(t, body, "<tr", `<hx-partial hx-target="#ops-counts"`)
	if strings.Contains(body, ">Queued</span>") {
		t.Fatal("running filter returned queued rows")
	}

	res, body = get(t, srv, "/ops?q=zzz-nothing")
	wantStatus(t, res, http.StatusOK)
	wantContains(t, body, "No tasks match.")
}

func TestOpsActionsInBothModes(t *testing.T) {
	srv := newServer(t)
	_, body := get(t, srv, "/ops")
	id := between(body, `id="task-`, `"`)
	if id == "" {
		t.Fatal("no task rows")
	}

	res, _ := post(t, srv, "/ops/tasks/"+id+"/complete", nil, false)
	wantStatus(t, res, http.StatusSeeOther)

	res, body = post(t, srv, "/ops/tasks/"+id+"/escalate", url.Values{"status": {"done"}}, true)
	wantStatus(t, res, http.StatusOK)
	wantContains(t, body, `id="task-`+id+`"`, ">Done</span>")

	res, _ = post(t, srv, "/ops/tasks/1/explode", nil, true)
	wantStatus(t, res, http.StatusNotFound)
}

func TestOpsStreamPushesRegionsAndSignalsTasks(t *testing.T) {
	srv := newServer(t)
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	req, _ := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL+"/ops/stream", nil)
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer res.Body.Close()
	b := make([]byte, 64<<10)
	var got strings.Builder
	for !strings.Contains(got.String(), "event: tasks") {
		n, err := res.Body.Read(b)
		if err != nil {
			t.Fatalf("stream ended before the tasks signal: %v\n%s", err, got.String())
		}
		got.Write(b[:n])
	}
	wantContains(t, got.String(), `hx-target="#ops-kpis"`, `hx-target="#ops-services"`, `hx-target="#ops-load"`)
}

func TestOpsSpeedMeasuresThePage(t *testing.T) {
	srv := newServer(t)
	req, _ := http.NewRequest(http.MethodGet, srv.URL+"/ops/speed", nil)
	req.Header.Set("HX-Request", "true")
	res, body := do(t, req)
	wantStatus(t, res, http.StatusOK)
	wantContains(t, body, "Full page render", "gzipped", "0 KB")
}

func between(s, start, end string) string {
	_, after, ok := strings.Cut(s, start)
	if !ok {
		return ""
	}
	v, _, _ := strings.Cut(after, end)
	return v
}

// Benchmarks: go test -bench Ops -benchmem ./internal/web
func benchHandler(b *testing.B) http.Handler {
	b.Helper()
	conn, err := db.Open(context.Background(), filepath.Join(b.TempDir(), "bench.db"))
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(func() { conn.Close() })
	a, _ := assets.New(false)
	return web.New(web.Deps{
		Assets: a,
		Log:    slog.New(slog.NewTextHandler(io.Discard, nil)),
		Health: conn.PingContext,
		Ops:    ops.New(1, events.NewBroker(), time.Now()),
	})
}

func benchGet(b *testing.B, path string, htmx bool) {
	h := benchHandler(b)
	b.ReportAllocs()
	b.RunParallel(func(pb *testing.PB) {
		for pb.Next() {
			req := httptest.NewRequest(http.MethodGet, path, nil)
			req.Header.Set("Accept-Encoding", "gzip")
			if htmx {
				req.Header.Set("HX-Request", "true")
				req.Header.Set("HX-Request-Type", "partial")
			}
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, req)
			if rec.Code != http.StatusOK {
				b.Fatalf("status %d", rec.Code)
			}
		}
	})
}

func BenchmarkOpsFullPage(b *testing.B)   { benchGet(b, "/ops", false) }
func BenchmarkOpsTaskFilter(b *testing.B) { benchGet(b, "/ops/tasks?status=running", true) }
func BenchmarkOpsTaskSearch(b *testing.B) { benchGet(b, "/ops/tasks?q=gateway", true) }
