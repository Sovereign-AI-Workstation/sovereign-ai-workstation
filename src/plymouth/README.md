---
type: runbook
subject: "sovereign-boot Plymouth theme and GRUB background"
artifact: code-readme
status: deployed 2026-09-24
owner: Valdemar Lemche
concepts: [boot, plymouth, grub, initramfs, kms]
tags: [boot, plymouth, grub, runbook]
sources: ["[CHANGE_RECORD](CHANGE_RECORD.md)", "Operator Reference"]
date: 2026-09-24
---

# sovereign-boot: Plymouth wallpaper + spinner, GRUB background

**Status: deployed on `quantum` 2026-09-24** (with `--grub-bg theme/background-wide.png --quiet-boot`).
Verified: `--preview` and two reboots, with the splash correct on all three monitors (DP-1 3440×1440,
DP-2 2560×1440, HDMI-A-1 1920×1080). **Not exercised: `uninstall_plymouth_theme.sh`** (dry run only)
and `prepare_boot_graphics.sh --apply/--revert` (not needed on this host).
The scripts pass `bash -n` and `shellcheck -S warning`.

## What you get

| Stage | What shows | Controlled by |
| :--- | :--- | :--- |
| Firmware (MSI logo) | Vendor logo | BIOS, not Linux |
| GRUB menu (5 s, Windows entry via os-prober) | Optional background image | `--grub-bg`, `GRUB_GFXMODE` |
| Kernel → Plymouth | Full-screen Nuka-Cola Quantum wallpaper fading in, spinner below the glow | `theme/`, `plymouthd.conf` |
| Esc during boot | The kernel/systemd log (plymouthd's details view) | plymouthd, not the theme |

The wallpaper is scaled to cover the screen. On screens wider than 2:1 the
21:9 art is used, otherwise the 16:9 art, so the wordmark is not cropped.

## Layout

```
lib/common.sh                  shared helpers (sourced)
theme/sovereign-boot.script    Plymouth script: wallpaper + spinner. Tunables at the top
theme/sovereign-boot.plymouth.in
theme/background-wide.png      3440x1440, from "Nuka Cola Quantum 3440x1440.png"
theme/background-16x9.png      1920x1080, from LU0sGS.jpg (converted: Plymouth loads PNG only)
theme/wheel.png                spinner frame, colour matched to the bottle glow
build/prepare_backgrounds.py   regenerates the two backgrounds (Pillow)
build/generate_wheel.py        regenerates wheel.png (Pillow)
prepare_boot_graphics.sh       early-KMS check / fix for the initrds
install_plymouth_theme.sh      install + select theme, GRUB keys, rebuild
verify_plymouth_theme.sh       read-only checks; --preview renders without reboot
uninstall_plymouth_theme.sh    restores the state recorded before the first install
```

## Run order

The vault is mounted `noexec`: always `sudo bash <script>`, never `./<script>`.

```bash
cd "/srv/projects/second-brain/Sovereign AI Workstation/src/plymouth"

sudo bash prepare_boot_graphics.sh                        # 1. read-only: amdgpu + Navi 31 firmware in every initrd?
sudo bash prepare_boot_graphics.sh --apply --dry-run      #    only if 1 reported FAIL
sudo bash install_plymouth_theme.sh --grub-bg theme/background-wide.png --dry-run   # 2. read the plan
sudo bash install_plymouth_theme.sh --grub-bg theme/background-wide.png             # 3. apply (guarded)
# 4. Ctrl+Alt+F3, log in, then:
sudo bash verify_plymouth_theme.sh --preview              #    renders 15 s; press Esc to test the details view
sudo bash verify_plymouth_theme.sh                        # 5. read-only checks, then reboot
```

Drop `--grub-bg` to leave the GRUB menu as it is. Add `--quiet-boot` to hide the kernel and systemd console text before and after the splash: it adds `quiet loglevel=3 vt.global_cursor_default=0` to `GRUB_CMDLINE_LINUX_DEFAULT` and records the original value for rollback. Esc during boot and `journalctl -b` still show everything.

Rollback: `sudo bash uninstall_plymouth_theme.sh` (add `--dry-run` to see
the plan). It restores `plymouthd.conf` `Theme=`, the `default.plymouth`
alternative and its mode, and the three GRUB keys to their values before
the **first** install, leaving other GRUB edits alone.
`prepare_boot_graphics.sh --revert` undoes only what `--apply` added.

## Ansible

`../sovereign-workstation-setup/sovereign-boot.yml` reaches the same end state declaratively, from the same `theme/` files:

```bash
cd "/srv/projects/second-brain/Sovereign AI Workstation/src/sovereign-workstation-setup"
ansible-playbook -K sovereign-boot.yml --check --diff    # on quantum as deployed: expect changed=0
ansible-playbook -K sovereign-boot.yml                   # e.g. after a reinstall; -e sovereign_boot_quiet=false etc.
```

It uses the same preflight checks as the scripts (initramfs-tools, `script.so`, amdgpu in the initrd), the same command-line merge rule, and the same `original.env`, so `uninstall_plymouth_theme.sh` rolls back either route. After a change it rebuilds GRUB and all initrds through handlers, then checks that the theme is in every initrd.

## How theme selection works on this host

Two mechanisms exist, and the live host had them disagreeing on 24 Sep 2026:

- `/etc/plymouth/plymouthd.conf` `[Daemon] Theme=` → `tribar` (text-only theme)
- `default.plymouth` alternative → `bgrt`

`Theme=` in `plymouthd.conf` wins, so the current splash is tribar (text mode). The
installer sets both to `sovereign-boot` and then checks that the theme's
files are inside every `/boot/initrd.img-*`, since the splash is drawn from the initrd.

## Native resolution

- **GRUB:** `GRUB_GFXMODE="<WxH>,auto"`. `<WxH>` is the connected monitor's
  preferred DRM mode (3440x1440 on `quantum`). GRUB can only use modes the
  GPU's UEFI GOP offers. If 3440x1440 is not among them GRUB falls back to
  `auto` and stretches the background. Check with `videoinfo` at the GRUB
  prompt (`c` in the menu).
- **Kernel hand-off:** `GRUB_GFXPAYLOAD_LINUX="keep"` avoids a mode switch.
- **Plymouth:** the resolution comes from amdgpu's KMS, which must be in the
  initrd with its firmware (`psp_13_0_0`, `dcn_3_2_0` for Navi 31).
  `prepare_boot_graphics.sh` checks this. The running system reports
  `fb0 = amdgpudrmfb`, which confirms KMS *after* boot, not that amdgpu is in the initrd.

## Tuning

At the top of `theme/sovereign-boot.script`: `SPINNER_Y`, `SPINNER_SIZE`,
`SPIN_SPEED` (negate if the spinner's tail leads, since the rotation direction of
`Image.Rotate` is unverified), fade speeds. Re-run the installer after edits.

## Known limits

- Layout is computed from `Window.GetWidth()/GetHeight()`. On `quantum`'s three displays it rendered correctly on each (preview, 24 Sep).
- SDR only. Plymouth draws 8-bit sRGB and sends no HDR metadata, so the boot splash is SDR and the monitors switch to HDR when KWin starts. If you preview from a console while the Plasma session has HDR on, colours can look washed out because the HDR connector state left behind by KWin may still be active. A real boot is not affected.
- `--preview` must run from a text console. While Plasma holds the display,
  plymouthd cannot draw.
- Unverified on this build: `plymouthd --debug-file`, `Image.Rotate`
  direction, GOP support for 3440x1440.
