package web_test

import (
	"net/http"
	"net/url"
	"strings"
	"testing"

	"github.com/Adam-Evans/ghost-stack/internal/arch"
)

func TestWelcomeShowsBuildFactsAndLinks(t *testing.T) {
	srv := newServer(t)
	post(t, srv, "/todos", url.Values{"title": {"one"}}, false)
	res, body := get(t, srv, "/")
	wantStatus(t, res, http.StatusOK)
	wantContains(t, body, "<!doctype html>", "go-test", "test.db", `href="/todos"`, `href="/architecture"`, ">1</dd>")
}

func TestPingIsAFragmentForHTMXAndAPageWithout(t *testing.T) {
	srv := newServer(t)

	req, _ := http.NewRequest(http.MethodGet, srv.URL+"/welcome/ping", nil)
	req.Header.Set("HX-Request", "true")
	res, body := do(t, req)
	wantStatus(t, res, http.StatusOK)
	wantContains(t, body, "Go rendered this at")
	if strings.Contains(body, "<!doctype") {
		t.Fatal("htmx ping got a full page")
	}

	res, body = get(t, srv, "/welcome/ping")
	wantStatus(t, res, http.StatusOK)
	wantContains(t, body, "<!doctype html>", "Go rendered this at")
}

func TestArchitecturePageRendersEveryLayer(t *testing.T) {
	srv := newServer(t)
	res, body := get(t, srv, "/architecture")
	wantStatus(t, res, http.StatusOK)
	for _, l := range arch.Layers {
		wantContains(t, body, ">"+l.Path+"<")
	}
}
