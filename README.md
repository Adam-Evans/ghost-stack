# 👻 GHOST

**G**o · **H**TMX · **O**ne binary · **S**QLite · **T**empl + Tailwind

A starting point for web apps where the server renders HTML and keeps the state, and the browser swaps it in.
It needs no React, no Node in the app, no JSON API and no client-side store. A release is one static binary of
about 11 MB (a 14 MB container) with templates, CSS, JS and migrations compiled in.

Run it and open http://localhost:7331 for a welcome page with three demos:

- **Todo list:** forms that work without JS, validation errors shown in place, and every tab in sync over SSE.
- **Live traffic:** server push and polling side by side, on simulated traffic, with skipped `304` polls.
- **How it's built:** the layer rules, rendered from the same table a Go test enforces.

## Start

You need Go 1.26+ and [Task](https://taskfile.dev). Node is only needed for the optional browser test.

```sh
task dev        # http://localhost:7331, reloads on .templ/.go/.css changes
```

The first run downloads the Tailwind standalone CLI into `bin/`.

## Make it yours

1. On GitHub use **Use this template** (or clone it), then:
   ```sh
   task rename MODULE=github.com/you/your-app
   ```
2. Replace the demos with your own features (delete `internal/traffic` and the welcome page when you're done
   with them). The `ghost-feature` skill (`.claude/skills/ghost-feature`) walks
   through it: migration → query → handler → view → live updates → tests.
3. Change the colours in `styles/app.css` (`@theme`) and the favicon in `assets/`.

## Stack

| | |
|---|---|
| Server | Go stdlib `net/http`: method routing, `CrossOriginProtection` (CSRF without tokens), `log/slog` |
| UI | [templ](https://templ.guide) components + [htmx 4](https://four.htmx.org) (vendored) + `hx-sse` |
| Styles | [Tailwind v4](https://tailwindcss.com) standalone CLI: config lives in CSS, no `node_modules` |
| Data | SQLite via pure-Go `modernc.org/sqlite`, [sqlc](https://sqlc.dev) for typed queries, [goose](https://github.com/pressly/goose) migrations embedded |
| Live | In-process event broker → SSE → `<hx-partial>` swaps; polling with `hx-ptag` 304s |
| Architecture | Layers as data in `internal/arch`, enforced by a test and rendered at `/architecture` |
| Security | Strict CSP (no inline JS/CSS), cross-origin POSTs rejected, non-root distroless image |

## Tasks

| | |
|---|---|
| `task dev` | live-reload dev server |
| `task test` | Go tests |
| `task check` | generated files fresh + vet + race tests (what CI runs) |
| `task e2e` | real Chrome: two live tabs, JS off, no CSP violations |
| `task sqlc` | regenerate `internal/store` after SQL changes |
| `task build` / `task docker` | release binary / image |

## Layout

```
cmd/app/              main: wiring and graceful shutdown
internal/web/         routes, handlers, middleware, SSE helper
internal/view/        templ components (pages + fragments)
internal/todo/        demo feature: rules, storage, change signals
internal/traffic/     demo feature: simulated metrics
internal/arch/        layer rules + the test that enforces them
internal/db/          migrations, queries.sql, open + migrate
internal/store/       sqlc output (generated)
internal/events/      in-process pub/sub for live updates
assets/               embedded static files (htmx vendored here)
styles/app.css        Tailwind input
e2e/                  browser smoke test
docs/                 architecture and deploy guides
.claude/              agent skills, reviewer subagent, permissions
```

## Docs

- [Architecture](docs/architecture.md): diagrams, request flow, invariants, and where it stops scaling
- [Deploying](docs/deploy.md): Docker, Fly.io, VPS + Caddy, backups, release checklist
- [Agent guide](AGENTS.md): rules for Claude, Codex and other coding agents
