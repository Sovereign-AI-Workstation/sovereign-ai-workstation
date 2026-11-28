#!/bin/bash
# ==============================================================================
# check-bluetooth-hid.sh — read-only check of the Bluetooth HID path on quantum.
#
# Run with: bash check-bluetooth-hid.sh            (some checks need sudo)
#           sudo bash check-bluetooth-hid.sh       (all checks)
#   (the vault is mounted noexec, so `./check-bluetooth-hid.sh` will not run)
#
# Overrides: KEYBOARD_MAC, SCAN_SECONDS, SKIP_SCAN=1
#
# Changes nothing. Exit status is the number of failed checks (capped at 100).
# A SKIP is not a failure.
#
# Order matters. Check 2 comes before everything about BlueZ on purpose: if the
# keyboard is not transmitting, nothing in /etc/bluetooth is worth reading. The
# K1 Pro's switch is Cable / Off / Bluetooth and Windows sessions leave it on
# Cable, which looks exactly like a broken stack.
#
# Status: `bash -n` and shellcheck -S warning clean. NOT yet run on quantum.
# ==============================================================================

set -uo pipefail

RED='\033[0;31m'; GREEN='\033[0;32m'; YELLOW='\033[1;33m'; BLUE='\033[0;34m'; NC='\033[0m'

KEYBOARD_MAC="${KEYBOARD_MAC:-AA:BB:CC:00:00:02}"
SCAN_SECONDS="${SCAN_SECONDS:-12}"
SKIP_SCAN="${SKIP_SCAN:-0}"
INTEL_VENDOR=8087

FAILS=0
have_root=0
[[ "$(id -u)" -eq 0 ]] && have_root=1

section() { printf '\n%b==> %s%b\n' "$BLUE" "$1" "$NC"; }
ok()      { printf '  %b[ ok ]%b %s\n'   "$GREEN"  "$NC" "$1"; }
bad()     { printf '  %b[FAIL]%b %s\n'   "$RED"    "$NC" "$1"; FAILS=$((FAILS+1)); }
warn()    { printf '  %b[warn]%b %s\n'   "$YELLOW" "$NC" "$1"; }
skip()    { printf '  %b[skip]%b %s\n'   "$YELLOW" "$NC" "$1"; }
info()    { printf '         %s\n' "$1"; }

# ---------------------------------------------------------------- 1. adapters
section "1. Controllers on the bus"

