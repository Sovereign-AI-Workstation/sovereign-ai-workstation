---
type: change-record
subject: Filesystem labels renamed to their LV names
artifact: relabel-change-record
status: applied-and-verified
owner: Valdemar Lemche
concepts:
  - storage
  - fstab
  - lvm
  - systemd-mount-units
tags:
  - automation
  - change-record
  - storage
sources:
  - "Operator Reference"
  - "Live host 24 Oct 2026: lsblk, lvs, /etc/fstab, blkid -L, findmnt --verify, journalctl, pgrep, OneDrive items.sqlite3, post-reboot checks"
  - src/ansible/inventory/host_vars/quantum.yml, roles/libvirt, roles/gdrive, roles/storage_identity
date: 2026-10-24
---

# Change record: filesystem labels equal LV names (24 Oct 2026)

Class: guarded (fstab). Applied and verified 24 Oct 2026 by reboot. The apply caused an unmount cascade (FS-1), recovered the same hour with no data loss found.

## Intent

Drop the `q_` prefix from every filesystem label so that the label equals the LV name. Done means no `q_*` label on the host, `/etc/fstab` and `src/ansible` agreeing with the host, and a clean boot.

## Result

| Old label | New label | Where | FS |
| :-- | :-- | :-- | :-- |
| `q_games` | `games` | `vg_nvme/games` | ext4 |
| `q_models` | `models` | `vg_nvme/models` | ext4 |
| `q_projects` | `projects` | inside LUKS `q-projects` on `vg_nvme/projects` | ext4 |
| `q_lancedb` | `lancedb` | inside LUKS `q-lancedb` on `vg_nvme/lancedb` | ext4 |
| `q_containers` | `containers` | `vg_plus/containers` | ext4 |
| `q_datalake` | `datalake` | `vg_plus/datalake` | ext4 |
| `q_sync` | `sync` | `vg_sata/sync` | ext4 |
| `q_vm` | `vm` | `vg_sata/vm` | ext4 |
| `q_scratch` | `scratch` | `vg_sata/scratch` | ext4 |
| `q_corpora` | `corpora` | LUKS `q-corpora` (no LVM) | xfs |
| `q_backups` | `backups` | LUKS `q-backups` (no LVM) | xfs |
| `q_root` | `root` | LUKS `luks-00000000-…` (no LVM), mounted by mapper path | ext4 |

`/boot` (`boot`) and the ESP (`ESP`) were already unprefixed and are untouched.

## Touches

- Filesystem labels (`e2label`, `xfs_io -c "label -s"`, online).
- `/etc/fstab`: 11 `LABEL=` lines, first field only. Options unchanged.
- `src/ansible`: `inventory/host_vars/quantum.yml` (`storage_volumes`, comments), `roles/libvirt` (`libvirt_vm_label: vm`, the only functional coupling, plus messages and comments), `roles/gdrive`, `roles/podman_rootless`, `playbooks/libvirt.yml`, `playbooks/gdrive.yml`, `README.md`.
- Not touched: `roles/storage_identity` (see Drift), `Makefile` line 236 (protected file, comment only), `Makefile.libvirt-2026-10-20.patch` (historic).

## Pre-checks (as run)

- `blkid -L <new>` for all 12 names returned a device, not "free": the labels had already been changed by the first attempt (below).
- `grep -rIl` for `q_*` and `by-label` over `/etc`, `/usr/local`, `~/.config/containers`, `~/.config/systemd`: only `/etc/fstab` backups and a udisks example. After the change `/boot/grub/grub.cfg` and `/etc/crypttab`: 0 matches.

## Steps (as applied)

The first attempt pasted `set -euo pipefail` into an interactive shell, which closed the terminal. The whole sequence had already taken effect. A second run in a subshell stopped at the first `e2label` (no device with the old label) and changed nothing.

```bash
(
set -euo pipefail
for n in games models projects lancedb containers datalake sync vm scratch; do
  sudo e2label "$(sudo blkid -L "q_$n")" "$n"
done
sudo e2label "$(sudo blkid -L q_root)" root
sudo xfs_io -c "label -s corpora" /srv/corpora
sudo xfs_io -c "label -s backups" /var/backups
sudo sed -i -E 's/^LABEL=q_(projects|lancedb|games|models|containers|datalake|sync|vm|scratch|corpora|backups)([[:space:]])/LABEL=\1\2/' /etc/fstab
sudo udevadm trigger -s block -c change && sudo udevadm settle
sudo systemctl daemon-reload
)
```

