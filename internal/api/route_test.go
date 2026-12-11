package api

import (
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Adam-Evans/ghost-stack/internal/api/oas"
)

// Traces group by these names, so a path must map to its pattern, never to itself.
func TestRequestsAreNamedByRoutePattern(t *testing.T) {
	srv, err := oas.NewServer(&handler{}, oas.WithPathPrefix("/api/v1"))
	if err != nil {
		t.Fatal(err)
	}
	cases := map[string]string{
		"GET /api/v1/status": "GET /api/v1/status",
		// demo:start
		"POST /api/v1/todos/7/toggle": "POST /api/v1/todos/{id}/toggle",
		"DELETE /api/v1/todos/7":      "DELETE /api/v1/todos/{id}",
		// demo:end
		"GET /api/v1/nope":   "",
		"GET /api/v2/status": "",
	}
	for req, want := range cases {
		method, path, _ := strings.Cut(req, " ")
		if got := routeName(srv, httptest.NewRequest(method, path, nil)); got != want {
			t.Errorf("%s named %q, want %q", req, got, want)
		}
	}
}
