# Performance

Measured, not claimed. Every number here comes from this repo on the hardware below, and the commands to
reproduce them are at the end. Your numbers will differ; the proportions shouldn't.

**Setup (11 Dec 2026):** Intel i7-11700K. The app was pinned to **2 cores** (`taskset -c 0,1`,
`GOMAXPROCS=2`) to stand in for a small 2 vCPU VPS. The load generator ran on other cores, with 50 concurrent
connections for 10 s each and gzip accepted. Release build, SQLite on local SSD.

## Throughput on 2 cores

| Request | What it is | Requests/s | p50 | p95 | Size (gzip) |
|---|---|---|---|---|---|
| `GET /ops` | Full dashboard: 6 KPIs with sparklines, 13-row task table, 12 services, 8 people, 14 activity items, stacked chart; 637 elements | **2,300** | 8.8 ms | 70 ms | 53 KB (5.9 KB) |
| `GET /ops/tasks?status=running` | The fragment a filter click swaps in | **11,100** | 3.7 ms | 11 ms | 18 KB (1.6 KB) |
| `GET /` | Welcome page, with one SQLite count | **7,500** | 4.1 ms | 24 ms | |
| `GET /api/v1/status` | JSON through the ogen router, with a database ping | **37,700** | 1.1 ms | 2.5 ms | |

At 2,300 full dashboard renders a second, 2 cores could serve the heaviest page in this repo to a few thousand
active users clicking every couple of seconds. Most clicks are fragments, which run about 5× faster.

## Render cost

- `/ops` renders in **0.26 ms** (median of 40, measured by the page itself; p95 0.73 ms). Every response
  carries a `Server-Timing: render;dur=…` header, so the browser's network panel shows the cost of each request.
- Go benchmarks (`go test -bench Ops -benchmem ./internal/web`, 16 threads): full page 111 µs/op and 427 KB
  allocated; filtered fragment 84 µs/op; search fragment 53 µs/op.

## What the browser downloads

| | Raw | gzip |
|---|---|---|
| htmx 4.0.2 | 37.5 KB | 13.5 KB |
| hx-sse + hx-ptag extensions | 6.2 KB | 2.6 KB |
| **App JavaScript you wrote** | **0** on most pages | **0** |
| `passkeys.js` (sign-in and account pages only) | 2.3 KB | 1.0 KB |
| CSS (all pages, Tailwind v4, minified) | 32.2 KB | 6.4 KB |

That's about 22 KB of gzipped JS and CSS on first visit, cached as `immutable` after it (URLs carry a content
hash). A typical React and component-library dashboard ships 200–500 KB of gzipped JS before showing any data
(an estimate; measure yours with the network panel).

## Memory

| State | RSS |
|---|---|
| Idle after start | 12.9 MB |
| After the load tests above | 35.7 MB |
| 200 open `/ops` live streams, one update per second each | 61 MB, 6.7% of one core |
| The same 200 streams with gzip on | 340 MB |

## Live streams are not compressed

A gzip stream keeps its compression dictionary for the life of the connection. Go's `compress/gzip` holds
0.7–1.2 MB per writer at every level (measured: 720 KB HuffmanOnly, 1,178 KB BestSpeed, 794 KB default), which
is the 340 MB above. So `internal/web/compress.go` gzips pages and fragments but sends `text/event-stream`
uncompressed. Compressing at the proxy costs the same memory, only somewhere else.

The cost moves to bandwidth: the ops console sends about **29 KB/s per open tab** uncompressed (about 1.4 KB/s
if gzipped). It pushes six regions every second on purpose, to be a heavy demo. Real pages push far less:

- The stream helper sends only the `<hx-partial>` regions that changed since that connection's last event.
  On `/ops` that skips services and team on most ticks.
- Push a signal and let each tab fetch its own view when it matters (the `/ops` task table does this), or
  poll with `hx-ptag` so unchanged polls cost a `304` (see `/traffic`).
- Send less often. One update a second is a demo's pace; most dashboards are fine at 5–15 s.

If a page has a handful of viewers and lots of churn (an internal ops screen, say), gzipping its stream is a
fair trade. Drop the `text/event-stream` check in `compress.go` for that route.

## Background jobs

Enqueue plus run, measured on 16 threads with SQLite on local SSD:

| | Time | Rate |
|---|---|---|
| One job, enqueue to done, no-op handler (`BenchmarkEnqueueAndRun`) | 0.30 ms | **~3,300 jobs/s** |
| 1,000 jobs on 8 workers (`TestEachJobRunsExactlyOnceAcrossWorkers`) | 0.23 s | ~4,300 jobs/s |

Each job costs three small writes (insert, claim, delete). Real handlers that send email or call an API take
milliseconds to seconds, so the queue itself is rarely the limit.

## Reproduce

```sh
task build
ADDR=localhost:8099 DB_PATH=/tmp/perf.db taskset -c 0,1 env GOMAXPROCS=2 ./bin/app &
go run github.com/rakyll/hey@latest -z 10s -c 50 -H "Accept-Encoding: gzip" http://localhost:8099/ops
go test -run '^$' -bench Ops -benchmem ./internal/web
go test -run '^$' -bench . -benchtime 2000x ./internal/jobs
# or open http://localhost:8099/ops and press "Measure again"
```
