# From idea to production

How a change travels, and what checks it on the way. It's built for one to a handful of developers and scales
to a team without changing shape.

```mermaid
flowchart LR
    idea["Idea / issue"] --> branch["Branch + task dev"]
    branch --> pr["Pull request"]
    pr -->|"ci: task check + task e2e"| main["main"]
    main -->|"git tag v1.2.3"| release["release workflow"]
    release --> bin["GitHub release<br/>linux amd64 + arm64 binaries"]
    release --> img["ghcr.io image<br/>amd64 + arm64"]
    bin --> vps["VPS<br/>deploy/vps/deploy.sh"]
    img --> compose["Compose<br/>bump TAG"]
    img --> gitops["prod overlay<br/>bump newTag"]
    gitops --> argo["Argo CD syncs the cluster"]
```

## 1. Design

- Write the issue as an outcome you can check: "two tabs see a new todo within a second", not "add SSE".
- For UI, sketch in the real stack: a `.templ` file with hard-coded data renders in `task dev` within a second
  of saving, so it's faster than a design tool and you keep the result.
- For an API, write `api/openapi.yaml` first and agree on it. `task api` turns it into routing, validation and
  a typed client, and the compiler lists the handlers still to write.

## 2. Develop

- **Trunk-based.** Short branches off `main`, merged within a day or two. No `develop` or release branches.
- `task dev` reloads on every `.go`, `.templ` and `.css` save. `task test` takes seconds.
- Agents follow [AGENTS.md](../AGENTS.md); the `ghost-feature` skill walks through a new feature end to end.

## 3. Check: every pull request

[`.github/workflows/ci.yml`](../.github/workflows/ci.yml) runs:

1. `task check`: generated code (templ, ogen, sqlc, CSS) matches its sources, `go vet` is clean, tests pass
   with `-race`, and `internal/arch` confirms nothing crossed a layer.
2. `task e2e`: real Chrome, two live tabs, JavaScript off, no console errors or CSP violations.

Protect `main` so these must pass before a merge. Squash-merge, so each PR is one revertable commit.

## 4. Release: tag it

```sh
git tag v1.2.3 && git push origin v1.2.3
```

[`.github/workflows/release.yml`](../.github/workflows/release.yml) re-runs `task check`, then publishes:

- a GitHub release with `app-linux-amd64`, `app-linux-arm64` and `SHA256SUMS`, with notes generated from PR
  titles;
- `ghcr.io/<owner>/<repo>:1.2.3`, `:1.2` and `:latest` for amd64 and arm64. The build cross-compiles instead
  of emulating, so both architectures take about as long as one.

Use [semantic versions](https://semver.org): bump the minor for features, the patch for fixes. Each build
reports its version in the logs and at `GET /api/v1/status`.

## 5. Deploy

| Target | How | Rollback |
|---|---|---|
| VPS + binary | `deploy/vps/deploy.sh you@host`, from a checkout of the tag | Automatic if unhealthy; otherwise re-run the script from the previous tag |
| Compose | Set `TAG=1.2.3` in `.env`, then `docker compose up -d` | Set the old tag and run it again |
| Kubernetes + Argo CD | Change `newTag` in `deploy/k8s/overlays/prod`, merge | Revert that commit |

Start with the VPS, or Compose if you already run containers. Move to GitOps when a cluster already exists or
several people deploy.

### Argo CD

Argo CD watches a path in Git and makes the cluster match it. Nothing in CI needs cluster credentials, and the
Git log records every deploy.

```sh
kubectl apply -n argocd -f deploy/argocd/application.yaml
```

[`deploy/argocd/application.yaml`](../deploy/argocd/application.yaml) points at `deploy/k8s/overlays/prod` on
`main`, with automated sync, pruning and self-heal. To promote a release, bump the image tag in that overlay:

```sh
cd deploy/k8s/overlays/prod && kustomize edit set image app=ghcr.io/you/your-app:1.2.3
git commit -am "deploy 1.2.3" && git push       # or open a PR for a reviewed deploy
```

To automate the bump, add a job to the release workflow that runs the same command and opens a PR, or install
[Argo CD Image Updater](https://argocd-image-updater.readthedocs.io) to watch the registry.

**Staging.** Copy `overlays/prod` to `overlays/staging` (its own namespace and host), add a second Application,
and promote by bumping the tag in staging, then prod. For a VPS, a second small box and a second
`deploy.sh` target do the same job.

## Diagrams

Docs use [Mermaid](https://mermaid.js.org), which GitHub renders, but only if the diagram parses. `task diagrams`
renders every one with mermaid-cli in Docker and fails on a broken diagram. CI runs it whenever Markdown changes.

## Dependency updates (Renovate)

[`renovate.json`](../renovate.json) opens update PRs every Monday morning. To turn it on, install the
[Renovate GitHub App](https://github.com/apps/renovate) on the repository; it reads the config from there.

- **What it watches:** Go modules (including the `tool` lines for templ and ogen), GitHub Actions, Docker base
  images, the Compose proxy image, Playwright for the e2e tests, plus pins it couldn't otherwise see: Tailwind
  (Taskfile and Dockerfile, updated together), sqlc, htmx and the Litestream tag in the docs.
- **Grouping:** one PR each for GitHub Actions, non-major Go modules and Docker images, so a quiet week is a
  handful of PRs, not dozens.
- **Automerge:** patch updates merge themselves once `check` is green (the `main` ruleset still applies). Minor and
  major updates wait for you.
- **htmx is vendored**, so Renovate can only change `HTMX_VERSION`. Its PR fails CI on purpose until you run
  `task vendor` on the branch and push the downloaded files. htmx 5 is held back until you choose to move.

## Database migrations

Migrations run at start-up, before the server listens, and a failed migration stops the start. With one
instance there is no window where old and new code share the database, but a rollback runs the old binary on
the new schema. So make each release's migration work with the previous release's code:

- **Add** columns and tables freely (nullable, or with defaults).
- **Rename or drop** in two releases: first stop using the old name (expand), then remove it once nothing reads
  it (contract).
- **Back up** before a release with a risky migration: check Litestream is current, or take a `sqlite3 … ".backup …"` snapshot.

## Rollback, in short

1. Redeploy the previous tag (table above). Binaries and images are immutable, so the old one is exactly what
   ran before.
2. If a migration broke data, restore the backup taken before the release, then redeploy.
