# ==========================================
# Stage 1: Build Environment
# ==========================================
FROM golang:1.27-alpine AS builder
WORKDIR /build

COPY go.mod ./
# The gateway has no third-party dependencies — everything it needs is in the
# standard library — so there is no go.sum and nothing to download. That is a
# deliberate property for a process that handles credentials and plaintext:
# the supply chain is Go itself.
RUN go mod download

COPY cmd/ ./cmd/
COPY internal/ ./internal/

ARG VERSION=dev

RUN CGO_ENABLED=0 GOOS=linux go build \
        -trimpath \
        -ldflags="-s -w -X main.version=${VERSION}" \
        -o /out/gateway ./cmd/gateway

RUN go vet ./... && go test ./...

# ==========================================
# Stage 2: Minimal Production Runtime
# ==========================================
FROM alpine:3.22 AS runtime

# ca-certificates is required: this is the one container on the workstation
# that opens a TLS connection to the public internet.
#
# podman-remote lets the gateway spawn the Filesystem MCP server as a sibling
# container over the rootless Podman socket. Drop it — and the socket mount in
# the compose file — if the MCP server is run as a plain binary instead.
RUN apk add --no-cache ca-certificates wget podman-remote \
    && addgroup -g 10002 -S gateway \
    && adduser  -u 10002 -S -G gateway gateway

COPY --from=builder /out/gateway /usr/local/bin/gateway

USER gateway:gateway

# --- Network boundary -------------------------------------------------------
# Loopback only. Caddy terminates TLS 1.3 and enforces mTLS in front of this;
# a gateway reachable directly would be an unauthenticated credential injector.
ENV LISTEN_ADDR="127.0.0.1:8080"

# --- Tokenization -----------------------------------------------------------
ENV HASHER_ENDPOINT="http://127.0.0.1:8081/v1"
# "enforce" refuses to send anything off-host that llm-hasher has not scrubbed.
ENV TOKENIZATION_MODE="enforce"

# --- Routing ----------------------------------------------------------------
# A model matching one of these prefixes leaves the host; everything else is
# served by the on-host daemon and never touches the network.
ENV CLOUD_MODEL_PREFIXES="claude-"
ENV LOCAL_BASE_URL="http://127.0.0.1:11434/v1"

# --- Credentials ------------------------------------------------------------
# systemd LoadCredential=, a 0600 file, or a local secret store:
#   file:/run/credentials/anthropic.key
#   http://127.0.0.1:3000/v1/secret/anthropic   (Databunker or similar)
# Never an env: reference in production — /proc and `podman inspect` expose it.
ENV CLOUD_CREDENTIAL_REF="file:/run/credentials/anthropic.key"

# --- Tools ------------------------------------------------------------------
# The MCP server manifest. Without it the model is offered no tools.
ENV MCP_CONFIG="/etc/sovereign-gateway/mcp.json"
ENV MAX_TOOL_ITERATIONS="8"

# A long completion streams for minutes, so the deadlines are generous.
ENV UPSTREAM_TIMEOUT="10m"
ENV REQUEST_TIMEOUT="15m"
ENV MAX_BODY_BYTES="33554432"
ENV LOG_LEVEL="info"

EXPOSE 8080

HEALTHCHECK --interval=30s --timeout=5s --start-period=10s --retries=3 \
    CMD wget --quiet --tries=1 --spider http://127.0.0.1:8080/healthz || exit 1

ENTRYPOINT ["/usr/local/bin/gateway"]
