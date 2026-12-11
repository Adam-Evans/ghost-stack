package obs

import (
	"bytes"
	"context"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
)

func TestRequestIDIsSetEchoedAndLogged(t *testing.T) {
	var logs bytes.Buffer
	log := slog.New(LogHandler(slog.NewJSONHandler(&logs, nil)))
	h := Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		log.InfoContext(r.Context(), "hello")
	}))

	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
	id := rec.Header().Get("X-Request-ID")
	if len(id) != 16 || !strings.Contains(logs.String(), `"request_id":"`+id+`"`) {
		t.Fatalf("id %q, logs %s", id, logs.String())
	}

	logs.Reset()
	req := httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("X-Request-ID", "from-proxy.42")
	h.ServeHTTP(httptest.NewRecorder(), req)
	if !strings.Contains(logs.String(), `"request_id":"from-proxy.42"`) {
		t.Fatalf("proxy ID not reused: %s", logs.String())
	}

	logs.Reset()
	req = httptest.NewRequest(http.MethodGet, "/", nil)
	req.Header.Set("X-Request-ID", "bad\nid\"injected")
	h.ServeHTTP(httptest.NewRecorder(), req)
	if strings.Contains(logs.String(), "injected") {
		t.Fatalf("unsafe proxy ID was logged: %s", logs.String())
	}
}

// A fake Sentry ingest endpoint proves errors are sent, tagged with the request ID.
func TestErrorsReachSentryWithTheRequestID(t *testing.T) {
	var mu sync.Mutex
	var got []string
	sentrySrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		mu.Lock()
		got = append(got, string(b))
		mu.Unlock()
	}))
	defer sentrySrv.Close()
	t.Cleanup(func() { sentryOn = false })

	dsn := strings.Replace(sentrySrv.URL, "http://", "http://publickey@", 1) + "/1"
	_, stop, err := Setup(context.Background(), Config{Service: "app", Version: "v-test", Env: "test", SentryDSN: dsn}, func(string) string { return "" })
	if err != nil {
		t.Fatal(err)
	}
	var reqID string
	Middleware(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reqID = RequestID(r.Context())
		CaptureError(r.Context(), errors.New("disk on fire"))
	})).ServeHTTP(httptest.NewRecorder(), httptest.NewRequest(http.MethodGet, "/boom", nil))
	stop(context.Background())

	mu.Lock()
	defer mu.Unlock()
	all := strings.Join(got, "\n")
	for _, want := range []string{"disk on fire", reqID, "app@v-test", `"environment":"test"`} {
		if !strings.Contains(all, want) {
			t.Errorf("Sentry payload missing %q:\n%.600s", want, all)
		}
	}
}
