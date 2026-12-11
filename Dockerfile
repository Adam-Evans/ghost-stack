# syntax=docker/dockerfile:1
FROM golang:1.26 AS build
ARG TARGETARCH
ARG TAILWIND_VERSION=v4.3.5
WORKDIR /src

RUN arch=$([ "$TARGETARCH" = arm64 ] && echo arm64 || echo x64) && \
    curl -sSfL -o /usr/local/bin/tailwindcss \
      "https://github.com/tailwindlabs/tailwindcss/releases/download/${TAILWIND_VERSION}/tailwindcss-linux-${arch}" && \
    chmod +x /usr/local/bin/tailwindcss

COPY go.mod go.sum ./
RUN go mod download

COPY . .
RUN tailwindcss -i styles/app.css -o assets/css/app.css --minify && \
    go tool templ generate && \
    CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/app ./cmd/app && \
    mkdir -p /out/data

# distroless/static: no shell, no package manager, runs as uid 65532.
FROM gcr.io/distroless/static-debian12:nonroot
COPY --from=build /out/app /app
COPY --from=build --chown=nonroot:nonroot /out/data /data
ENV ADDR=:8080 DB_PATH=/data/app.db
EXPOSE 8080
VOLUME /data
ENTRYPOINT ["/app"]
