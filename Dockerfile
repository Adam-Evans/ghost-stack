# syntax=docker/dockerfile:1
# The build stage runs on the builder's own platform and cross-compiles, so
# multi-arch images build at native speed with no QEMU emulation.
FROM --platform=$BUILDPLATFORM golang:1.26 AS build
ARG BUILDARCH
ARG TARGETOS=linux
ARG TARGETARCH
ARG TAILWIND_VERSION=v4.3.5
ARG VERSION=dev
# TAGS=otel compiles in OpenTelemetry (about 11 MB more); see docs/observability.md.
ARG TAGS=
WORKDIR /src

RUN arch=$([ "$BUILDARCH" = arm64 ] && echo arm64 || echo x64) && \
    curl -sSfL -o /usr/local/bin/tailwindcss \
      "https://github.com/tailwindlabs/tailwindcss/releases/download/${TAILWIND_VERSION}/tailwindcss-linux-${arch}" && \
    chmod +x /usr/local/bin/tailwindcss

COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod go mod download

COPY . .
RUN --mount=type=cache,target=/go/pkg/mod --mount=type=cache,target=/root/.cache/go-build \
    tailwindcss -i styles/app.css -o assets/css/app.css --minify && \
    go tool templ generate && \
    CGO_ENABLED=0 GOOS=$TARGETOS GOARCH=$TARGETARCH \
      go build -trimpath -tags "${TAGS}" -ldflags="-s -w -X main.version=${VERSION}" -o /out/app ./cmd/app && \
    mkdir -p /out/data

# distroless/static: no shell, no package manager, runs as uid 65532.
FROM gcr.io/distroless/static-debian12:nonroot AS app
COPY --from=build /out/app /app
COPY --from=build --chown=nonroot:nonroot /out/data /data
ENV ADDR=:8080 DB_PATH=/data/app.db
EXPOSE 8080
VOLUME /data
HEALTHCHECK --interval=30s --timeout=5s --start-period=5s CMD ["/app", "healthcheck"]
ENTRYPOINT ["/app"]

# docker build --target litestream: the app plus continuous backups. Litestream
# restores an empty volume, then runs the app as its child and replicates every
# write. It adds 52 MB, so it's a separate image rather than part of every build.
FROM litestream/litestream:0.5.20 AS litestream-bin
FROM app AS litestream
COPY --from=litestream-bin /usr/local/bin/litestream /litestream
COPY deploy/litestream.yml /etc/litestream.yml
ENTRYPOINT ["/litestream", "replicate", "-config", "/etc/litestream.yml", "-exec", "/app"]

# The default target: the plain app.
FROM app
