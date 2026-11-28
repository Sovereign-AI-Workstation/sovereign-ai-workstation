#!/bin/bash
# ==============================================================================
# Sovereign AI Workstation boot orchestration (workstation-init.sh)
#
# Verifies the storage mounts, then starts the services in dependency order:
# step-ca -> Caddy -> container stack -> Ollama -> OpenClaw.
#
# Deployed to /usr/local/bin/workstation-init.sh by the Ansible playbook and run
# by workstation-init.service. The copy in the vault cannot be executed in place
# (the vault sits on a noexec mount); run it with `sudo bash workstation-init.sh`.
#
# Site settings live in /etc/default/workstation-init, not in this file:
#   STACK_USER=operator                      # owner of the rootless Podman stack
#   COMPOSE_FILE=/path/to/sovereign-stack.yml
#   COMPOSE_ENV_FILE=/home/operator/.config/sovereign-stack/env
#   STEP_CA_HEALTH_URL=https://ca.sovereign.local:9000/health
#   REQUIRED_MOUNTS="/srv/projects /srv/models /srv/corpora /var/backups /var/lib/containers /var/lib/lancedb"
#   OPTIONAL_MOUNTS="/srv/datalake /srv/games /srv/sync /srv/vm /srv/scratch"
#
# Exit codes: 0 all started; 1 not root; 2 a required mount is missing or
# read-only (nothing is started); 3 a service failed to start.
# Status: runs at every boot since 2026-10-18. 2026-10-22: OpenClaw unit name fixed
# (WSI-1); `bash -n` checked, the change itself untested on quantum. 2026-10-24:
# built-in fallback mount lists aligned with roles/workstation_init/defaults, so a
# missing /etc/default/workstation-init no longer leaves /srv/models and
# /var/lib/lancedb unguarded; `bash -n` checked, not yet deployed.
# ==============================================================================

set -euo pipefail

LOG_FILE="/var/log/workstation-init.log"
DEFAULTS_FILE="/etc/default/workstation-init"

# Fallbacks only: /etc/default/workstation-init (rendered from
# roles/workstation_init/defaults/main.yml) overrides both lists. Keep them equal.
REQUIRED_MOUNTS="/srv/projects /srv/models /srv/corpora /var/backups /var/lib/containers /var/lib/lancedb"
# Optional: a missing optional mount is logged, not fatal. /srv/datalake is raw
# staging; games, sync, vm and scratch are not needed for the AI services.
OPTIONAL_MOUNTS="/srv/datalake /srv/games /srv/sync /srv/vm /srv/scratch"
STACK_USER=""
COMPOSE_FILE=""
COMPOSE_ENV_FILE=""
STEP_CA_HEALTH_URL=""
STEP_CA_ROOT="/etc/step-ca/certs/root_ca.crt"

# shellcheck source=/dev/null
[[ -r "$DEFAULTS_FILE" ]] && . "$DEFAULTS_FILE"

log() {
    local level="$1"; shift
    printf '[%s] %s - %s\n' "$level" "$(date +'%Y-%m-%d %H:%M:%S')" "$*" | tee -a "$LOG_FILE"
}
log_info()  { log INFO "$@"; }
log_warn()  { log WARN "$@"; }
log_error() { log ERROR "$@" >&2; }

if [[ $EUID -ne 0 ]]; then
    echo "workstation-init.sh must run as root." >&2
    exit 1
fi

touch "$LOG_FILE" && chmod 640 "$LOG_FILE"
log_info "Sovereign workstation initialisation starting"

# ------------------------------------------------------------------------------
# 1. Storage. Every non-root mount is nofail, so a missing drive does not stop
#    boot — and anything started afterwards would write into the empty
#    mountpoint on the root disk. Required mounts therefore gate everything.
# ------------------------------------------------------------------------------
check_mount() {
    local mount="$1"
    if ! mountpoint -q "$mount"; then
        log_warn "$mount is not mounted; trying fstab"
        if ! mount "$mount" 2>/dev/null; then
            return 1
        fi
        log_info "$mount mounted from fstab"
    fi
    local probe="$mount/.workstation-init-write-test.$$"
    if ! touch "$probe" 2>/dev/null; then
        log_error "$mount is mounted but not writable"
        return 1
    fi
    rm -f "$probe"
    return 0
}

MOUNT_FAILURE=0
for mount in $REQUIRED_MOUNTS; do
    if check_mount "$mount"; then
        log_info "OK: $mount"
    else
        log_error "required mount $mount is unavailable"
        MOUNT_FAILURE=1
    fi
done
for mount in $OPTIONAL_MOUNTS; do
    if check_mount "$mount"; then
        log_info "OK: $mount"
    else
        log_warn "optional mount $mount is unavailable; anything writing there lands on the root filesystem"
    fi
done

if [[ $MOUNT_FAILURE -ne 0 ]]; then
    log_error "Required storage is missing. No services started, to keep writes off the root disk."
    exit 2
fi

