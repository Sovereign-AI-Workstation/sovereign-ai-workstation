#!/bin/bash
# ==============================================================================
# bluetooth-resume.sh — bring the Bluetooth controller back after resume.
#
# Run by bluetooth-resume.service on the way out of S3/S4. Not for interactive
# use, though it is safe to run by hand: sudo bash bluetooth-resume.sh
# Target: /usr/local/sbin/bluetooth-resume.sh (0755, root:root)
#
# Settings, from /etc/default/bluetooth-resume (all optional):
#   BLUETOOTH_RESUME_RELOAD_MODULE=1   unload and reload btusb before restarting
#                                      bluetoothd, so controllers without
#                                      onboard firmware (Realtek RTL8761B) get
#                                      a fresh firmware download. Default 0.
#   BLUETOOTH_RESUME_SETTLE=2          seconds to wait after the module reload.
#
# Changes: restarts bluetooth.service, and optionally reloads one kernel module.
# Touches no pairing state and no configuration file.
#
# Status: `bash -n` and shellcheck -S warning clean. NOT yet run on quantum.
# ==============================================================================

set -uo pipefail

RELOAD="${BLUETOOTH_RESUME_RELOAD_MODULE:-0}"
SETTLE="${BLUETOOTH_RESUME_SETTLE:-2}"

log() { printf 'bluetooth-resume: %s\n' "$*"; }

if [[ "$RELOAD" == "1" ]]; then
    if lsmod | grep -q '^btusb'; then
        log "reloading btusb so controller firmware is downloaded again"
        # Stop the daemon first: removing btusb underneath it leaves bluetoothd
        # holding a dead adapter.
        systemctl stop bluetooth.service || log "warning: could not stop bluetooth.service"
        if modprobe -r btusb; then
            sleep "$SETTLE"
            modprobe btusb || log "ERROR: btusb failed to load again"
        else
            log "warning: btusb is busy, leaving it loaded"
        fi
    else
        log "btusb is not loaded, nothing to reload"
    fi
fi

log "restarting bluetooth.service"
systemctl restart bluetooth.service || { log "ERROR: bluetooth.service failed to restart"; exit 1; }

# Do not initiate a connection to the keyboard here. HID peripherals that sleep
# to save battery are reached by letting them initiate; a host-initiated connect
# to a sleeping QMK board returns EHOSTDOWN. The bond carries Trusted=true so
# bluetoothd accepts the inbound connection on the first keypress.
exit 0
