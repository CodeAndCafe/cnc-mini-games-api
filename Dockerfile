# syntax=docker/dockerfile:1

# =============================================================================
# CNC Mini-Games API - Pure Go Production Dockerfile (Non-Root, Env-Only Config)
# Built via GitHub Actions CI/CD -> GHCR -> Pulled by Coolify (Sop4Banh pattern)
# =============================================================================

# ---------- Stage 1: Go Static Binary Builder ----------
FROM golang:1.26-bookworm AS builder

WORKDIR /src

# Layer A: Cache Go module downloads independently of source edits
COPY go.mod go.sum ./
RUN go mod download

# Layer B: Compile Pure Go static server binary (CGO_ENABLED=0)
COPY cmd ./cmd
COPY internal ./internal

RUN CGO_ENABLED=0 GOOS=linux go build -trimpath -ldflags="-s -w" -o /build/server ./cmd/server

# ---------- Stage 2: Minimal Non-Root Production Runtime ----------
FROM debian:bookworm-slim AS runtime

ARG CNC_RELEASE_TAG=local

LABEL org.opencontainers.image.title="cnc-mini-games-api" \
      org.opencontainers.image.description="CNC Mini-Games Pure Go API (Monopoly, Gunny II HD, UNO Studio-HD, Exploding Kittens Studio-HD)" \
      org.opencontainers.image.source="https://github.com/CodeAndCafe/cnc-mini-games-api" \
      org.opencontainers.image.version="${CNC_RELEASE_TAG}"

RUN apt-get update \
    && apt-get install -y --no-install-recommends ca-certificates tzdata curl \
    && rm -rf /var/lib/apt/lists/* \
    && groupadd --gid 10001 --system cncgames \
    && useradd --uid 10001 --gid 10001 --system --home-dir /app --no-create-home --shell /usr/sbin/nologin cncgames \
    && mkdir -p /app \
    && chown -R cncgames:cncgames /app \
    && chmod 0755 /app

COPY --from=builder --chown=root:root --chmod=0555 /build/server /usr/local/bin/server

# Only non-secret runtime mechanics; all app/DB/CORS/URL/secret config MUST come from container env vars.
ENV TZ=UTC \
    NODE_ENV=production \
    GOMEMLIMIT=512MiB \
    CNC_RELEASE_TAG="${CNC_RELEASE_TAG}"

WORKDIR /app
USER cncgames

EXPOSE 3001

HEALTHCHECK --interval=10s --timeout=5s --start-period=10s --retries=6 \
    CMD ["/usr/local/bin/server", "--healthcheck"]

ENTRYPOINT ["/usr/local/bin/server"]