# /sys/class/bluetooth also holds connection objects named hciX:Y. Exclude them.
mapfile -t hcis < <(find /sys/class/bluetooth -maxdepth 1 -name 'hci[0-9]*' ! -name '*:*' -printf '%f\n' 2>/dev/null | sort)
if [[ ${#hcis[@]} -eq 0 ]]; then
    bad "no Bluetooth controller in /sys/class/bluetooth"
else
    for h in "${hcis[@]}"; do
        addr=$(cat "/sys/class/bluetooth/$h/address" 2>/dev/null || echo "?")
        usbdev=$(readlink -f "/sys/class/bluetooth/$h/device/.." 2>/dev/null)
        vend=$(cat "$usbdev/idVendor" 2>/dev/null || echo "????")
        prod=$(cat "$usbdev/idProduct" 2>/dev/null || echo "????")
        name=$(cat "$usbdev/product" 2>/dev/null || echo "unknown")
        ctrl=$(cat "$usbdev/power/control" 2>/dev/null || echo "?")
        wake=$(cat "$usbdev/power/wakeup" 2>/dev/null || echo "n/a")
        info "$h  $addr  ${vend}:${prod}  $(basename "$usbdev")  $name"
        info "     power/control=$ctrl  power/wakeup=$wake"
        if [[ "$ctrl" == "auto" ]]; then
            bad "$h: USB autosuspend is enabled on the adapter (power/control=auto)"
            info "     enable_autosuspend=N does not override this; something else set it"
        fi
        if [[ "$vend" == "$INTEL_VENDOR" ]]; then
            bad "$h: the Intel controller is on the bus, contrary to 81-disable-intel-bt.rules"
            info "     two adapters means the keyboard connects to whichever holds its bond"
            info "     fix now:  echo 0 | sudo tee $usbdev/authorized"
        fi
    done
    [[ ${#hcis[@]} -eq 1 ]] && ok "exactly one controller present"
    [[ ${#hcis[@]} -gt 1 ]] && bad "${#hcis[@]} controllers present; expected one"
fi

if [[ -f /etc/udev/rules.d/81-disable-intel-bt.rules ]]; then
    ok "81-disable-intel-bt.rules is installed"
else
    bad "81-disable-intel-bt.rules is missing; the Intel controller returns at next boot"
fi

# --------------------------------------------------- 2. is the keyboard on air
section "2. Is the keyboard transmitting at all"

if [[ "$SKIP_SCAN" == "1" ]]; then
    skip "scan skipped (SKIP_SCAN=1)"
elif ! command -v bluetoothctl >/dev/null 2>&1; then
    bad "bluetoothctl not found"
else
    heard=$(timeout $((SCAN_SECONDS + 5)) bluetoothctl --timeout "$SCAN_SECONDS" scan on 2>/dev/null \
            | grep -ciF "$KEYBOARD_MAC")
    if [[ "${heard:-0}" -gt 0 ]]; then
        ok "$KEYBOARD_MAC heard during a ${SCAN_SECONDS}s scan"
    else
        bad "$KEYBOARD_MAC not heard in ${SCAN_SECONDS}s"
        info "     This is the switch or the battery, not Bluetooth. Check, in order:"
        info "       - side switch is on Bluetooth, not Cable or Off"
        info "       - the slot the bond is on is selected (tap Fn+3; do not hold)"
        info "       - USB-C plugged in for a while, in case the battery is flat"
        info "     Stop here. Nothing below is meaningful while the radio is silent."
    fi
fi

# ------------------------------------------------------------------- 3. bond
section "3. Bond state"

if [[ $have_root -eq 0 ]]; then
    skip "/var/lib/bluetooth is 0700 root; re-run with sudo to check the bond on disk"
else
    found_bond=0
    for adir in /var/lib/bluetooth/*/; do
        [[ -d "$adir" ]] || continue
        a=$(basename "$adir")
        n=$(find "$adir" -maxdepth 1 -type d -name '??:??:??:??:??:??' 2>/dev/null | wc -l)
        info "adapter $a: $n bonded device(s)"
        if [[ -d "$adir$KEYBOARD_MAC" ]]; then
            found_bond=1
            if [[ -f "$adir$KEYBOARD_MAC/info" ]]; then
                if grep -q '^\[LinkKey\]' "$adir$KEYBOARD_MAC/info"; then
                    kt=$(awk '/^\[LinkKey\]/{f=1} f&&/^Type=/{print $0; exit}' "$adir$KEYBOARD_MAC/info")
                    ok "bond on $a has a [LinkKey] ($kt)"
                else
                    bad "bond on $a has no [LinkKey] — LE-only bond, BR/EDR HID will not come up"
                fi
                grep -q '^Trusted=true' "$adir$KEYBOARD_MAC/info" \
                    && ok "Trusted=true (the keyboard may initiate reconnection)" \
                    || bad "Trusted is not true; auto-reconnect will not happen"
            else
                bad "bond directory on $a has no info file"
            fi
        fi
    done
    if [[ $found_bond -eq 0 ]]; then
        bad "no bond for $KEYBOARD_MAC under any adapter"
        info "     This is the 2026-09-25 root cause: the keyboard holds a key, the host"
        info "     does not, and ClassicBondedOnly=true refuses the HID channel forever."
        info "     Re-pair with the keyboard in pairing mode (hold Fn+<slot> 4s, fast flash)."
    fi
fi

if command -v bluetoothctl >/dev/null 2>&1; then
    binfo=$(bluetoothctl info "$KEYBOARD_MAC" 2>/dev/null)
    if [[ -n "$binfo" ]]; then
        for f in Paired Bonded Trusted; do
            grep -qE "^[[:space:]]*$f: yes" <<<"$binfo" && ok "bluetoothctl: $f: yes" || bad "bluetoothctl: $f is not yes"
        done
        grep -qE '^[[:space:]]*Connected: yes' <<<"$binfo" \
            && ok "bluetoothctl: Connected: yes" \
            || warn "not connected right now (expected if the keyboard is asleep — press a key)"
        grep -qE '0000112[45]-0000-1000-8000-00805f9b34fb' <<<"$binfo" \
            && ok "HID service UUID (0x1124) present in the SDP record" \
            || bad "no HID UUID on the device; SDP record was never retrieved"
        rssi=$(awk '/RSSI:/{print $NF}' <<<"$binfo" | tr -d '()')
        [[ -n "${rssi:-}" ]] && info "RSSI: ${rssi} dBm (one sample; compare against the ambient floor before concluding anything)"
    else
        warn "bluetoothctl knows nothing about $KEYBOARD_MAC"
    fi
fi

# ------------------------------------------------------------ 4. BlueZ config
section "4. BlueZ configuration"

mc=/etc/bluetooth/main.conf
ic=/etc/bluetooth/input.conf
if [[ -r "$mc" ]]; then
    grep -qiE '^[[:space:]]*FastConnectable[[:space:]]*=[[:space:]]*true' "$mc" \
        && ok "FastConnectable = true (default is false; shortens post-resume page scan)" \
        || bad "FastConnectable is not true — post-resume reconnect will be slower than it needs to be"
    grep -qiE '^[[:space:]]*JustWorksRepairing[[:space:]]*=[[:space:]]*always' "$mc" \
        && ok "JustWorksRepairing = always (default is never)" \
        || bad "JustWorksRepairing is not always — a silently re-pairing keyboard will be refused"
    if grep -qE '^[[:space:]]*ReconnectIntervals' "$mc"; then
        warn "ReconnectIntervals is overridden: $(grep -E '^[[:space:]]*ReconnectIntervals' "$mc")"
        info "     the stock progression 1,2,4,8,16,32,64 is better than a short list;"
        info "     '1, 2, 3' made BlueZ give up after roughly 18 seconds"
    else
        ok "[Policy] leaves ReconnectIntervals at the stock progression"
    fi
else
    bad "$mc is not readable"
fi

if [[ -r "$ic" ]]; then
    if grep -qiE '^[[:space:]]*ClassicBondedOnly[[:space:]]*=[[:space:]]*false' "$ic"; then
        bad "ClassicBondedOnly = false — this reopens the CVE-2023-45866 HID injection class"
        info "     it must stay true; the adapter is discoverable and pairable"
    else
        ok "ClassicBondedOnly is at its secure default (true)"
    fi
else
    warn "$ic not readable; defaults apply (ClassicBondedOnly=true, LEAutoSecurity=true)"
fi

if command -v bluetoothctl >/dev/null 2>&1; then
    show=$(bluetoothctl show 2>/dev/null)
    if grep -qE '^[[:space:]]*Discoverable: yes' <<<"$show" \
       && grep -qE '^[[:space:]]*DiscoverableTimeout: 0x00000000' <<<"$show"; then
        bad "adapter is permanently discoverable (DiscoverableTimeout 0) — Risk Register §12"
    else
        ok "adapter is not permanently discoverable"
    fi
fi

# ------------------------------------------------------------------ 5. btusb
section "5. btusb and module configuration"

p=/sys/module/btusb/parameters/enable_autosuspend
if [[ -r "$p" ]]; then
    v=$(cat "$p")
    [[ "$v" =~ ^[Nn0]$ ]] && ok "enable_autosuspend=$v" || bad "enable_autosuspend=$v (expected N)"
else
    warn "btusb is not loaded, or the parameter is unreadable"
fi

mapfile -t dupes < <(grep -rlE '^[[:space:]]*options[[:space:]]+btusb' /etc/modprobe.d/ 2>/dev/null | sort)
case ${#dupes[@]} in
    0) bad "no modprobe.d file sets btusb options" ;;
    1) ok "one modprobe.d file owns btusb: ${dupes[0]}" ;;
    *) bad "${#dupes[@]} modprobe.d files set btusb options; the last by filename wins, invisibly"
       for f in "${dupes[@]}"; do info "     $f"; done ;;
esac

# ------------------------------------------------------------ 6. resume path
section "6. Resume handling"

if systemctl list-unit-files bluetooth-resume.service >/dev/null 2>&1 \
   && systemctl is-enabled bluetooth-resume.service >/dev/null 2>&1; then
    ok "bluetooth-resume.service is enabled"
    if [[ -x /usr/local/sbin/bluetooth-resume.sh ]]; then
        ok "/usr/local/sbin/bluetooth-resume.sh is present and executable"
    else
        bad "the unit is enabled but /usr/local/sbin/bluetooth-resume.sh is missing or not executable"
    fi
    if [[ -r /etc/default/bluetooth-resume ]]; then
        info "settings: $(grep -vE '^\s*(#|$)' /etc/default/bluetooth-resume | tr '\n' ' ')"
    else
        info "no /etc/default/bluetooth-resume; module reload is off (plain restart only)"
    fi
else
    bad "bluetooth-resume.service is not enabled; reconnect after S3 was measured in minutes"
fi

# ------------------------------------------------------------- 7. this boot
section "7. Evidence from this boot"

cc=$(journalctl -b -k --no-pager 2>/dev/null | grep -c 'unexpected cc 0x0c2d')
if [[ "${cc:-0}" -gt 0 ]]; then
    warn "$cc x 'unexpected cc 0x0c2d length: 3 < 4' — Realtek RTL8761B firmware defect"
    info "     HCI_Read_Transmit_Power_Level returns 3 bytes where 4 are required."
    info "     Log noise, not a link fault: it only occurs while a connection is up."
    info "     Polled once a second, most likely by the Plasma Bluetooth applet."
else
    ok "no malformed Command Complete messages this boot"
fi

hd=$(journalctl -b -u bluetooth --no-pager 2>/dev/null | grep -c 'Host is down (112)')
af=$(journalctl -b -u bluetooth --no-pager 2>/dev/null | grep -c 'Authentication Failed')
[[ "${hd:-0}" -gt 0 ]] && warn "$hd x 'Host is down (112)' on the HID control channel (keyboard asleep, off, or on another slot)" \
                       || ok "no HID control-channel failures this boot"
[[ "${af:-0}" -gt 0 ]] && bad "$af x 'Authentication Failed' — controller lost state, or the bond and the keyboard's key disagree" \
                       || ok "no authentication failures this boot"

rm_=$(journalctl -b -u bluetooth --no-pager 2>/dev/null | grep -c 'Reason.Remote')
[[ "${rm_:-0}" -gt 0 ]] && warn "$rm_ x 'Reason.Remote' — the far end closed the link; the signature of a one-sided bond"

# ------------------------------------------------------------------- summary
section "Summary"
if [[ $FAILS -eq 0 ]]; then
    printf '  %bAll checks passed.%b\n\n' "$GREEN" "$NC"
else
    printf '  %b%d check(s) failed.%b See Review/Findings 2026-09-25 for the failure modes.\n\n' "$RED" "$FAILS" "$NC"
fi
[[ $FAILS -gt 100 ]] && exit 100
exit "$FAILS"
