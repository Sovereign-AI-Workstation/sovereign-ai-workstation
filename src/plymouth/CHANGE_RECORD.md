---
type: note
scope: Operations
subject: "Custom Plymouth boot theme + GRUB background for quantum"
artifact: change-record
status: done — verified on quantum 2026-09-24; rollback exercised only as a dry run
owner: Valdemar Lemche
concepts: [boot, plymouth, grub, initramfs, kms]
tags: [operations, runbook, boot, guarded-change]
sources:
  - "[README](../workstation-init/README.md)"
  - "Operator Reference"
  - "[02_Host_OS_Setup_fstab_and_Boot_Customization](../../Handbook/02_Host_OS_Setup_fstab_and_Boot_Customization.md)"
date: 2026-09-24
title: "Change: sovereign-boot Plymouth theme + GRUB background"
---

## Change: sovereign-boot Plymouth theme + GRUB background

- **Intent:** Replace the current text splash (tribar) with the Nuka-Cola Quantum wallpaper and a rotating spinner at native resolution, and optionally use the same art as the GRUB menu background. Done means: a real reboot shows the GRUB background, then the wallpaper and spinner at 3440×1440, Esc shows the boot log, and uninstall has been exercised once.
- **Class:** Guarded (bootloader config, initramfs for every kernel). Needs a go-ahead before step 4 and before any reboot.
- **Touches:** `/etc/plymouth/plymouthd.conf` (`Theme=`), `default.plymouth` alternative, `/usr/share/plymouth/themes/sovereign-boot/`, `/etc/default/grub` (`GRUB_GFXMODE`, `GRUB_GFXPAYLOAD_LINUX`, `GRUB_BACKGROUND`), `/boot/grub/sovereign-bg.png`, `/boot/grub/grub.cfg`, `/boot/initrd.img-*`. Only if the check fails: `/etc/initramfs-tools/modules`, `/etc/initramfs-tools/conf.d/sovereign-boot-graphics`. State lives in `/var/lib/sovereign-plymouth/` (0700).
- **Invariants checked:** No listener, secret, egress path or boundary service is involved. The go-ahead rule for bootloader edits applies.
- **Coupled changes:** Early KMS (`prepare_boot_graphics.sh`) must be confirmed before install. It is a separate script, applied only if its check fails. The kernel command line is out of scope: live it already has `splash` and no `nomodeset`.

### Live state (24 Sep 2026, from Valdemar's shell)

| Item | Value |
| :--- | :--- |
| initramfs generator | `initramfs-tools 0.151ubuntu1` (no dracut) |
| `plymouthd.conf` `Theme=` | `tribar`, which overrides the alternative |
| `default.plymouth` | `/usr/share/plymouth/themes/bgrt/bgrt.plymouth` |
| Kernel | `7.0.0-34-generic`; cmdline `ro splash crashkernel=…` (no `quiet`, no `nomodeset`) |
| GRUB | `GRUB_TIMEOUT_STYLE=menu`, `GRUB_TIMEOUT=5`, `GRUB_DISABLE_OS_PROBER=false`, `GRUB_CMDLINE_LINUX_DEFAULT="splash"`; no `GRUB_THEME`, no `GRUB_GFXMODE` |
| Framebuffer | `fb0 = amdgpudrmfb` |

Nobody knows who set `Theme=tribar`. It isn't in the vault; Ch 2 §3 used `plymouth-set-default-theme -R sovereign-ultrawide`, which evidently never took effect or was undone.

### Pre-checks

| Command | Expected |
| :--- | :--- |
| `sudo bash prepare_boot_graphics.sh` | every initrd: `amdgpu.ko`, `psp_13_0_0`, `dcn_3_2_0`, drm renderer OK |
| `sudo bash install_plymouth_theme.sh --grub-bg theme/background-wide.png --dry-run` | plan shows tribar → sovereign-boot, GFXMODE `"3440x1440,auto"` from DRM, script plugin found |
| `ls /usr/share/plymouth/themes/` | note whether `sovereign-ultrawide` from Ch 2 exists (leftover) |

