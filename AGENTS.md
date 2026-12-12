# Agent guide

This is a GHOST app: **G**o · **H**TMX · **O**ne binary · **S**QLite · **T**empl + Tailwind. The server
renders HTML and the browser swaps it in. Read [docs/architecture.md](docs/architecture.md) before changing
structure, and [docs/deploy.md](docs/deploy.md) before touching release or ops.

## Commands

| Task | Command |
|---|---|
| Dev server with live reload | `task dev` → http://localhost:7331 |
| Tests (fast) | `task test` |
| Everything CI checks | `task check` |
| Browser smoke test (real Chrome, JS on and off) | `task e2e` |
| Accessibility (WCAG 2.2 AA, axe-core plus our own checks) | `e2e/a11y.mjs`, rules in `docs/accessibility.md` |
| Mermaid diagrams in docs render (needs Docker) | `task diagrams` |
| Regenerate templ | `task gen` (runs automatically in `dev`, `build`, `check`) |
| Regenerate SQL code | `task sqlc` after editing migrations or `queries.sql` |
| Regenerate the API | `task api` after editing `api/openapi.yaml` |
| Release binary / image | `task build` / `task docker` (add `TAGS=otel` for OpenTelemetry) |

## Where things go

| Change | Files |
|---|---|
| Feature rules | `internal/<feature>/` shaped like `internal/todo` (a `Store` interface, fake-based unit tests), and registered in `internal/arch/arch.go` |
| Schema | new `internal/db/migrations/0000N_name.sql` (goose `-- +goose Up/Down`) |
| Query | `internal/db/queries.sql`, then `task sqlc` |
| Route | `internal/web/server.go` (`mux.HandleFunc("METHOD /path/{id}", ...)`) |
| Handler | `internal/web/<feature>.go` |
| UI | `internal/view/<feature>.templ` |
| Live updates | the feature publishes; the handler streams with `stream()` (push) or polls with `hx-ptag` (see `/traffic`) |
| JSON endpoint | `api/openapi.yaml` first, then `task api`, then implement the new `oas.Handler` method in `internal/api/<feature>.go` |
| Background work | register with `jobs.Handle(queue, "feature.kind", fn)` where the feature is built, and enqueue with `queue.Enqueue` (`jobs.Tx(tx)` to tie it to a transaction); recurring work with `queue.Every`. Handlers may run twice, so make them safe to repeat |
| Errors and notices | `http.NotFound(w, r)` and `s.fail(w, r, err)` are restyled into the app's error page (htmx requests get an alert in `#flash`). For "Saved." style notices, `setFlash(w, msg)` before the 303 |
| Signed-in pages | wrap the handler in `s.requireUser(...)`; read the user with `currentUser(r.Context())`, and scope every query by its ID |
| htmx version | `HTMX_VERSION` in `Taskfile.yml`, then `task vendor` (a test fails if they disagree) |
| Look and feel | `styles/theme.css`: every colour, font, radius and shadow, for dark and light. Change it to restyle everything |
| Words people read | `i18n.T(ctx, "English text")` in templates, including `aria-label`s; the translation in every `internal/i18n/locales/*.json` but `en.json` (a test fails otherwise). Numbers, money and dates through `i18n.Number`/`Money`/`Date`. Logical sides only (`ms-`, `pe-`, `text-start`). See `docs/i18n.md` |
| Components | `internal/ui` (templ), styled in `styles/ui.css` from the theme tokens only. Browse them at `/ui`; build pages from them rather than raw classes. Colour classes must name a token: Tailwind's palette is off, and `internal/ui/palette_test.go` rejects raw or arbitrary colours |

Adding a feature end to end is covered step by step in the `ghost-feature` skill (`.claude/skills/ghost-feature`).

## How work flows

1. **Issue first.** Use a template in `.github/ISSUE_TEMPLATE/` and give it an `area:*` and a `type:*` label.
   Ideas nobody asked for become `parking-lot` issues, not extra work in the current change.
2. **Branch** as `<type>/<issue>-<slug>`, e.g. `feature/12-background-jobs`.
3. **PR** using the template, with `Closes #<issue>`. `main` is protected: changes land only through a PR,
   with the `check` CI job green, and are squash-merged.

## Rules

1. **Works without JavaScript.** Every action is a real form or link. htmx attributes go on top. Non-htmx POSTs
   end in `303` to a page; invalid input returns `422` and the form with its message.
2. **Write htmx 4, not htmx 2.** Inheritance is explicit (`hx-target:inherited`), events use colons
   (`htmx:after:swap`), use `<hx-partial>` for multi-region updates, and every status swaps except 204/304. Read
   the `htmx-guidance` skill first: most htmx examples online are htmx 2.
3. **Strict CSP.** No inline `<script>`, no `style=` attributes, no `hx-on`, no `js:` values or trigger filters.
   Put behaviour in a vendored or same-origin file. If you truly need eval-style htmx, add the `hx-csp`
   extension rather than loosening the policy.
4. **Native HTML before JS.** Use `<dialog>`, `popover`, `<details>`, `commandfor`/`command` invokers and CSS.
   No frontend framework and no Alpine unless the owner asks.
5. **SQL in `.sql` files only; API shapes in `api/openapi.yaml` only.** Never hand-edit `internal/store`,
   `internal/api/oas` or `*_templ.go`. Commit generated files with their sources.
6. **Respect the layers in `internal/arch`.** Handlers call feature packages, never `internal/store` or
   `database/sql`. Views render what they're given. A new package needs an entry in `arch.Layers`, or
   `task check` fails. Change the table on purpose, with a reason; never just to get a build through.
7. **Events carry no data.** Publish a topic and subscribers re-read. Don't put rows in events.
8. **The stdlib comes first.** Justify any new dependency in the PR.
9. **Comment why, not what.** Doc comments on exported names; other comments only for invariants, workarounds
   and protocol quirks.

## Done means proven

A change is finished when `task check` and `task e2e` both pass and the behaviour has been seen working.
Compiling is not proof. For UI, check it with JS on and off. For anything live, check it with two tabs open.