# ------------------------------------------------------------------------------
# 2. Services, in order. A failure is recorded and the sequence continues, so
#    one broken unit does not hide the state of the others — but the script
#    exits non-zero at the end, which marks workstation-init.service failed.
# ------------------------------------------------------------------------------
SERVICE_FAILURES=()

start_unit() {
    local unit="$1"
    if systemctl is-active --quiet "$unit"; then
        log_info "$unit already active"
        return 0
    fi
    if systemctl start "$unit"; then
        log_info "$unit started"
        return 0
    fi
    log_error "$unit failed to start (journalctl -u $unit)"
    SERVICE_FAILURES+=("$unit")
    return 1
}

# step-ca and Caddy are rootless Quadlets of STACK_USER (roles/pki, roles/caddy,
# 2026-10-04): user units, started by linger at boot. Started here only if the
# user manager has not done so yet.
start_user_unit() {
    local unit="$1"
    if [[ -z "$STACK_USER" ]]; then
        log_error "$unit is a user unit of STACK_USER, which is not set in $DEFAULTS_FILE"
        SERVICE_FAILURES+=("$unit")
        return 1
    fi
    if systemctl --user --machine="$STACK_USER@" is-active --quiet "$unit"; then
        log_info "$unit (user $STACK_USER) already active"
        return 0
    fi
    if systemctl --user --machine="$STACK_USER@" start "$unit"; then
        log_info "$unit (user $STACK_USER) started"
        return 0
    fi
    log_error "$unit failed to start (journalctl --user -u $unit, as $STACK_USER)"
    SERVICE_FAILURES+=("$unit")
    return 1
}

# step-ca, then wait until it answers: Caddy fetches its certificates from it
# at startup.
if start_user_unit step-ca; then
    if [[ -n "$STEP_CA_HEALTH_URL" ]]; then
        ready=0
        for _ in $(seq 1 30); do
            if curl -fsS --max-time 2 --cacert "$STEP_CA_ROOT" "$STEP_CA_HEALTH_URL" >/dev/null 2>&1; then
                ready=1
                break
            fi
            sleep 1
        done
        if [[ $ready -eq 1 ]]; then
            log_info "step-ca is answering"
        else
            log_warn "step-ca did not answer $STEP_CA_HEALTH_URL within 30s; starting Caddy anyway"
        fi
    else
        # No health URL configured: a short grace period, as before.
        sleep 2
    fi
fi

start_user_unit caddy || true

# Rootless container stack. Only when it is configured explicitly: starting it
# as the wrong user would create a second copy of the stack with fresh volumes
# (and a fresh llm-hasher key), colliding with the real one on every port.
if [[ -n "$COMPOSE_FILE" && -n "$STACK_USER" ]]; then
    if [[ ! -f "$COMPOSE_FILE" ]]; then
        log_error "COMPOSE_FILE $COMPOSE_FILE does not exist"
        SERVICE_FAILURES+=("container-stack")
    elif ! stack_uid="$(id -u "$STACK_USER" 2>/dev/null)"; then
        log_error "STACK_USER $STACK_USER does not exist"
        SERVICE_FAILURES+=("container-stack")
    elif [[ ! -d "/run/user/$stack_uid" ]]; then
        # Without lingering there is no user manager, no runtime directory and
        # no Podman socket until the user logs in.
        log_error "/run/user/$stack_uid is missing; run: loginctl enable-linger $STACK_USER"
        SERVICE_FAILURES+=("container-stack")
    else
        compose_args=(-f "$COMPOSE_FILE")
        [[ -n "$COMPOSE_ENV_FILE" ]] && compose_args=(--env-file "$COMPOSE_ENV_FILE" "${compose_args[@]}")
        stack_home="$(getent passwd "$STACK_USER" | cut -d: -f6)"
        log_info "starting the container stack as $STACK_USER"
        # podman-compose resolves relative paths against the compose file's
        # directory, so no chdir is needed.
        if runuser -u "$STACK_USER" -- env \
            HOME="$stack_home" XDG_RUNTIME_DIR="/run/user/$stack_uid" \
            podman-compose "${compose_args[@]}" up -d; then
            log_info "container stack started"
        else
            log_error "podman-compose up failed; check 'podman ps -a' as $STACK_USER"
            SERVICE_FAILURES+=("container-stack")
        fi
    fi
else
    log_info "container stack not configured (STACK_USER / COMPOSE_FILE in $DEFAULTS_FILE); skipping"
fi

# Ollama needs the ROCm device nodes.
if [[ -c /dev/kfd && -d /dev/dri ]]; then
    start_unit ollama || true
else
    log_error "/dev/kfd or /dev/dri is missing; not starting Ollama"
    SERVICE_FAILURES+=("ollama")
fi

# The unit is openclaw-gateway.service since 2026-10-15 (ADR-0001); the old
# name failed every boot until 2026-10-22 (Operator Reference WSI-1).
start_unit openclaw-gateway || true

if [[ ${#SERVICE_FAILURES[@]} -gt 0 ]]; then
    log_error "Initialisation finished with failures: ${SERVICE_FAILURES[*]}"
    exit 3
fi
log_info "Initialisation complete"
