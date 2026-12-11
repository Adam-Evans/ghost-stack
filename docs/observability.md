# Observability

Everything is off until you set it, and the default binary carries only what's cheap. The table shows each
output, what it costs, and how to turn it on.

| Output | Turn on with | Size cost | Goes to |
|---|---|---|---|
| JSON logs with `request_id` | always on (text in `DEV`) | 0 | stdout/stderr → Elastic, Datadog, Loki, CloudWatch… |
| Error and panic reports | `SENTRY_DSN=…` | about 1 MB, always compiled in | Sentry, or a self-hosted GlitchTip |
| Traces and HTTP metrics (OpenTelemetry) | build with `TAGS=otel`, then set `OTEL_EXPORTER_OTLP_ENDPOINT=…` | about 11 MB, only in `otel` builds | any OTLP receiver: Datadog Agent, Elastic, Grafana, Honeycomb… |
| Go profiler | `DEBUG_ADDR=localhost:6060` | 0 | `go tool pprof http://localhost:6060/debug/pprof/profile` |

```sh
task build TAGS=otel                      # or: task docker TAGS=otel
```

## What you get

**Every log line from a request carries the same `request_id`**, also returned in the `X-Request-ID` response
header. A user can quote the header, and you search for it. If a proxy already sends an `X-Request-ID` (with
safe characters, up to 64 of them), the app reuses it, so the proxy's logs and the app's logs match.

```json
{"time":"…","level":"INFO","msg":"request","method":"GET","path":"/todos","status":200,"dur":147027,
 "request_id":"cfc66fbc8dbe7e82","trace_id":"a0a953caa715aaa7c498b6e8b9c45a12","span_id":"0911c1d3356e1cf6"}
```

With OpenTelemetry on, log lines also carry `trace_id` and `span_id`, and:

- each request is a span named by its **route pattern** (`POST /todos/{id}/toggle`,
  `GET /api/v1/status`), never by its raw path, so IDs and random URLs from scanners don't create a new name
  each (those are named `unmatched`);
- an incoming W3C `traceparent` header is continued, so a trace starting in another service runs through;
- `http.server.request.duration` and related metrics are exported every 60 s (`OTEL_METRIC_EXPORT_INTERVAL`).

All the standard `OTEL_*` variables work (`OTEL_EXPORTER_OTLP_HEADERS` for API keys,
`OTEL_TRACES_SAMPLER=parentbased_traceidratio` with `OTEL_TRACES_SAMPLER_ARG=0.1` to sample 10%). The app
sets `service.name=app`, `service.version` from the build, and `deployment.environment.name` from `APP_ENV`.

**Sentry** gets every 500 (from `fail` in `internal/web`, and API errors) and every recovered panic, tagged
with the request ID, release `app@<version>` and environment `APP_ENV`. User mistakes (`422`, `404`) aren't
errors and aren't sent.

**pprof** listens only on `DEBUG_ADDR`, never on the public port, because profiles reveal internals and are
costly to take. Keep it on localhost or a private network.

## Recipes

### Try it locally: Grafana's all-in-one image

```sh
docker run -d --name lgtm -p 3000:3000 -p 4318:4318 grafana/otel-lgtm
task build TAGS=otel
OTEL_EXPORTER_OTLP_ENDPOINT=http://localhost:4318 ./bin/app
# open http://localhost:3000 → Explore → Tempo (traces) or Prometheus (metrics)
```

The same image (Loki, Grafana, Tempo and Mimir) is a reasonable self-hosted production stack at small scale.

### Elastic (ELK)

- **Logs:** run Elastic Agent or Filebeat on the host, reading container output, and parse the lines as JSON
  (the `ndjson` parser in Filebeat, or Elastic Agent's container logs integration). Search by `request_id` or
  `trace_id`.
- **Traces and metrics:** Elastic accepts OTLP directly through the EDOT Collector or APM Server. Set
  `OTEL_EXPORTER_OTLP_ENDPOINT` to it, and `OTEL_EXPORTER_OTLP_HEADERS=Authorization=ApiKey <key>` for
  Elastic Cloud.

### Datadog

- **Logs:** the Datadog Agent collects container output (`DD_LOGS_ENABLED=true`,
  `DD_LOGS_CONFIG_CONTAINER_COLLECT_ALL=true`) and parses JSON automatically.
- **Traces and metrics:** turn on the Agent's OTLP receiver
  (`DD_OTLP_CONFIG_RECEIVER_PROTOCOLS_HTTP_ENDPOINT=0.0.0.0:4318`) and point `OTEL_EXPORTER_OTLP_ENDPOINT` at
  the Agent. No Datadog library goes in the app.
- To link logs to traces in Datadog's UI, check their current guidance on OpenTelemetry log correlation: it
  depends on how the logs reach Datadog.

### Sentry

Create a Go project in Sentry, copy its DSN into `SENTRY_DSN`, and set `APP_ENV` per environment. GlitchTip is
a self-hosted, Sentry-compatible alternative that takes the same DSN.

## In Kubernetes and Compose

Logs need nothing: every platform collects stdout. For traces, run a collector (or the vendor's agent) as a
DaemonSet or sidecar and set `OTEL_EXPORTER_OTLP_ENDPOINT` in the Deployment's `env`. Build the image with
`TAGS=otel` (`--build-arg TAGS=otel`; for released images, add `TAGS=otel` to `build-args` in
`.github/workflows/release.yml`).

*Verified for this template: request IDs and log correlation (unit tests); a Sentry report with request ID,
release and environment, captured by a fake Sentry endpoint (unit test); traces, route names, `traceparent`
continuation and metrics received by an OpenTelemetry Collector 0.167 (manual run); pprof on the private
port only. The vendor recipes follow each vendor's documented OTLP and log intake and weren't run against live
accounts.*
