package api_test

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Adam-Evans/ghost-stack/internal/api"
	"github.com/Adam-Evans/ghost-stack/internal/api/oas"
	"github.com/Adam-Evans/ghost-stack/internal/db"

	// demo:start
	"github.com/Adam-Evans/ghost-stack/internal/events"
	"github.com/Adam-Evans/ghost-stack/internal/todo"
	// demo:end
)

type env struct {
	srv    *httptest.Server
	client *oas.Client
	deps   api.Deps
}

func newEnv(t *testing.T) env {
	t.Helper()
	conn, err := db.Open(context.Background(), filepath.Join(t.TempDir(), "api.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { conn.Close() })
	deps := api.Deps{Version: "v-test", Log: slog.New(slog.NewTextHandler(io.Discard, nil)), Health: conn.PingContext}
	// demo:start
	deps.Todos = todo.NewService(conn, events.NewBroker())
	// demo:end
	h, err := api.New(deps)
	if err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	mux.Handle("/api/", h)
	srv := httptest.NewServer(mux)
	t.Cleanup(srv.Close)
	client, err := oas.NewClient(srv.URL + "/api/v1")
	if err != nil {
		t.Fatal(err)
	}
	return env{srv, client, deps}
}

func TestStatusThroughGeneratedClient(t *testing.T) {
	e := newEnv(t)
	res, err := e.client.GetStatus(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	st, ok := res.(*oas.Status)
	if !ok || st.Status != oas.StatusStatusOk || st.Version != "v-test" {
		t.Fatalf("status = %+v", st)
	}
}

func TestStatusIs503WhenTheDatabaseIsDown(t *testing.T) {
	e := newEnv(t)
	e.deps.Health = func(context.Context) error { return io.ErrUnexpectedEOF }
	h, _ := api.New(e.deps)
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/api/v1/status", nil))
	if rec.Code != http.StatusServiceUnavailable || !strings.Contains(rec.Body.String(), "isn't answering") {
		t.Fatalf("got %d %s", rec.Code, rec.Body)
	}
}

func TestSpecIsServed(t *testing.T) {
	e := newEnv(t)
	for _, p := range []string{"/api/v1/openapi.json", "/api/v1/openapi.yaml"} {
		res, err := http.Get(e.srv.URL + p)
		if err != nil {
			t.Fatal(err)
		}
		b, _ := io.ReadAll(res.Body)
		res.Body.Close()
		if res.StatusCode != http.StatusOK || !strings.Contains(string(b), "getStatus") {
			t.Fatalf("%s: %d %.80s", p, res.StatusCode, b)
		}
	}
}

func TestUnknownPathIsJSON404(t *testing.T) {
	e := newEnv(t)
	res, err := http.Get(e.srv.URL + "/api/v1/nope")
	if err != nil {
		t.Fatal(err)
	}
	b, _ := io.ReadAll(res.Body)
	res.Body.Close()
	if res.StatusCode != http.StatusNotFound || !strings.Contains(string(b), `"message"`) {
		t.Fatalf("got %d %s", res.StatusCode, b)
	}
}
