#!/bin/bash
# ==============================================================================
# check-cross-os-exposure.sh — read-only. Which physical disks may be shared
# with Windows via `wsl --mount`, and which must never be.
#
# Run with: sudo bash check-cross-os-exposure.sh
#   (sudo to resolve every mount; the vault is mounted noexec, so `./` fails)
#
# Why this exists: `wsl --mount <disk> --bare` attaches a WHOLE physical disk to
# the WSL2 VM. Root inside that VM is one `sudo` away and reads any file on a
# mounted ext4 regardless of mode, so POSIX permissions are not a boundary
# across the OS line. A disk carrying `/`, `/boot/efi`, /etc/credstore or
# step-ca's key material must therefore never be attached. Partition-level
# scoping is NOT a control: attaching the disk exposes every partition on it.
#
# Output ends with the allowlist to paste into Mount-SharedDisks.ps1.
#
# Changes nothing. Exit status is the number of disks that carry secrets and are
# still candidates for the passthrough.
#
# Parsing note: lsblk is read with -P (key="value" pairs) throughout, because
# MODEL contains spaces and, in raw mode, an unmounted partition collapses its
# empty MOUNTPOINT field. Column splitting gets both of those wrong.
#
# Status: `bash -n` and shellcheck -S warning clean. NOT yet run on quantum.
# ==============================================================================

set -uo pipefail

RED='\033[0;31m'; GREEN='\033[0;32m'; BLUE='\033[0;34m'; NC='\033[0m'

# Anything on a disk holding one of these makes that disk unsafe to share.
SECRET_PATHS=(
    /
    /boot/efi
    /etc/credstore
    /etc/step-ca
    /var/lib/containers          # holds the llm-hasher vault volume and its keys
)

FAILS=0
section() { printf '\n%b==> %s%b\n' "$BLUE" "$1" "$NC"; }
info()    { printf '    %s\n' "$1"; }

# Extract one KEY="value" from a line of `lsblk -P` output.
kv() { sed -n "s/.*\\b$2=\"\\([^\"]*\\)\".*/\\1/p" <<<"$1"; }

command -v lsblk   >/dev/null 2>&1 || { printf 'lsblk is required\n'   >&2; exit 100; }
command -v findmnt >/dev/null 2>&1 || { printf 'findmnt is required\n' >&2; exit 100; }

declare -A disk_mounts=() disk_secret=() disk_model=() disk_serial=()

while IFS= read -r line; do
    [[ "$(kv "$line" TYPE)" == "disk" ]] || continue
    n=$(kv "$line" NAME)
    [[ -n "$n" ]] || continue
    disk_model["$n"]=$(kv "$line" MODEL);  disk_model["$n"]="${disk_model[$n]:-unknown}"
    disk_serial["$n"]=$(kv "$line" SERIAL); disk_serial["$n"]="${disk_serial[$n]:-unknown}"
    disk_mounts["$n"]=""
    disk_secret["$n"]=0
done < <(lsblk -dn -P -o NAME,TYPE,SIZE,MODEL,SERIAL 2>/dev/null)

# Map every mounted filesystem back to its parent disk.
while IFS= read -r line; do
    mnt=$(kv "$line" MOUNTPOINT)
    [[ -n "$mnt" ]] || continue
    part=$(kv "$line" NAME)
    fst=$(kv "$line" FSTYPE)
    parent=$(lsblk -no PKNAME "/dev/$part" 2>/dev/null | head -1)
    [[ -n "$parent" ]] || parent="$part"
    [[ -n "${disk_mounts[$parent]+x}" ]] || continue
    disk_mounts["$parent"]="${disk_mounts[$parent]} ${mnt}(${fst:-?})"
done < <(lsblk -n -P -o NAME,MOUNTPOINT,FSTYPE 2>/dev/null)

# Classify: does this disk carry anything from SECRET_PATHS?
for sp in "${SECRET_PATHS[@]}"; do
    src=$(findmnt -no SOURCE --target "$sp" 2>/dev/null | head -1)
    [[ -n "$src" ]] || continue
    parent=$(lsblk -no PKNAME "$src" 2>/dev/null | head -1)
    [[ -n "$parent" ]] || parent=$(basename "$src")
    [[ -n "${disk_secret[$parent]+x}" ]] && disk_secret["$parent"]=1
