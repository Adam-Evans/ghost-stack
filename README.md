# 👻 GHOST

**G**o · **H**TMX · **O**ne binary · **S**QLite · **T**empl + Tailwind

A starting point for web apps where the server renders HTML and keeps the state, and the browser swaps it in.
It needs no React, no Node in the app and no client-side store. A release is one static binary of about 13 MB
(a 14 MB container) with templates, CSS, JS, migrations and the API spec compiled in.

Run it and open http://localhost:7331 for a welcome page with five demos:

- **Ops console:** a busy work dashboard with live KPIs, a searchable task table with actions, service
  health, team, activity and a chart. It measures its own weight: 0.26 ms to render, 22 KB of gzipped JS and
  CSS, and no app JavaScript. See [performance.md](docs/performance.md).
- **JSON API:** spec-first with [ogen](https://ogen.dev). `api/openapi.yaml` generates routing, validation and
  a typed client, and writes through the API show up live in open tabs.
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

1. On GitHub use **Use this template** (or clone it), look around the demos, then:
   ```sh
   task init MODULE=github.com/you/your-app
   ```
   That sets your module path, deletes the welcome page and every demo, leaves a starter home page, and
   re-runs the tests. The demos stay in this repo as the reference for each pattern.
2. Build your features. The `ghost-feature` skill (`.claude/skills/ghost-feature`) walks through it:
   migration → query → feature package → handler → view → live updates → API → tests.
3. Change the colours, fonts, radii and shadows in `styles/theme.css` (both themes), and the favicon in `assets/`.
   Every page and component follows; `/ui` shows them all.

## Stack

| | |
|---|---|
| Server | Go stdlib `net/http`: method routing, `CrossOriginProtection` (CSRF without tokens), `log/slog` |
| UI | [templ](https://templ.guide) components + [htmx 4](https://four.htmx.org) (vendored) + `hx-sse` |
| Styles | [Tailwind v4](https://tailwindcss.com) standalone CLI: config lives in CSS, no `node_modules` |
| Data | SQLite via pure-Go `modernc.org/sqlite`, [sqlc](https://sqlc.dev) for typed queries, [goose](https://github.com/pressly/goose) migrations embedded, [Litestream](https://litestream.io) continuous backups (opt-in `-litestream` image) |
| API | Spec-first OpenAPI 3.1 with [ogen](https://ogen.dev): generated routing, validation and client |
| Jobs | Background jobs in SQLite: enqueue inside a transaction, retries with backoff, schedules, clean shutdown |
| Live | In-process event broker → SSE → `<hx-partial>` swaps; polling with `hx-ptag` 304s |
| Architecture | Layers as data in `internal/arch`, enforced by a test and rendered at `/architecture` |
| Identity | Server-side sessions, passkeys, argon2id passwords, emailed sign-in links, optional OIDC (Keycloak, Authentik, Entra, Google) |
| Security | Strict CSP (no inline JS/CSS), cross-origin POSTs rejected, non-root distroless image |
| Observability | JSON logs with request IDs; Sentry via `SENTRY_DSN`; OpenTelemetry traces and metrics in `TAGS=otel` builds; pprof on a private port |
| Delivery | CI on every PR; Renovate update PRs (patches automerge); tag → GitHub release binaries + multi-arch GHCR image; VPS, Compose, Kubernetes and Argo CD files in `deploy/` |

## Tasks

| | |
|---|---|
| `task dev` | live-reload dev server |
| `task test` | Go tests |
| `task check` | generated files fresh + vet + race tests (what CI runs) |
| `task e2e` | real Chrome: two live tabs, JS off, no CSP violations |
| `task diagrams` | every Mermaid diagram in the docs renders (Docker; CI runs it when Markdown changes) |
| `task sqlc` | regenerate `internal/store` after SQL changes |
| `task api` | regenerate `internal/api/oas` after editing `api/openapi.yaml` |
| `task init MODULE=…` | rename the module and delete the demos (start of a project) |
| `task strip-demos` | delete the welcome page and demos only |
| `task build` / `task docker` | release binary / image |

## Layout

```
cmd/app/              main: wiring and graceful shutdown
internal/web/         routes, handlers, middleware, SSE helper
internal/view/        templ components (pages + fragments)
internal/api/         JSON API handlers; internal/api/oas is ogen output (generated)
api/openapi.yaml      the API contract
internal/auth/        accounts, sessions, passwords, passkeys, email links, OIDC
internal/cms/         optional CMS: pages of blocks per language, revisions, publishing
internal/mail/        SMTP sender (or the log, in dev)
internal/jobs/        background job queue and schedules, stored in SQLite
internal/todo/        demo feature: rules, storage, change signals
internal/traffic/     demo feature: simulated metrics
internal/ops/         demo feature: simulated operations console
internal/arch/        layer rules + the test that enforces them
internal/db/          migrations, queries.sql, open + migrate
internal/store/       sqlc output (generated)
internal/events/      in-process pub/sub for live updates
assets/               embedded static files (htmx vendored here)
styles/theme.css      the theme: every colour, font, radius and shadow
styles/ui.css         the UI kit's component styles (internal/ui)
e2e/                  browser tests: smoke.mjs (any app), auth.mjs (passkeys), demos.mjs, pages.mjs and a11y.mjs (every page, both themes)
deploy/               systemd + Caddy, Compose, Kubernetes (kustomize), Argo CD
docs/                 architecture, deploy, delivery, performance, accessibility and language guides
.claude/              agent skills, reviewer subagent, permissions
```

## Docs

- [Architecture](docs/architecture.md): diagrams, request flow, invariants, and where it stops scaling
- [Deploying](docs/deploy.md): VPS + binary (with costs), Docker Compose, Kubernetes, backups
- [Moving to Postgres](docs/postgres.md): when to, what changes, migrating data, a high-availability setup
- [Delivery](docs/delivery.md): idea → PR → tag → release → deploy, Argo CD, migrations, rollback
- [Performance](docs/performance.md): measured throughput, render cost, payload and memory
- [Identity](docs/identity.md): sign-in methods, sessions, OIDC setup, and what's deliberately left out
- [Observability](docs/observability.md): logs, Sentry, OpenTelemetry, pprof; Elastic, Datadog and Grafana recipes
- [Languages](docs/i18n.md): translating text, the language picker, right-to-left layout and the pretend test languages
- [Agent guide](AGENTS.md): rules for Claude, Codex and other coding agents
