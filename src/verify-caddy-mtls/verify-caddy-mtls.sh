#!/bin/bash
# ==============================================================================
# verify-caddy-mtls.sh — read-only check of name resolution, Caddy listeners,
# TLS trust and mTLS enforcement on the Sovereign AI Workstation.
#
# Run with: sudo bash verify-caddy-mtls.sh
#   (sudo only to read the client key; the vault is mounted noexec, so `./` fails)
# Override paths with ROOT_CA, CLIENT_CERT, CLIENT_KEY.
#
# Changes nothing. Exit status is the number of failed checks (capped at 100).
# Status: shellcheck-clean, `bash -n` checked; not yet run on quantum.
# ==============================================================================

set -uo pipefail

RED='\033[0;31m'
GREEN='\033[0;32m'
YELLOW='\033[1;33m'
BLUE='\033[0;34m'
NC='\033[0m'   # reset — this used to be blue, so every line after the first stayed blue

ROOT_CA="${ROOT_CA:-/etc/step-ca/certs/root_ca.crt}"
CLIENT_CERT="${CLIENT_CERT:-/etc/step-ca/certs/client.crt}"
CLIENT_KEY="${CLIENT_KEY:-/etc/step-ca/certs/client.key}"

# Site blocks in src/caddy/Caddyfile. Kept in step with it by hand.
MTLS_SITES=(
    "gateway.sovereign.local/healthz"
    "ollama.sovereign.local/api/version"
    "openclaw.sovereign.local/"
    "presidio.sovereign.local/health"
    "databunker.sovereign.local/"
)
TLS_SITES=(
    "anythingllm.sovereign.local/"
    "modeling.sovereign.local/"
    "kroki.sovereign.local/"
    "niolesk.sovereign.local/"
)

FAILURES=0
ok()   { echo -e "  [${GREEN}OK${NC}] $*"; }
fail() { echo -e "  [${RED}FAIL${NC}] $*"; FAILURES=$((FAILURES + 1)); }
info() { echo -e "  [${YELLOW}INFO${NC}] $*"; }

# Prints "<http_status> <curl_exit>". The status is 000 when no HTTP response
# came back; the exit code says why. 6/7/28 mean the site was never reached
# (resolve, connect, timeout), which must not be mistaken for an mTLS refusal.
probe() {
    local status rc
    status="$(curl -s --noproxy '*' -o /dev/null -w '%{http_code}' --max-time 5 --cacert "$ROOT_CA" "$@" 2>/dev/null)"
    rc=$?
    echo "${status:-000} $rc"
}
unreachable() { [[ "$1" == 6 || "$1" == 7 || "$1" == 28 ]]; }

echo -e "${BLUE}=== Sovereign AI Workstation: TLS / mTLS diagnostic ===${NC}"

# 1. Name resolution -----------------------------------------------------------
echo -e "\n${YELLOW}[1] Name resolution${NC}"
for entry in "${MTLS_SITES[@]}" "${TLS_SITES[@]}"; do
    domain="${entry%%/*}"
    addr="$(getent hosts "$domain" | awk '{print $1; exit}')"
    case "$addr" in
        127.0.0.1|::1) ok "$domain -> $addr" ;;
        "")            fail "$domain does not resolve (add it to /etc/hosts)" ;;
        *)             fail "$domain -> $addr, not loopback" ;;
    esac
done

# 2. Listeners -----------------------------------------------------------------
echo -e "\n${YELLOW}[2] Listeners${NC}"
if ss -tlnH 'sport = :443' | grep -q .; then
    ok "something is listening on :443"
else
    fail "nothing listens on :443 — is Caddy running? (systemctl status caddy)"
fi
# llm-hasher and the gateway must never be reachable off-host.
for port in 8080 8081; do
    exposed="$(ss -tlnH "sport = :$port" | awk '{print $4}' | grep -vE '^(127\.0\.0\.1|\[::1\]):' || true)"
    if [[ -n "$exposed" ]]; then
        fail ":$port is bound beyond loopback: $exposed"
    elif ss -tlnH "sport = :$port" | grep -q .; then
        ok ":$port is loopback-only"
    else
        info ":$port has no listener"
    fi
done

# 3. Trust anchor --------------------------------------------------------------
echo -e "\n${YELLOW}[3] Private root CA${NC}"
if [[ -r "$ROOT_CA" ]]; then
    ok "root CA readable at $ROOT_CA"
else
    fail "root CA missing or unreadable at $ROOT_CA; the remaining checks cannot verify trust"
fi

# 4. Server-auth-only sites ----------------------------------------------------
echo -e "\n${YELLOW}[4] TLS sites (no client certificate required)${NC}"
for entry in "${TLS_SITES[@]}"; do
    read -r status rc < <(probe "https://$entry")
    if [[ "$status" != "000" ]]; then
        ok "https://$entry -> HTTP $status over a trusted chain"
    elif unreachable "$rc"; then
        fail "https://$entry is unreachable (curl exit $rc)"
    else
        fail "https://$entry: TLS or trust failure (curl exit $rc; curl -v for detail)"
    fi
done

# 5. mTLS sites ----------------------------------------------------------------
echo -e "\n${YELLOW}[5] mTLS sites${NC}"
have_client_cert=1
if [[ ! -r "$CLIENT_CERT" || ! -r "$CLIENT_KEY" ]]; then
    have_client_cert=0
    info "client certificate or key not readable ($CLIENT_CERT); only the refusal half is checked"
    info "issue one with: step ca certificate client.sovereign.local $CLIENT_CERT $CLIENT_KEY"
fi
for entry in "${MTLS_SITES[@]}"; do
    # Without a client certificate the TLS 1.3 handshake must fail, so no HTTP
    # status comes back at all. Any status, even 4xx, means Caddy served the
    # request without authenticating the client.
    read -r status rc < <(probe "https://$entry")
    if [[ "$status" != "000" ]]; then
        fail "https://$entry answered HTTP $status with NO client certificate — mTLS is not enforced"
    elif unreachable "$rc"; then
        fail "https://$entry is unreachable (curl exit $rc), so enforcement could not be checked"
    else
        ok "https://$entry refuses a client with no certificate (curl exit $rc)"
    fi
    if [[ $have_client_cert -eq 1 ]]; then
        read -r status rc < <(probe --cert "$CLIENT_CERT" --key "$CLIENT_KEY" "https://$entry")
        if [[ "$status" == "000" ]]; then
            fail "https://$entry refused the client certificate too (curl exit $rc: expired? wrong CA?)"
        elif [[ "$status" =~ ^5 ]]; then
            fail "https://$entry accepted the certificate but the backend returned HTTP $status"
        else
            ok "https://$entry accepts the client certificate (HTTP $status)"
        fi
    fi
done

# llm-hasher must have no hostname at all (Caddyfile header).
if getent hosts hasher.sovereign.local >/dev/null || getent hosts llm-hasher.sovereign.local >/dev/null; then
    fail "a hostname resolves for llm-hasher; it must never be addressable through Caddy"
fi

echo -e "\n${BLUE}=== ${FAILURES} check(s) failed ===${NC}"
exit $(( FAILURES > 100 ? 100 : FAILURES ))
