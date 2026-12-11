# Deploying

A release is one static binary (about 13 MB) or a distroless image (about 14 MB, amd64 and arm64). It needs a
writable folder for the SQLite file and nothing else. Pick the simplest option that fits:

| | Best for | Moving parts | Rough monthly cost (Dec 2026) |
|---|---|---|---|
| [1. VPS + binary](#1-a-vps-running-the-binary) | most apps; the default | systemd + Caddy | €4–7 |
| [2. VPS + Docker Compose](#2-docker-compose) | you already run containers | Docker + Caddy container | €4–7 |
| [3. Kubernetes](#3-kubernetes) | your company already has a cluster | Deployment + PVC + Ingress, Argo CD | $10–25 managed, or free on an existing cluster |

Every option runs **one instance**: the event broker lives in memory and SQLite has one writer. One small VPS
serves a lot of traffic with this stack (see [performance.md](performance.md)); to grow past it, see "Where it
stops scaling" in [architecture.md](architecture.md).

| Setting | Default | Notes |
|---|---|---|
| `ADDR` | `:8080` | Listen address |
| `DB_PATH` | `data/app.db` (`/data/app.db` in the image) | The folder is created if missing. Put it on persistent storage. |
| `DEV` | unset | `true` serves assets from disk and logs as text. Never set it in production. |
| `APP_ENV` | `production` | Names the environment in Sentry and traces |
| `SENTRY_DSN` | unset | Report 500s and panics to Sentry ([observability.md](observability.md)) |
| `OTEL_EXPORTER_OTLP_ENDPOINT` | unset | Send traces and metrics; needs a `TAGS=otel` build |
| `DEBUG_ADDR` | unset | Serve pprof here; keep it private |
| `BASE_URL` | `http://localhost:8080` | **Set it in production.** The public origin, e.g. `https://app.example.com`. Passkeys are bound to its host, and emailed links point to it. |
| `TRUST_PROXY` | unset | `true` behind Caddy, nginx or an ingress, so sign-in rate limits count real client addresses rather than the proxy's |
| `SMTP_URL`, `MAIL_FROM` | unset | Send emailed sign-in links. Without them, links are logged in dev and switched off in production. |
| `OIDC_ISSUER`, `OIDC_CLIENT_ID`, `OIDC_CLIENT_SECRET`, `OIDC_NAME` | unset | Add "Sign in with …" for any OpenID Connect provider ([identity.md](identity.md)) |

- **Health:** `GET /healthz` returns `200 ok` when the database answers. `app healthcheck` runs the same check
  from inside a container with no shell or curl.
- **Version:** builds are stamped from `git describe` (`-X main.version`); it's logged at start and returned by
  `GET /api/v1/status`.
- **Shutdown:** on `SIGTERM` the server closes SSE streams and drains other requests for up to 10 s.
- **Proxies and SSE:** live updates are long-lived `text/event-stream` responses. The server pings every 25 s
  and sends `X-Accel-Buffering: no`. Caddy, Traefik and ingress-nginx pass them through as they are.
- **Compression:** the app gzips its own responses, SSE included, so don't add compression at the proxy.

---

## 1. A VPS running the binary

The cheapest and simplest option, with the fewest parts to break: one Linux box, systemd keeps the process up,
Caddy terminates TLS with automatic Let's Encrypt certificates.

**Where.** Any provider with a 1–2 vCPU, 1–4 GB box will do. Prices are estimates from December 2026; check the
provider before buying.

| Provider | Plan | Approx. price | Notes |
|---|---|---|---|
| Hetzner (EU, US, SG) | CX23: 2 vCPU, 4 GB, 40 GB | €5.49–5.99/mo | Best value; ARM CAX11 about the same. Prices rose in April and June 2026. |
| DigitalOcean | Basic droplet: 1 vCPU, 512 MB–1 GB | $4–6/mo | Easy UI, many regions |
| Vultr | Cloud Compute: 1 vCPU, 0.5–1 GB | $2.50–6/mo | Cheapest tier is IPv6-only in some regions; IPv4 may cost extra |

Sources: [Hetzner pricing (devshot)](https://devshot.co/blog/hetzner-cloud-pricing),
[CX22→CX23 2026 (cloudhim)](https://www.cloudhim.com/pricing-costs/hetzner-cx22-pricing-2026),
[DigitalOcean vs Vultr 2026 (DEV)](https://dev.to/kimcomplete/cheap-vps-in-2026-digitalocean-and-vultr-compared-with-our-value-picks-340j),
[DigitalOcean droplets (vpssos)](https://vpssos.com/digitalocean-vps-pricing/).

**Why it's cost-effective.** The app idles at a few MB of RAM, so a 512 MB box runs it. You pay for backups and
a domain, and that's the bill. Managed platforms charge per instance, per GB of volume, and for egress; the
VPS bundles all three.

**Set up once** (Debian or Ubuntu, as a sudo user):

```sh
sudo apt install -y caddy
sudo cp Caddyfile /etc/caddy/Caddyfile   # from deploy/vps/, with your domain in it
sudo systemctl reload caddy
```

Point your domain's A/AAAA records at the box first, so Caddy can get a certificate.

**Deploy** from your machine:

```sh
deploy/vps/deploy.sh you@your-server        # add arm64 for ARM boxes
```

The script builds for Linux, uploads the binary beside the live one, installs
[`deploy/vps/app.service`](../deploy/vps/app.service), swaps the binary, restarts, and puts the previous binary
back if `/healthz` doesn't answer within 10 s. The unit runs the app as a throwaway user that can write only
`/var/lib/app`.

Restarting drops open SSE connections for about a second; `hx-sse` reconnects by itself.

## 2. Docker Compose

[`deploy/compose/compose.yaml`](../deploy/compose/compose.yaml) runs the image with a read-only filesystem,
all capabilities dropped and a named volume for `/data`, plus Caddy for TLS.

```sh
cd deploy/compose
printf 'DOMAIN=app.example.com\nIMAGE=ghcr.io/you/your-app\nTAG=1.2.3\n' > .env
docker compose up -d
docker compose ps        # app shows "healthy" once /healthz answers
```

To upgrade, change `TAG` and run `docker compose up -d` again. Images come from the release workflow
([delivery.md](delivery.md)), or build one locally with `task docker`.

## 3. Kubernetes

[`deploy/k8s`](../deploy/k8s) is a kustomize base plus a `prod` overlay:

- **Deployment** with `replicas: 1` and `strategy: Recreate`, because the old pod must release the volume and
  stop writing before the new one starts. It runs as non-root with a read-only root filesystem and no
  capabilities, with readiness and liveness probes on `/healthz`.
- **PersistentVolumeClaim** (1 Gi, `ReadWriteOnce`) for the database.
- **Service** and an **Ingress** (any controller; swap for a Gateway API `HTTPRoute` if your cluster uses one).

```sh
kubectl apply -k deploy/k8s/overlays/prod
kubectl -n app rollout status deploy/app
```

Set your host in the overlay's Ingress patch and your image in its `images:` block. For GitOps with Argo CD,
see [delivery.md](delivery.md#argo-cd).

**Cost.** On a cluster you already have, it costs a pod's worth of resources (50m CPU and 64 Mi requested).
A dedicated cluster just for this costs more than a VPS and adds nothing for a single-instance app:
DigitalOcean's control plane is free (or $40/mo for high availability) plus about $12/mo per node, and
Hetzner has no managed Kubernetes. Sources:
[DigitalOcean Kubernetes pricing](https://docs.digitalocean.com/products/kubernetes/details/pricing),
[managed Kubernetes compared 2026](https://k8s-pricing.pages.dev/blog/managed-kubernetes-pricing-compared-2026/).

*Verified for this template: the image builds for amd64 and arm64 and reports healthy; the Compose app runs
healthy read-only; the kustomize output passes `kubeconform -strict` and the Argo CD Application passes against
its CRD schema; the release workflow passes actionlint. Not yet applied to a live cluster.*

## Backups

SQLite is a file, so copying it is the backup, but copy it safely while it's live:

- **Continuous:** [Litestream](https://litestream.io) streams the WAL to S3-compatible storage (Hetzner Object
  Storage, Cloudflare R2, Backblaze B2). On a VPS run it as its own systemd service; in Compose or Kubernetes,
  as a sidecar on the same volume.
- **Snapshot:** `sqlite3 /var/lib/app/app.db ".backup /backups/app-$(date +%F).db"` is safe while the app is
  running. Don't `cp` a live WAL database.

Test a restore before you need one.

## Release checklist

1. `task check` and `task e2e` pass (CI runs both on every PR).
2. The tag's release workflow is green: binaries attached, image pushed.
3. `DEV` is unset in production.
4. The data folder is on a volume and backups are running.
5. `/healthz` is wired to the platform's health check.
