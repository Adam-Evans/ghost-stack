// Package obs is observability: request IDs, log correlation, error reporting
// (Sentry) and, in builds with the "otel" tag, OpenTelemetry traces and
// metrics. Everything is off until configured, and nothing here knows about
// features or HTML.
package obs

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"regexp"
	"time"

	"github.com/getsentry/sentry-go"
)

// Config comes from the environment; see internal/config.
type Config struct {
	Service   string
	Version   string
	Env       string // "production", "staging", ...: tags Sentry events and traces
	SentryDSN string
}

// Status says which outputs are on, for the start-up log line.
type Status struct {
	Sentry bool
	OTel   bool
}

// otelSetup is filled in by otel.go when built with -tags otel.
var otelSetup func(ctx context.Context, cfg Config) (shutdown func(context.Context) error, err error)

// otelWrap and traceIDs are filled in alongside otelSetup once it has run.
var (
	otelWrap = func(h http.Handler) http.Handler { return h }
	traceIDs = func(context.Context) (traceID, spanID string) { return "", "" }
	setRoute = func(context.Context, string) {}
)

// Route names the current request by its route pattern ("GET /todos/{id}"),
// not its path, so traces group by endpoint and random URLs from scanners
// don't create a new span name each. An empty pattern means nothing matched.
func Route(ctx context.Context, pattern string) { setRoute(ctx, pattern) }

var sentryOn bool

// Setup starts the configured outputs. Call shutdown before exit to flush them.
func Setup(ctx context.Context, cfg Config, getenv func(string) string) (Status, func(context.Context) error, error) {
	var st Status
	var shutdowns []func(context.Context) error

	if cfg.SentryDSN != "" {
		err := sentry.Init(sentry.ClientOptions{
			Dsn:         cfg.SentryDSN,
			Release:     cfg.Service + "@" + cfg.Version,
			Environment: cfg.Env,
		})
		if err != nil {
			return st, nil, fmt.Errorf("sentry: %w", err)
		}
		sentryOn, st.Sentry = true, true
		shutdowns = append(shutdowns, func(context.Context) error {
			sentry.Flush(5 * time.Second)
			return nil
		})
	}

	// The OTel SDK reads the standard OTEL_* variables itself; this only decides whether to start it.
	if otelSetup != nil && getenv("OTEL_EXPORTER_OTLP_ENDPOINT") != "" {
		stop, err := otelSetup(ctx, cfg)
		if err != nil {
			return st, nil, fmt.Errorf("otel: %w", err)
		}
		st.OTel = true
		shutdowns = append(shutdowns, stop)
	}

	return st, func(ctx context.Context) error {
		var errs []error
		for _, stop := range shutdowns {
			errs = append(errs, stop(ctx))
		}
		return errors.Join(errs...)
	}, nil
}

// OTelCompiled reports whether this binary was built with -tags otel.
func OTelCompiled() bool { return otelSetup != nil }

type ctxKey struct{}

// validID keeps a caller-supplied request ID safe to log and echo.
var validID = regexp.MustCompile(`^[A-Za-z0-9._-]{1,64}$`)

// Middleware gives every request an ID (reusing a sane X-Request-ID from a
// proxy), echoes it in the response, and traces the request when OTel is on.
func Middleware(next http.Handler) http.Handler {
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := r.Header.Get("X-Request-ID")
		if !validID.MatchString(id) {
			b := make([]byte, 8)
			rand.Read(b)
			id = hex.EncodeToString(b)
		}
		w.Header().Set("X-Request-ID", id)
		ctx := context.WithValue(r.Context(), ctxKey{}, id)
		if sentryOn {
			hub := sentry.CurrentHub().Clone()
			hub.Scope().SetTag("request_id", id)
			hub.Scope().SetRequest(r)
			ctx = sentry.SetHubOnContext(ctx, hub)
		}
		next.ServeHTTP(w, r.WithContext(ctx))
	})
	return otelWrap(h)
}

// RequestID returns the ID Middleware gave this request, or "".
func RequestID(ctx context.Context) string {
	id, _ := ctx.Value(ctxKey{}).(string)
	return id
}

// CaptureError reports a server-side failure to Sentry, if it's on.
func CaptureError(ctx context.Context, err error) {
	if !sentryOn {
		return
	}
	hubFor(ctx).CaptureException(err)
}

// CapturePanic reports a recovered panic to Sentry, if it's on.
func CapturePanic(ctx context.Context, v any) {
	if !sentryOn {
		return
	}
	hubFor(ctx).Recover(v)
}

func hubFor(ctx context.Context) *sentry.Hub {
	if hub := sentry.GetHubFromContext(ctx); hub != nil {
		return hub
	}
	return sentry.CurrentHub()
}

// LogHandler adds request_id, and trace_id and span_id when tracing is on, to
// every record logged with a request's context, so one request's lines can be
// found together in Elastic, Datadog or Loki.
func LogHandler(h slog.Handler) slog.Handler { return logHandler{h} }

type logHandler struct{ slog.Handler }

func (l logHandler) Handle(ctx context.Context, r slog.Record) error {
	if id := RequestID(ctx); id != "" {
		r.AddAttrs(slog.String("request_id", id))
	}
	if trace, span := traceIDs(ctx); trace != "" {
		r.AddAttrs(slog.String("trace_id", trace), slog.String("span_id", span))
	}
	return l.Handler.Handle(ctx, r)
}

func (l logHandler) WithAttrs(as []slog.Attr) slog.Handler {
	return logHandler{l.Handler.WithAttrs(as)}
}
func (l logHandler) WithGroup(name string) slog.Handler { return logHandler{l.Handler.WithGroup(name)} }
