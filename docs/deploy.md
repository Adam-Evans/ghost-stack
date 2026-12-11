# Deploying

A release is one static binary (about 11 MB) or a distroless image (about 14 MB). It needs a writable folder
for the SQLite file and nothing else.

| Setting | Default | Notes |
|---|---|---|
| `ADDR` | `:8080` | Listen address |
| `DB_PATH` | `data/app.db` (`/data/app.db` in the image) | The folder is created if missing. Put it on persistent storage. |
| `DEV` | unset | `true` serves assets from disk and logs as text. Never set it in production. |

Health check: `GET /healthz` returns `200 ok` when the database answers.
Shutdown: on `SIGTERM` the server closes SSE streams and drains other requests for up to 10 s.

**Run one instance.** The event broker lives in memory and SQLite has a single writer. To run more, see
"Where it stops scaling" in [architecture.md](architecture.md).

**Proxies and SSE.** Live updates use long-lived `text/event-stream` responses. The server pings every 25 s and
sends `X-Accel-Buffering: no`. Make sure your proxy doesn't buffer or time out those responses (see each option
below).

---

## 1. Docker, anywhere

```sh
task docker                       # builds image "ghost-app"
docker run -d --name app -p 8080:8080 -v app-data:/data --restart unless-stopped ghost-app
curl localhost:8080/healthz
```

The image runs as a non-root user (uid 65532) and has no shell. Its `/data` folder is owned by that user, and
the named volume keeps the database across upgrades.

*Verified: built and health-checked locally (Docker 28).*

## 2. Fly.io

```sh
fly launch --no-deploy            # pick a name and region; say no to databases
fly volumes create data --size 1  # same region as the app
```

Add to `fly.toml`:

```toml
[mounts]
  source = "data"
  destination = "/data"

[http_service]
  internal_port = 8080
  force_https = true
  auto_stop_machines = "stop"
  auto_start_machines = true
  min_machines_running = 0

[[http_service.checks]]
  method = "GET"
  path = "/healthz"
  interval = "30s"
  timeout = "5s"
```

```sh
fly deploy
fly scale count 1                 # one machine: in-memory broker + one SQLite volume
```

Fly's proxy passes SSE through without buffering. A stopped machine drops open streams, and `hx-sse`
reconnects when the machine wakes.

*Not verified from this template: check against current Fly docs before relying on it.*

## 3. A VPS with systemd + Caddy

Build and copy the binary:

```sh
GOOS=linux GOARCH=amd64 task build    # or arm64
scp bin/app server:/usr/local/bin/app
```

`/etc/systemd/system/app.service`:

```ini
[Unit]
Description=GHOST app
After=network-online.target

[Service]
ExecStart=/usr/local/bin/app
Environment=ADDR=127.0.0.1:8080
Environment=DB_PATH=/var/lib/app/app.db
DynamicUser=yes
StateDirectory=app
Restart=on-failure
NoNewPrivileges=yes
ProtectSystem=strict
ProtectHome=yes

[Install]
WantedBy=multi-user.target
```

`/etc/caddy/Caddyfile` (Caddy gets the TLS certificate and handles compression):

```caddyfile
example.com {
    encode zstd gzip
    reverse_proxy 127.0.0.1:8080
}
```

Caddy flushes `text/event-stream` responses straight away, so SSE needs no extra settings.

```sh
sudo systemctl daemon-reload && sudo systemctl enable --now app
sudo systemctl reload caddy
```

*Not verified from this template.*

## Backups

SQLite is a file, so copying it is the backup, but copy it safely while it's live:

- **Continuous:** [Litestream](https://litestream.io) streams the WAL to S3-compatible storage. On a VPS, run it
  as its own systemd service pointed at `/var/lib/app/app.db`. In containers, run it as a sidecar on the same
  volume.
- **Snapshot:** `sqlite3 /var/lib/app/app.db ".backup /backups/app-$(date +%F).db"`, which is safe while the
  app is running. Don't `cp` a live WAL database.

Test a restore before you need one.

## Release checklist

1. `task check` passes: generated files are fresh, vet is clean, and tests pass with `-race`.
2. `task e2e` passes: live tabs, no-JS mode and no CSP violations.
3. `DEV` is unset in production.
4. The data folder is on a volume and backups are running.
5. `/healthz` is wired to the platform's health check.
