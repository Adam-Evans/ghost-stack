---
name: ghost-feature
description: Use when adding a feature, page, form, table, or live-updating region to this GHOST app (Go + htmx 4 + templ + SQLite). Walks schema → query → handler → view → live updates → tests in the order that keeps the build green, with this repo's conventions.
---

# Add a feature to a GHOST app

Work in this order. Each step leaves the build green, so you can stop at any point and still have a working
app. The todo feature (`internal/web/todos.go`, `internal/view/todos.templ`) is the reference for every step.

## 1. Schema

Add `internal/db/migrations/0000N_<name>.sql`:

```sql
-- +goose Up
CREATE TABLE notes (
    id   INTEGER PRIMARY KEY,
    body TEXT NOT NULL CHECK (length(body) BETWEEN 1 AND 2000)
);

-- +goose Down
DROP TABLE notes;
```

Put constraints in the schema as well as in Go: the database is the last line of defence. Migrations run at
startup.

## 2. Queries

Add named queries to `internal/db/queries.sql` (`:one`, `:many`, `:exec`, `:execrows`), then run `task sqlc`.
Use what it generates in `internal/store`. Never write SQL strings in Go.

## 3. Feature package (`internal/<feature>/`)

Copy the shape of `internal/todo`:

- its own types (map from `store` rows), so views don't depend on the schema
- `*InvalidError{Message}` for input the user can fix, and `ErrNotFound`
- a small `Store` interface listing only the queries it calls, plus
  `var _ Store = (*store.Queries)(nil)` so the compiler proves sqlc's code satisfies it
- a `Service` holding that interface, with one method per use case; it publishes a signal after each
  successful write. `New(Store, Events)` for tests, `NewService(db, events)` for wiring
- `Changes(ctx)` if anything is live
- `service_test.go`: table-driven unit tests over an in-memory fake (rules, not-found, storage failures, no
  publish on failure), copied from `internal/todo/service_test.go`
- `sqlite_test.go`: a few integration tests over a temp SQLite file, to prove the SQL

Register it in `internal/arch/arch.go` (Feature tier; `MayImport` store/events; forbid `net/http` and templ), and
add it to `MayImport` for `internal/web` and `internal/view`. `task test` fails until you do.

## 4. Views (`internal/view/<feature>.templ`)

- A **page** component wraps `@Layout(title)`. **Fragments** are the pieces htmx swaps.
- Every action is a real `<form method="post" action={ templ.URL(...) }>` with matching `hx-post`. Links are
  real `<a href>`. JS-off must work.
- Give every swap target a stable `id`. Use `:inherited` for attributes meant to reach children.
- If more than one region shows this data, write an `Update` component of `<hx-partial hx-target="#id"
  hx-swap="...">` blocks. Use `outerMorph` for lists, so a repeated update changes nothing.
- No `style=`, no inline `<script>`, no `hx-on`: the CSP blocks them. Build from `internal/ui`
  components; for the rest, use Tailwind classes on theme tokens (`bg-surface`, `text-fg-muted`, `text-danger`).
  Raw palette colours (`text-red-500`, `bg-[#123]`) don't exist here and a test rejects them; add a token in
  `styles/theme.css` instead.
- Prefer native elements: `<dialog>`, `popover`, `<details>`, `commandfor` invokers.
- Every word a person reads goes through `i18n.T(ctx, "English text")` (`aria-label`s too), with whole sentences
  and numbered placeholders, and gets its translation in each `internal/i18n/locales/*.json` but `en.json`;
  `task test` lists what's missing. Sentences with code or links inside use `ui.Rich`; validation errors are
  `i18n.Mark`ed in the feature and `i18n.Translate`d in the handler; data people typed gets `translate="no"`.
  Use logical sides (`ms-`, `pe-`, `text-start`), never `ml-`/`text-left`.
  See `docs/i18n.md`.

Run `task gen` (or keep `task dev` running).

## 5. Handlers (`internal/web/<feature>.go`, routes in `server.go`)

```go
mux.HandleFunc("GET /notes", s.listNotes)
mux.HandleFunc("POST /notes", s.createNote)
mux.HandleFunc("POST /notes/{id}/delete", s.deleteNote)   // forms can't send DELETE
```

- Call the feature. `errors.As(err, &invalid)` → `s.respond(w, r, 422, fullPage, formFragment)`.
- After a successful change (the feature has already published):
  - htmx (`isHTMX(r)`): `s.render(...)` the fresh form and/or the `Update` partials
  - no JS: `http.Redirect(w, r, "/notes", http.StatusSeeOther)`
- `errors.Is(err, feature.ErrNotFound)` → `http.NotFound(w, r)`. Unexpected error → `s.fail(w, r, err)`. Both
  become the styled error page (or an alert in `#flash` for htmx), so don't build error HTML per feature.
- A notice after a no-JS change ("Note saved."): `setFlash(w, msg)`, then the 303. It shows once on the next page.
- Handlers never import `internal/store`, `internal/events` or `database/sql`.
- Per-user data: wrap the route in `s.requireUser(...)`, take the ID from `currentUser(r.Context())`, and pass it
  into every feature call so each query is scoped by owner (`WHERE user_id = ?`). Test that one user can't read
  or change another's rows. See `docs/identity.md`.

## 6. Live updates (only if the page should change without a click)

- **Push** (frequent or instant changes): `stream(w, r, s.Notes.Changes(r.Context()), render)` in a handler,
  and `hx-sse:connect="/notes/stream" hx-swap="none"` on a wrapper. Send `<hx-partial>`s.
- **Poll** (slow changes, simplest): `hx-get hx-trigger="every 10s" hx-ptag={ version } hx-swap="innerMorph"`.
  The handler answers `304` when `HX-PTag` matches the current version. `trafficFeed` is the reference.
- **Signal, then fetch** (each tab shows a different slice, e.g. filters): pass a name to `stream(..., "notes")`
  and put `hx-get hx-trigger="notes from:#live" hx-include="#filters"` on the region. `/ops` is the reference.

The stream helper leaves out any `<hx-partial>` that hasn't changed since that connection's last event, so
push whole `Update` components without hand-diffing. Streams aren't gzipped (see docs/performance.md), so
keep pushed regions small and the pace sensible.

## 7. JSON API (only if something other than a browser needs it)

1. Add the operations and schemas to `api/openapi.yaml`. Give each a `422` response with `Error` for feature
   rules and a `404` where an id can be missing.
2. `task api`. The build now fails until `internal/api` implements the new `oas.Handler` methods.
3. Implement them in `internal/api/<feature>.go` by calling the feature package, never the store. Map
   `*InvalidError` to the `422` and `ErrNotFound` to the `404`. Add the feature to `internal/api`'s
   `MayImport` in `internal/arch`.
4. Test through the generated client, as `internal/api/todos_test.go` does.

## 8. Tests

Rules are covered by the feature's unit tests (step 3). Handlers are covered in `internal/web/<feature>_test.go`,
using a real server and a temporary SQLite file:

- full page for a normal GET, fragment for an htmx request (`HX-Request: true`, `HX-Request-Type: partial`)
- no-JS POST → 303; invalid → 422 in both modes
- cross-origin POST → 403 (covered globally, but add it for any route outside the mux)
- if live: an SSE client sees another client's change

Add browser checks for anything a user clicks to a new `e2e/<feature>.mjs`; `task e2e` runs every file
there. Keep `e2e/smoke.mjs` generic.

## 9. Prove it

`task check` and `task e2e` both pass, and you have watched it work in `task dev` with JS on, JS off and two
tabs open.