done

section "1. Disks, and what each one carries"
for disk in $(printf '%s\n' "${!disk_model[@]}" | sort); do
    if [[ "${disk_secret[$disk]}" == "1" ]]; then
        printf '  %b[ UNSAFE ]%b /dev/%s  %s  serial=%s\n' \
            "$RED" "$NC" "$disk" "${disk_model[$disk]}" "${disk_serial[$disk]}"
        info "carries:${disk_mounts[$disk]:- (nothing mounted)}"
        info "never attach this disk to WSL2 — it holds the root filesystem or key material"
    else
        printf '  %b[shareable]%b /dev/%s  %s  serial=%s\n' \
            "$GREEN" "$NC" "$disk" "${disk_model[$disk]}" "${disk_serial[$disk]}"
        info "carries:${disk_mounts[$disk]:- (nothing mounted)}"
    fi
done

section "2. Filesystems Windows already reads without WSL at all"
native=0
while IFS= read -r line; do
    case "$(kv "$line" FSTYPE)" in
        ntfs|ntfs3|vfat|exfat)
            native=1
            printf '  %b[native]%b %s on %s (%s) — no passthrough needed\n' "$GREEN" "$NC" \
                "$(kv "$line" SOURCE)" "$(kv "$line" TARGET)" "$(kv "$line" FSTYPE)" ;;
    esac
done < <(findmnt -n -P -o SOURCE,TARGET,FSTYPE 2>/dev/null)
[[ $native -eq 0 ]] && info "none — every shared volume would need WSL for ext4 access"

section "3. Secret locations and their exposure"
for sp in "${SECRET_PATHS[@]}"; do
    src=$(findmnt -no SOURCE --target "$sp" 2>/dev/null | head -1)
    parent=$(lsblk -no PKNAME "${src:-}" 2>/dev/null | head -1)
    [[ -n "${parent:-}" ]] || parent=$(basename "${src:-unknown}")
    printf '  %-22s -> %-16s (disk /dev/%s, %s)\n' \
        "$sp" "${src:-not a mount}" "$parent" "${disk_model[$parent]:-unknown}"
done
info ""
info "0600 root:root protects these from unprivileged users of THIS kernel only."
info "It protects nothing from root in the WSL2 VM holding the same raw device."

section "4. What Handbook Ch 3 currently attaches"
info "Mount-Kubuntu.ps1 attaches PHYSICALDRIVE1 and PHYSICALDRIVE2 --bare."
info "Windows disk indices are not stable, which is a second defect: selection"
info "should be by serial number, as Mount-SharedDisks.ps1 does."
for disk in $(printf '%s\n' "${!disk_model[@]}" | sort); do
    if [[ "${disk_secret[$disk]}" == "1" ]]; then
        printf '  %bIf /dev/%s (%s) is among them, the passthrough exposes secrets.%b\n' \
            "$RED" "$disk" "${disk_model[$disk]}" "$NC"
        FAILS=$((FAILS+1))
    fi
done

section "5. Allowlist to paste into Mount-SharedDisks.ps1"
printf '  $AllowedSerials = @(\n'
for disk in $(printf '%s\n' "${!disk_model[@]}" | sort); do
    [[ "${disk_secret[$disk]}" == "1" ]] && continue
    [[ "${disk_serial[$disk]}" == "unknown" ]] && continue
    printf "      '%s'   # /dev/%s  %s —%s\n" \
        "${disk_serial[$disk]}" "$disk" "${disk_model[$disk]}" "${disk_mounts[$disk]:- nothing mounted}"
done
printf '  )\n'
info ""
info "Include a disk only if you actually need it from Windows. Anything listed"
info "as [native] in section 2 needs no entry here at all."
info "Also add every [UNSAFE] serial to \$DeniedSerials, as defence in depth."

section "Summary"
if [[ $FAILS -eq 0 ]]; then
    printf '  %bNo disk carrying secrets is classified as shareable.%b\n\n' "$GREEN" "$NC"
else
    printf '  %b%d disk(s) carry secrets and must stay out of the passthrough.%b\n' "$RED" "$FAILS" "$NC"
    printf '  See Review/Findings 2026-09-25 and Risk Register §11.\n\n'
fi
exit "$FAILS"
