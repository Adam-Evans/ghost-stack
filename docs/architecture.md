# Architecture

GHOST is **G**o · **H**TMX · **O**ne binary · **S**QLite · **T**empl + Tailwind.

The server renders HTML and holds the state. The browser shows that HTML and asks for more. There is no
client-side store, no JSON API and no JavaScript build step. A release is one static binary with its templates,
CSS, JS and migrations compiled in.

## The system

```mermaid
flowchart LR
    subgraph Browser
        page["HTML page<br/>(hx-* attributes)"]
        htmx["htmx 4 + hx-sse<br/>(vendored, ~43 KB)"]
    end

    subgraph Binary["Go binary (one process)"]
        mw["middleware<br/>recover · log · CSP · cross-origin check"]
        mux["net/http ServeMux"]
        handlers["handlers<br/>internal/web"]
        views["templ components<br/>internal/view"]
        features["feature packages<br/>internal/todo, internal/traffic"]
        store["sqlc queries<br/>internal/store"]
        broker["event broker<br/>internal/events"]
        assets["embedded assets<br/>hashed URLs"]
    end

    db[("SQLite file<br/>WAL mode")]

    page -- "GET / POST (HTML forms)" --> mw
    htmx -- "fetch + HX-* headers" --> mw
    htmx -. "SSE streams + polling" .-> mw
    mw --> mux --> handlers
    handlers --> features --> store --> db
    handlers --> views
    features -- publish --> broker
    broker -- notify --> handlers
    mux --> assets
```

## Layers (enforced)

```mermaid
flowchart TD
    main["cmd/app<br/>Entry: wiring, shutdown"] --> web
    web["internal/web<br/>Transport: routes, handlers, middleware"] --> view["internal/view<br/>Presentation: templ"]
    web --> todo
    web --> traffic
    web --> assets["assets"]
    view --> todo["internal/todo<br/>Feature"]
    view --> traffic["internal/traffic<br/>Feature (demo)"]
    todo --> store["internal/store<br/>Data: sqlc output"]
    todo --> events["internal/events<br/>Foundation: pub/sub"]
    traffic --> events
```

`internal/arch` holds this table as data: each package's tier, its job, which app packages it may import, and
which outside packages it must never import (for example, `database/sql` outside feature packages). Its test
parses every non-test Go file and fails `task check` on:

- an import the table doesn't allow, naming the file and the reason
- a package that isn't in the table, so every new package gets a place and a job before it gets code

`/architecture` renders the same table, so the page can't drift from the rules. Tests are exempt, because they
wire layers together on purpose.

**Feature packages** (`internal/todo`) hold the rules: validation (`*InvalidError`), not-found
(`ErrNotFound`), storage calls and change signals. They own their types, so views don't depend on the schema.
Handlers stay thin: parse, call the feature, pick the response.

## One handler, two outputs

Every route works as a normal web page first. htmx only makes it faster.

| Request | What the server returns |
|---|---|
| First load, link or boosted navigation (`HX-Request-Type: full`) | A full page from `Layout` |
| htmx swap (`HX-Request: true`, partial) | Only the fragment: the same component without the layout |
| Plain form POST, no JS | Does the work, then `303 See Other` back to the page |
| Invalid input | `422` with the form and its message: a fragment for htmx, the full page without JS |

`server.respond(w, r, status, page, fragment)` makes the full-or-fragment choice in one place. Responses send
`Vary: HX-Request, HX-Request-Type` so a cache never serves a fragment as a page.

## A change, end to end

Tab A adds a todo while tab B is open:

```mermaid
sequenceDiagram
    participant A as Tab A
    participant S as Go server
    participant DB as SQLite
    participant E as Broker
    participant B as Tab B (SSE open)

    B->>S: GET /todos/stream (hx-sse:connect)
    S->>E: Subscribe("todos")
    S-->>B: data: <hx-partial ...> (sync on connect)

    A->>S: POST /todos (hx-post, HX-Request: true)
    S->>S: cross-origin check (Sec-Fetch-Site)
    S->>DB: CreateTodo
    S->>E: Publish("todos")
    S-->>A: fresh form + <hx-partial> list + count
    E-->>S: B's stream wakes
    S->>DB: ListTodos
    S-->>B: data: <hx-partial> list + count
```

**Events carry no data.** An event only says "todos changed", and each subscriber reads the current state
again. So a slow tab can't block anyone (`Publish` never waits), several quick changes merge into one
re-render, and a reconnecting tab catches up by getting a fresh snapshot when it connects.

The tab that made the change also gets the SSE update. The list swaps with `outerMorph`, so applying the same
HTML twice does nothing visible.

