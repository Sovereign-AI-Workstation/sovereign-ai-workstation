# ==========================================
# Stage 1: Build Environment
# ==========================================
FROM golang:1.27-alpine AS builder
WORKDIR /build

# Module files first so the dependency layer is cached independently of source
# edits. modernc.org/sqlite is pure Go, which is what keeps CGO off below.
COPY go.mod go.sum ./
RUN go mod download

COPY cmd/ ./cmd/
COPY internal/ ./internal/

ARG VERSION=dev

# CGO_ENABLED=0 produces a fully static binary: no libc to keep patched inside
# the runtime image, and nothing to break when Alpine's musl version moves.
# -trimpath keeps build-host paths out of the binary, which would otherwise
# leak the developer's directory layout into a security component's stack traces.
RUN CGO_ENABLED=0 GOOS=linux go build \
        -trimpath \
        -ldflags="-s -w -X main.version=${VERSION}" \
        -o /out/llm-hasher ./cmd/llm-hasher

# Fail the build, not the deployment, if a test regresses.
RUN go vet ./... && go test ./...

# ==========================================
# Stage 2: Minimal Production Runtime
# ==========================================
FROM alpine:3.22 AS runtime

# wget backs the HEALTHCHECK below; ca-certificates is only needed if
# PRESIDIO_URL is ever pointed at an HTTPS endpoint behind Caddy.
RUN apk add --no-cache ca-certificates wget \
    && addgroup -g 10001 -S hasher \
    && adduser  -u 10001 -S -G hasher hasher \
    && mkdir -p /var/lib/llm-hasher \
    && chown -R hasher:hasher /var/lib/llm-hasher \
    && chmod 700 /var/lib/llm-hasher

COPY --from=builder /out/llm-hasher /usr/local/bin/llm-hasher

# UID 10001 maps cleanly into a rootless Podman user namespace and is outside
# the range any host account occupies.
USER hasher:hasher

# The vault and its keys live here. Mount a named volume or a host directory on
# the SATA sandbox SSD; without one, every restart orphans the mappings.
VOLUME ["/var/lib/llm-hasher"]

# --- Network boundary -------------------------------------------------------
# Loopback only. Callers POST raw plaintext to this port, so it must never be
# published to a host interface — the process refuses a non-loopback bind
# unless ALLOW_NON_LOOPBACK is set explicitly.
ENV LISTEN_ADDR="127.0.0.1:8081"

# --- Vault ------------------------------------------------------------------
ENV VAULT_PATH="/var/lib/llm-hasher/vault.db"
# Mappings evaporate 24h after last use, so a closed session stops being
# reversible even if the file is later stolen.
ENV MAPPING_TTL="24h"
ENV PURGE_INTERVAL="10m"
# VAULT_KEY / TOKEN_SECRET are deliberately unset: on first boot the process
# generates them into the volume at 0600. Supply them from Databunker instead
# to keep the keys off the container filesystem entirely.

# --- Detection --------------------------------------------------------------
# Empty means regex-only, which cannot see names, organisations or locations.
# Point this at the Presidio Analyzer container to close that gap.
ENV PRESIDIO_URL=""
# "true" refuses to start while PRESIDIO_URL is empty. A configured Presidio
# that is down always fails tokenize and /readyz, whatever this says.
ENV PRESIDIO_REQUIRED="false"
ENV MIN_SCORE="0.4"

# --- Token shape ------------------------------------------------------------
# "preserving" keeps the character classes of the original so the model retains
# its syntactic footing; "marked" emits an obvious <TYPE_hash> for auditing.
ENV TOKEN_STYLE="preserving"

ENV MAX_BODY_BYTES="16777216"
ENV LOG_LEVEL="info"

EXPOSE 8081

HEALTHCHECK --interval=30s --timeout=5s --start-period=5s --retries=3 \
    CMD wget --quiet --tries=1 --spider http://127.0.0.1:8081/healthz || exit 1

ENTRYPOINT ["/usr/local/bin/llm-hasher"]
