//go:build otel

package obs

import (
	"context"
	"errors"
	"net/http"
	"strings"

	"go.opentelemetry.io/contrib/instrumentation/net/http/otelhttp"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/exporters/otlp/otlpmetric/otlpmetrichttp"
	"go.opentelemetry.io/otel/exporters/otlp/otlptrace/otlptracehttp"
	"go.opentelemetry.io/otel/propagation"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/resource"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	semconv "go.opentelemetry.io/otel/semconv/v1.40.0"
	"go.opentelemetry.io/otel/trace"
)

// OpenTelemetry roughly doubles the binary (about 11 MB), so it is compiled in
// only with -tags otel. Exporters read OTEL_EXPORTER_OTLP_ENDPOINT and the
// other standard OTEL_* variables.
func init() {
	otelSetup = func(ctx context.Context, cfg Config) (func(context.Context) error, error) {
		// Schemaless, so it merges with the SDK's default resource whatever
		// semconv version that uses; mixing schema URLs is an error.
		res, err := resource.Merge(resource.Default(), resource.NewSchemaless(
			semconv.ServiceName(cfg.Service),
			semconv.ServiceVersion(cfg.Version),
			semconv.DeploymentEnvironmentName(cfg.Env),
		))
		if err != nil {
			return nil, err
		}
		te, err := otlptracehttp.New(ctx)
		if err != nil {
			return nil, err
		}
		me, err := otlpmetrichttp.New(ctx)
		if err != nil {
			return nil, err
		}
		tp := sdktrace.NewTracerProvider(sdktrace.WithBatcher(te), sdktrace.WithResource(res))
		mp := sdkmetric.NewMeterProvider(sdkmetric.WithReader(sdkmetric.NewPeriodicReader(me)), sdkmetric.WithResource(res))
		otel.SetTracerProvider(tp)
		otel.SetMeterProvider(mp)
		otel.SetTextMapPropagator(propagation.NewCompositeTextMapPropagator(propagation.TraceContext{}, propagation.Baggage{}))

		otelWrap = func(h http.Handler) http.Handler {
			// Named by method only here; Route renames it once the router has matched.
			return otelhttp.NewHandler(h, "http",
				otelhttp.WithSpanNameFormatter(func(_ string, r *http.Request) string { return r.Method }))
		}
		setRoute = func(ctx context.Context, pattern string) {
			span := trace.SpanFromContext(ctx)
			if pattern == "" {
				span.SetName("unmatched")
				return
			}
			span.SetName(pattern)
			_, path, _ := strings.Cut(pattern, " ")
			span.SetAttributes(semconv.HTTPRoute(path))
		}
		traceIDs = func(ctx context.Context) (string, string) {
			sc := trace.SpanContextFromContext(ctx)
			if !sc.IsValid() {
				return "", ""
			}
			return sc.TraceID().String(), sc.SpanID().String()
		}
		return func(ctx context.Context) error {
			return errors.Join(tp.Shutdown(ctx), mp.Shutdown(ctx))
		}, nil
	}
}
