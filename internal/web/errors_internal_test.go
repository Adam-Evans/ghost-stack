package web

import (
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Adam-Evans/ghost-stack/internal/obs"
)

func TestPanicsAndFailuresGetTheErrorPageWithTheRequestID(t *testing.T) {
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	s := &server{Deps: Deps{Log: log}}
	for name, h := range map[string]http.HandlerFunc{
		"panic": func(http.ResponseWriter, *http.Request) { panic("nil map") },
		"fail":  func(w http.ResponseWriter, r *http.Request) { s.fail(w, r, io.ErrUnexpectedEOF) },
	} {
		srv := httptest.NewServer(obs.Middleware(s.styleErrors(recoverPanics(log, h))))
		res, err := http.Get(srv.URL + "/boom")
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(res.Body)
		res.Body.Close()
		srv.Close()
		id := res.Header.Get("X-Request-Id")
		if res.StatusCode != 500 || id == "" || !strings.Contains(string(body), "Reference: <code>"+id+"</code>") {
			t.Errorf("%s: status %d, id %q, body has reference: %v", name, res.StatusCode, id, strings.Contains(string(body), id))
		}
		if strings.Contains(string(body), "Something went wrong.\n") {
			t.Errorf("%s: plain-text body leaked", name)
		}
	}
}