**Pre-check results (24 Sep 2026, Valdemar's shell): pass.**
- `prepare_boot_graphics.sh`: both initrds (`7.0.0-31`, `7.0.0-34`) contain `amdgpu.ko`, `psp_13_0_0`, `dcn_3_2_0` and the Plymouth DRM renderer. `MODULES=most`, and `FRAMEBUFFER=y` comes from the plymouth conf-hook. **`--apply` is not needed.**
- Installer dry run: `tribar` → `sovereign-boot`; alternative `bgrt` (manual) → `sovereign-boot` (manual); GFXMODE `"3440x1440,auto"` from `card1-DP-1`; `GRUB_GFXPAYLOAD_LINUX` and `GRUB_BACKGROUND` currently unset; script plugin at `/usr/lib/x86_64-linux-gnu/plymouth/script.so`.
- Still unverified: whether the GPU's GOP offers 3440×1440 to GRUB (`videoinfo` at the GRUB prompt). `,auto` covers the fallback.

### Backup

The installer snapshots `grub` and `plymouthd.conf` into `/var/lib/sovereign-plymouth/backups/<stamp>/` on every run. On the first run only, it records the prior values in `original.env`, which is what uninstall restores.

Timeshift is **not installed** on `quantum` (`sudo: 'timeshift': command not found`, 24 Sep). It appears only in superseded handbook versions and `Scaffolding/`. Instead, take a targeted copy of everything this change regenerates:

```bash
B=/var/backups/pre-sovereign-boot-$(date +%F-%H%M)
sudo install -d -m 700 "$B"
sudo cp -a /boot/initrd.img-* /boot/grub/grub.cfg /etc/default/grub /etc/plymouth/plymouthd.conf "$B"/
```

`update-initramfs -u -k all` rewrites **both** kernels' initrds, so booting the older kernel is not an independent fallback. The saved initrds are.

### Steps

1. `sudo bash prepare_boot_graphics.sh`. If anything FAILs: `--apply --dry-run`, review, `--apply`.
2. `sudo bash install_plymouth_theme.sh --grub-bg theme/background-wide.png --dry-run`. Review.
3. Targeted backup (see Backup).
4. **(go-ahead)** `sudo bash install_plymouth_theme.sh --grub-bg theme/background-wide.png`. It exits 2 if the theme is missing from any initrd.
5. From a text console: `sudo bash verify_plymouth_theme.sh --preview`. Watch the fade and spin direction, press Esc.
6. **(go-ahead)** Reboot.

**Execution log (24 Sep 2026, Valdemar's shell)**
- 20:38: targeted backup to `/var/backups/pre-sovereign-boot-2026-09-24-2038/`: both initrds (~161 MB each), `grub.cfg`, `grub`, `plymouthd.conf`.
- 20:38: installed. State snapshot `/var/lib/sovereign-plymouth/backups/20260924-203851`; `original.env` recorded (`tribar`, `bgrt` manual, three GRUB keys unset). `update-grub` found the background, both kernels, memtest and Windows Boot Manager on `/dev/sda1`. `update-initramfs -k all` rebuilt both. Post-check: theme present in both initrds.
- `verify_plymouth_theme.sh`: `Issues: 0`. The previous boot's log shows amdgpu taking fb0 at 7.29 s and `plymouth-start` at 7.53 s, so KMS is up before the splash.
- **Three displays are connected:** `DP-1` 3440×1440, `DP-2` 2560×1440 and `HDMI-A-1` 1920×1080. The theme lays out for one, and multi-head behaviour is unknown until the preview.
- `--preview` refused to run from tty3. Script bug: sudo's `use_pty` makes `tty` report `/dev/pts/N`. Fixed to use `/sys/class/tty/tty0/active`, plus a loginctl check that the VT is not owned by a graphical session.
- Preview (`--preview`, 15 s, tty3) ran. Debug log `/var/log/plymouth-preview.log`, 288 KB, so `--debug-file` works. The DRM renderer created three heads at native modes (3440×1440 on connector 392, 2560×1440 on 402, 1920×1080 on 415). The script parsed and executed with no errors logged, and all three heads were scanned out for 15 s.
- Valdemar's visual check of the preview: layout correct, but colours looked like SDR shown on an HDR output (washed out). All three displays run in HDR mode under KDE. Hypothesis (unverified): KWin's HDR connector state (PQ metadata, BT.2020 colorspace) persists after the VT switch, and Plymouth's 8-bit sRGB buffer is then read as PQ. A real boot never enables HDR before KWin starts, so the monitors should be in SDR mode and show correct colours. The reboot will settle it.
- Esc needed two presses in the preview. Unclear whether that was a toggle or a missed first press; recheck on the reboot.
- Reboot 1 (24 Sep): wallpaper looks good, colours normal (the HDR wash-out was a preview artefact). **Console text is visible after the GRUB menu and again just before the login manager.** Cause of the first: the cmdline has `splash` but no `quiet`, so kernel messages print until `plymouth-start` (~7.5 s). The second is likely systemd status output when Plymouth quits before SDDM takes the display; evidence requested.
- Follow-up: `--quiet-boot` flag added to the installer, which adds `quiet loglevel=3 vt.global_cursor_default=0`. The original cmdline is recorded in `original.env` and restored by uninstall. This changes the kernel command line, so it is guarded: dry run, then a go-ahead.
- Handover evidence (reboot 1): `plymouth-quit` finished at 11.43 s, `sddm.service` started at 11.44 s, `graphical.target` was reached at 15.94 s. Ubuntu's `sddm.service` is ordered `After=plymouth-quit.service`, so Plymouth hands the display back to the text console before SDDM draws. What shows in that gap is the console buffer, i.e. the kernel and systemd lines. With `quiet` the gap should be black and empty. If a black flash still bothers you, the next step is a `plymouth-quit.service` drop-in running `plymouth quit --retain-splash`: the frozen last frame stays until SDDM draws (not built yet).
- `--quiet-boot --dry-run`: the only change is `"splash"` → `"splash quiet loglevel=3 vt.global_cursor_default=0"`.
- `--quiet-boot` applied; reboot 2: Valdemar reports everything works (GRUB background, splash on all three monitors, no console text before or after the splash). The `videoinfo` result was not reported.
- Not exercised: the real uninstall. Check the recorded rollback state with `sudo bash uninstall_plymouth_theme.sh --dry-run`.

### Verification

| Check | Expected |
| :--- | :--- |
| `sudo bash verify_plymouth_theme.sh` | `Issues: 0` |
| GRUB menu | background image shown; `videoinfo` lists 3440x1440, or the image is stretched from `auto` |
| Boot | wallpaper fills the screen, no letterbox; spinner turns with the head leading |
| Esc during boot | boot log appears; Esc again returns to the splash |
| `journalctl -b \| grep -i plymouth` | no script errors |

### Rollback

Trigger: black screen, wrong resolution, no splash, Esc dead, or boot delay.

1. **Get past a broken splash:** in the GRUB menu press `e` on the Kubuntu entry, append `plymouth.enable=0` to the `linux` line (or delete `splash`), then Ctrl+X. This boots in text mode for that one boot only.
2. `sudo bash uninstall_plymouth_theme.sh`
3. If the scripts are unreachable: copy `grub` and `plymouthd.conf` back from `/var/lib/sovereign-plymouth/backups/<first stamp>/` or the targeted backup, then `update-grub && update-initramfs -u -k all`.
4. If an initrd itself is bad (not expected from a theme change): restore `/boot/initrd.img-*` from the targeted backup, from a live USB if necessary.

### Sync (done 24 Sep unless marked)

- Operator Reference: §1 GPU (three displays) and Boot rows, §5 Plymouth row resolved, §8 row set to deployed. Done.
- Handbook Ch 2 §3: now points at `src/plymouth/` (done 24 Sep).
- Ansible: separate playbook `src/sovereign-workstation-setup/sovereign-boot.yml` (24 Sep). Lint-clean, not yet run; first run `--check --diff` should report `changed=0`.
- **Open:** commit by hand before `ai-obsidian-sync` sweeps it up.

### Open points

- Spinner and Esc were reported working on reboot 2. Still unconfirmed: whether GRUB actually got 3440×1440 from the GOP (the `videoinfo` result was not reported; `,auto` covers the fallback).
- No HDR boot splash: Plymouth draws 8-bit sRGB only. The switch to HDR happens when KWin/SDDM starts, possibly with a brief blank as each monitor changes mode.
- No system-level snapshot tool on the host (Timeshift absent). This is broader than this change; see Operator Reference D12.
- Superseded `install_custom_plymouth.sh` and the empty `assets/` folder deleted 24 Sep.
