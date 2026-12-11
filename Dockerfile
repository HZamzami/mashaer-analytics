# syntax=docker/dockerfile:1
# Kidana Mashaer dashboard. `just up` builds and runs this via compose.yaml.

# ---------------------------------------------------------------- build
FROM golang:1.27 AS build
WORKDIR /src

# Standalone Tailwind CLI, checksum-verified (same pin as the Makefile).
ARG TARGETARCH
ARG TAILWIND_VERSION=v4.1.11
RUN set -eux; \
    case "${TARGETARCH:-$(dpkg --print-architecture)}" in \
      amd64) f=tailwindcss-linux-x64;   sum=64805b84af4292e043ea6f86d242f191c0ac75359c1a498455dfe6c642afdbab ;; \
      arm64) f=tailwindcss-linux-arm64; sum=0409aa4222969f47fa6f4160fe5387e79bf7269e7afe0e8b22f7532c98e1d314 ;; \
      *) echo "unsupported architecture" >&2; exit 1 ;; \
    esac; \
    curl -fsSL -o /usr/local/bin/tailwindcss "https://github.com/tailwindlabs/tailwindcss/releases/download/${TAILWIND_VERSION}/${f}"; \
    echo "${sum}  /usr/local/bin/tailwindcss" | sha256sum -c -; \
    chmod +x /usr/local/bin/tailwindcss

# Modules + the templ CLI at the version go.mod pins.
COPY go.mod go.sum ./
RUN --mount=type=cache,target=/go/pkg/mod \
    go mod download && \
    go install "github.com/a-h/templ/cmd/templ@$(go list -m -f '{{.Version}}' github.com/a-h/templ)"

COPY . .
# Regenerate templates and CSS so the image never ships stale output, even if
# `make generate` wasn't run after an edit.
RUN templ generate && \
    tailwindcss -i web/static/css/build.css -o web/static/css/app.min.css --minify
RUN --mount=type=cache,target=/go/pkg/mod \
    --mount=type=cache,target=/root/.cache/go-build \
    CGO_ENABLED=0 go build -trimpath -ldflags="-s -w" -o /out/server ./cmd/server

# ---------------------------------------------------------------- runtime
# Debian rather than distroless: PDF reports need Chromium (go-rod).
FROM debian:trixie-slim
RUN apt-get update && \
    apt-get install -y --no-install-recommends chromium ca-certificates fonts-dejavu-core tzdata && \
    rm -rf /var/lib/apt/lists/*
RUN useradd --system --uid 10001 --create-home --home-dir /app app && \
    mkdir -p /app/data && chown app:app /app/data
WORKDIR /app
COPY --from=build /out/server /usr/local/bin/server
USER app
# go-rod adds --no-sandbox itself when it sees /.dockerenv.
ENV ADDR=:8080 \
    DB_PATH=/app/data/mashaer.db \
    SEED_XLSX=/app/seed.xlsx \
    CHROME_BIN=/usr/bin/chromium \
    TZ=Asia/Riyadh
EXPOSE 8080
VOLUME /app/data
ENTRYPOINT ["server"]