Backup: `/var/backups/pre-relabel-<date>/` holds a copy of fstab and `blkid`, taken after the first attempt (so it already contains the new labels). The original fstab is the `cat /etc/fstab` of 24 Oct 11:16 in the session transcript.

## Incident FS-1: unmount cascade

- About 11:21: systemd unmounted 11 mounts and 4 home binds (`games`, `models`, `projects`, `lancedb`, `containers`, `datalake`, `vm`, `scratch`, and the `OneDrive`, `Dropbox`, `GoogleDrive`, `src` binds). `sync`, `ObsidianVaults`, `corpora`, `backups` stayed (busy). Journal: `Unmounting srv-games.mount …` and so on.
- Cause (consistent with the journal, not separately proven): each fstab mount unit is bound to the device unit for `/dev/disk/by-label/<old>`. `udevadm trigger` removed the old links, so the device units went away and the mount units were stopped.
- Services stopped by the cascade: `ollama` (11:21:36), `ollama-cpu`, `ollama-warm`, `ollama-preload`, `openclaw-gateway`. Boundary stack and apps ran throughout (their volumes are in the rootless store on the root disk).
- About 11:27: `sudo mount -a` restored all 11 mounts (4 binds returned too). `systemctl start ollama` at 11:29.
- Shadow check: `mount --bind / /mnt/rootview` showed every underlying mountpoint empty. Nothing was written to the root disk. `/var/lib/containers` underneath is 12 K (a few empty directories).
- Sync clients, checked because `~/OneDrive`, `~/Dropbox`, `~/GoogleDrive` were empty directories for about six minutes: OneDrive's database holds 76,246 items and the folder holds 76,246, no `classify_as_big_delete` override (default safeguard 1,000); the `gdrive-bisync` timer ran at 11:13 (before) and 11:28 (after) with nothing in between; Dropbox reported `Up to date`. No cloud-side damage found.

## Verification

- Before reboot: `findmnt --verify` clean, `/dev/disk/by-label/` shows the 12 new names plus `ESP` and `boot`, `lsblk` shows no `q_` label.
- After reboot (24 Oct, after 11:37): 11 of 11 data mounts, 5 of 5 home binds, `systemctl --failed` lists only `workstation-init` (WSI-1, unrelated; closed at 11:55, see below), `qwen38-27b-text-32k` resident at 100 % GPU, hasher `/readyz` ready.

## Rollback

Restore the original fstab, relabel each filesystem back to `q_<name>` (same loop, reversed), `udevadm trigger -s block -c change`, `systemctl daemon-reload`. Not needed. A single wrong `LABEL=` is a one-line fstab fix.

## Rule for next time

Relabelling mounted filesystems and refreshing udev unmounts every idle volume whose fstab unit is bound to the old by-label device. Either stop the dependent services first and reboot straight after, or accept the unmount and remount with `mount -a`. Check `lsblk` mountpoints before leaving. Never paste `set -e` into an interactive shell; use a subshell or a script file.

## Drift and open points

- `roles/storage_identity` is stale. Its `vars/main.yml` still declares the pre-reinstall layout (`LABEL=Projects`, `Corpora`, `datalake`, `swap`, ntfs3), and its `fstab.yml` enforces the `managed` rows with `ansible.posix.mount`. Run against the live fstab it would rewrite six lines. `host_vars` says `make storage-*` refuses until the role is rewritten (runbook 0.3); that refusal was not re-checked here. Do not run the role.
- `Makefile` line 236 still says `q_vm` (protected file, comment only, nothing reads it).
- Presidio analyzer was `unhealthy` before the reboot and the hasher refused to tokenize (cloud path failed closed as designed; the gateway's `/readyz` still said ready, the known misleading readiness). Cause not established; healthy after the reboot. Log kept at `~/presidio-pre-reboot.log`.
- WSI-1 (`workstation-init` asking for `openclaw.service`): unrelated to this work, found failing at the 10:17 boot. The fix was already in `src/workstation-init/workstation-init.sh` (22 Oct) but never deployed. Deployed 24 Oct 11:53 with `ansible-playbook playbooks/init.yml` (one changed task: the script; env file and unit unchanged). Verified 11:55: unit ran clean, `openclaw-gateway already active`, `Initialisation complete`, `systemctl --failed` empty. The script's fallback mount lists were also aligned with the role defaults (`/srv/models`, `/var/lib/lancedb` now required).
- Operator Reference: dated paragraph, §2 warning and `q_vm` mentions updated, vault copy and project doc together.