## Keeping a page fresh: push or poll

`/traffic` shows both on simulated data.

| | Poll | Push (SSE) |
|---|---|---|
| Markup | `hx-get="/x" hx-trigger="every 5s"` | `hx-sse:connect="/x/stream"` |
| Use when | data changes on its own schedule; you want plain requests through any proxy | changes are frequent or must land at once; many viewers |
| Cost | one request per tab per interval, up to one interval late | one open connection per tab |
| Cheap unchanged | `hx-ptag` + `304` (below) | the feature only signals on real changes |
| Stop | return the element without `hx-trigger` | `hx-sse:close="event-name"` or remove the element |

**Skipping unchanged polls.** The vendored `hx-ptag` extension stores the server's `HX-PTag` header on the
polling element and sends it back. If the version matches, the handler returns a bodyless `304` and htmx skips
the swap (`internal/web/traffic.go`). Swap the poller's *inner* HTML (`innerMorph`): replacing the element
itself would throw away its stored tag.

**Streams** all use `stream()` in `internal/web/stream.go`: subscribe first, send a snapshot when the stream
connects, re-render on each signal, ping every 25 s, and exit when the request or server ends.

Polling keeps running in background tabs. Pausing it needs a trigger filter, which needs eval, which the CSP
blocks; use SSE if that matters.

## Updating several regions

Use `<hx-partial hx-target="#id" hx-swap="...">` (htmx 4) rather than `hx-swap-oob`. `view.Update` is the
pattern: one component that refreshes every region showing the data. Handlers return it after a change, and
SSE streams send it. If you add a region that shows todos, add it to `Update` and it updates everywhere.

## Invariants

1. **Works without JavaScript.** Every action is a real `<form method="post" action="...">` or link, and htmx
   attributes are added on top. The `e2e` test runs with JS off to prove this.
2. **htmx 4 syntax.** Inheritance is explicit (`hx-target:inherited`), events use colons
   (`htmx:after:swap`), and every status swaps except 204/304. See `.claude/skills/htmx-guidance`.
3. **Strict CSP.** Scripts and styles come only from the app's own origin: no inline `<script>`, no `style=`,
   no `hx-on` (it uses eval). htmx's indicator CSS and settle step are switched off in the `htmx-config` meta
   tag because both break this policy.
4. **SQL lives in `.sql` files.** Change a migration or `queries.sql`, then run `task sqlc`. Never edit
   `internal/store` by hand.
5. **Generated files are committed** (`*_templ.go`, `internal/store`, `assets/css/app.css`), so `go build`
   works straight after cloning. `task check` fails if any of them are stale.
6. **The stdlib comes first.** Before adding a dependency, check whether `net/http`, `log/slog`, `embed` or
   `html/template` primitives already do the job.

## Why these pieces

| Piece | Why |
|---|---|
| Go `net/http` | Method and path routing since 1.22, `CrossOriginProtection` since 1.25, `ResponseController` for SSE. No framework needed. |
| htmx 4 | One vendored file with no dependencies. The server returns HTML, so it can be swapped out by editing templates and nothing else. |
| templ | Typed components: a wrong field is a compile error. A component renders the same way as a page, fragment or SSE payload. |
| Tailwind v4 standalone | Configured in CSS (`@theme`) and built by a single CLI binary, so there's no Node and no `node_modules`. |
| SQLite (`modernc.org/sqlite`) | Pure Go, so `CGO_ENABLED=0` and the build is static. WAL + `busy_timeout` + `_txlock=immediate` are set in `internal/db`. |
| sqlc + goose | Typed Go generated from plain SQL. Migrations are embedded and run at startup. |
| SSE (not WebSockets) | Plain HTTP that works through proxies, with reconnect built into `hx-sse`. Updates only flow from server to browser; the browser sends changes as normal requests. |

## Where it stops scaling, and the change to make

These are the seams; nothing else needs to move.

| Limit | Sign | Change |
|---|---|---|
| Demo simulator | You don't need `/traffic` | Delete `internal/traffic`, its view, handlers, routes, its `arch.Layers` entry and the two lines in `main.go`. |
| One process (in-memory broker) | You need two or more instances | Back `events.Broker` with Postgres `LISTEN/NOTIFY`, NATS or Redis pub/sub. Same `Subscribe`/`Publish` API. |
| One SQLite writer | Sustained write contention, `SQLITE_BUSY` after 5 s | Batch writes, or move to Postgres: change `sqlc.yaml` engine + driver; handlers keep the same `store` API. |
| Re-render on every change | Lists of thousands of rows streaming | Put an ID in `Event` and send only the changed row with `hx-swap="upsert"` (`hx-upsert` extension). |
