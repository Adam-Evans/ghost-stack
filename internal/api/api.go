// Package api serves the JSON API described in api/openapi.yaml. The routing,
// decoding and validation are generated into internal/api/oas by `task api`;
// this package only implements oas.Handler by calling the feature packages,
// the same ones the HTML handlers in internal/web use.
package api

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"

	"github.com/ogen-go/ogen/ogenerrors"

	"github.com/Adam-Evans/ghost-stack/internal/api/oas"
	"github.com/Adam-Evans/ghost-stack/internal/obs"

	// demo:start
	"github.com/Adam-Evans/ghost-stack/internal/todo"
	// demo:end
)

// Deps are what the API handlers call.
type Deps struct {
	Version string
	Log     *slog.Logger
	Health  func(context.Context) error

	// demo:start
	Todos *todo.Service
	// demo:end
}

type handler struct{ Deps }

// New returns the API mounted at /api/v1, with the spec at /api/v1/openapi.json and .yaml.
func New(d Deps) (http.Handler, error) {
	errorJSON := func(ctx context.Context, w http.ResponseWriter, r *http.Request, err error) {
		code := ogenerrors.ErrorCode(err)
		msg := err.Error()
		if code >= 500 {
			d.Log.ErrorContext(ctx, "api", "path", r.URL.Path, "err", err)
			obs.CaptureError(ctx, err)
			msg = "Something went wrong on our side."
		}
		writeJSON(w, code, oas.Error{Message: msg})
	}
	srv, err := oas.NewServer(&handler{d},
		oas.WithPathPrefix("/api/v1"),
		oas.WithDocs(""),
		oas.WithErrorHandler(errorJSON),
		oas.WithNotFound(func(w http.ResponseWriter, r *http.Request) {
			writeJSON(w, http.StatusNotFound, oas.Error{Message: "No such endpoint. See /api/v1/openapi.json."})
		}),
	)
	if err != nil {
		return nil, err
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		obs.Route(r.Context(), routeName(srv, r))
		srv.ServeHTTP(w, r)
	}), nil
}

// routeName is the operation's pattern, e.g. "POST /api/v1/todos/{id}/toggle", or "" if none matches.
func routeName(srv *oas.Server, r *http.Request) string {
	route, ok := srv.FindPath(r.Method, r.URL)
	if !ok {
		return ""
	}
	return r.Method + " /api/v1" + route.PathPattern()
}

func (h *handler) GetStatus(ctx context.Context) (oas.GetStatusRes, error) {
	if err := h.Health(ctx); err != nil {
		h.Log.WarnContext(ctx, "api status: unhealthy", "err", err)
		return &oas.Error{Message: "The database isn't answering."}, nil
	}
	return &oas.Status{Status: oas.StatusStatusOk, Version: h.Version}, nil
}

func writeJSON(w http.ResponseWriter, code int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(code)
	json.NewEncoder(w).Encode(v)
}
