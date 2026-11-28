---
type: runbook
subject: "Bluetooth HID path: single shared controller, BlueZ settings, resume recovery"
artifact: code-readme
status: partially deployed 2026-09-25
owner: Valdemar Lemche
concepts: [workstation, operations, bluetooth, input, suspend]
tags: [operations, runbook, bluetooth, hid, udev, systemd]
sources:
  - "[Findings 2026-09-25 - Bluetooth HID and Cross-OS Disk Exposure](../../Review/Findings%202026-09-25%20-%20Bluetooth%20HID%20and%20Cross-OS%20Disk%20Exposure.md)"
  - "[Risk Register](../../Architecture/Risk%20Register.md)"
  - "Sovereign AI Workstation - Operator Reference"
date: 2026-09-25
---

# Bluetooth HID on quantum

The keyboard is a Keychron K1 Pro (`AA:BB:CC:00:00:02`), BR/EDR only, bonded on
slot 3. The controller is an Asus BT500 (Realtek RTL8761B, `0b05:190e`). The
onboard Intel AX200 Bluetooth function (`8087:0029`) is
deliberately off the bus, because Windows supports one controller at a time and
the BT500 is the one shared between both OSes. Its Wi-Fi side is PCIe and is
unaffected.

Full evidence and the ruled-out hypotheses are in
[Findings 2026-09-25 - Bluetooth HID and Cross-OS Disk Exposure](../../Review/Findings%202026-09-25%20-%20Bluetooth%20HID%20and%20Cross-OS%20Disk%20Exposure.md). Do not
re-chase RF, initramfs or autosuspend: all three were measured and cleared.

## Layout

```
81-disable-intel-bt.rules     -> /etc/udev/rules.d/          keep one controller, not two
btusb-no-autosuspend.conf     -> /etc/modprobe.d/            replaces two duplicate files
bluetooth-resume.service      -> /etc/systemd/system/        fires on the way out of S3/S4
bluetooth-resume.sh           -> /usr/local/sbin/ (0755)     restart, optional btusb reload
check-bluetooth-hid.sh        read-only triage, 7 sections, exit = failed checks
CHANGE_RECORD.md              what was actually done to the host, and when
```

Deployed by `../sovereign-workstation-setup/bluetooth-hid.yml`, which reads
these files so the playbook and the artifacts cannot drift apart.

## Deploy

```bash
cd "/srv/projects/second-brain/Sovereign AI Workstation/src/sovereign-workstation-setup"
ansible-playbook -K bluetooth-hid.yml --check --diff
ansible-playbook -K bluetooth-hid.yml
```

The playbook restarts `bluetooth.service`, which drops the keyboard for a
moment. Have the keyboard on Cable, or a second keyboard attached, before
running it. `-e bt_hid_restart_bluetooth=false` defers that to the next boot.

It writes pre-change copies of everything it touches into
`/var/backups/pre-bluetooth-hid-<timestamp>/` (0700), per the Operator
Reference §6 D12 convention while no snapshot tool is installed.

Options worth knowing:

| Variable | Default | Effect |
| :--- | :--- | :--- |
| `bt_hid_deauthorize_intel_now` | `false` | Take the Intel controller off the bus immediately rather than at next boot. Refused while a bond exists and an Intel adapter is still present, so it cannot orphan the keyboard |
| `bt_hid_resume_reload_module` | `false` | Make the resume helper unload and reload `btusb`, so a Realtek controller that returns from S3 in ROM mode gets its firmware downloaded again. Try the plain restart first |
| `bt_hid_restart_bluetooth` | `true` | Whether to restart `bluetoothd` at the end |
| `bt_hid_update_initramfs` | `false` | Not needed here: `btusb.ko` is not in this host's initramfs (verified with `lsinitramfs`), so the modprobe file takes effect without regeneration |

## Verify

```bash
bash "/srv/projects/second-brain/Sovereign AI Workstation/src/bluetooth-hid/check-bluetooth-hid.sh"
sudo bash "/srv/projects/second-brain/Sovereign AI Workstation/src/bluetooth-hid/check-bluetooth-hid.sh"
```

Without `sudo` the bond-on-disk check is skipped; everything else runs. Exit
status is the number of failed checks.

Then the part that is still unproven:

```bash
systemctl suspend      # wake with the mouse, press a key, wait
journalctl -b -u bluetooth --no-pager | grep -viE 'MediaEndpoint|Player' | tail -20
```

Reconnect should take seconds. `Host is down (112)` or
`Authentication Failed (0x05)` after resume means the plain restart was not
enough — re-run with `-e bt_hid_resume_reload_module=true`.

## Rollback

| Change | Undo |
| :--- | :--- |
| Intel controller off the bus | Find it first — bus paths move: `D=$(grep -l 8087 /sys/bus/usb/devices/*/idVendor \| head -1 \| xargs dirname)`, then `echo 1 \| sudo tee "$D/authorized"` for now; delete `/etc/udev/rules.d/81-disable-intel-bt.rules` and `sudo udevadm control --reload` permanently |
| `btusb` configuration | Restore from the backup directory. The two legacy files it replaced are copied there |
| BlueZ settings | Restore `main.conf` from the backup directory, then `sudo systemctl restart bluetooth` |
| Resume unit | `sudo systemctl disable --now bluetooth-resume.service`, then remove the unit, the script and `/etc/default/bluetooth-resume` |

## Status of each piece

| Piece | State |
| :--- | :--- |
| Bond on the BT500, slot 3 | **Working** since 2026-09-25 after `/var/lib/bluetooth` was cleared and the host rebooted |
| `FastConnectable = true`, `JustWorksRepairing = always` | **Applied on the host** by hand 2026-09-25. Now also owned by the playbook |
| `81-disable-intel-bt.rules` | **On the host**, and confirmed effective across a reboot (only `hci1` present). Now owned by the playbook |
| `btusb-no-autosuspend.conf` | **Not yet on the host.** The host still carries the two duplicate files |
| `bluetooth-resume.service` | **On the host, enabled, untested.** The version here supersedes it: the host's unit calls `systemctl restart bluetooth` directly, this one calls the helper script so the module reload is available |
| `bluetooth-resume.sh` | **Not yet on the host**, so the host's enabled unit currently points at a script that does not exist. Deploy the playbook or revert the unit |
| `check-bluetooth-hid.sh` | `bash -n` and `shellcheck -S warning` clean. **Not yet run on quantum** |

> The fifth and sixth rows are live drift introduced on 2026-09-25 and should be
> closed on the next run. The unit on the host was created before the helper
> script existed.

## Operational rules

**First check on any "Bluetooth is broken" is whether the keyboard is on the
air.** Windows sessions leave the K1 Pro's switch on **Cable**, and booting
Linux with it there produces silence that looks exactly like a stack fault:

```bash
bluetoothctl --timeout 10 scan on | grep -i keychron
```

No output means the switch or the battery. Nothing in `/etc/bluetooth` is worth
reading until that produces a hit.

- Bonds live per adapter under `/var/lib/bluetooth/<adapter-MAC>/`. Changing
  controller invalidates every pairing. The keyboard must then be put back into
  pairing mode — hold `Fn`+slot for four seconds until the LED flashes **fast** —
  because entering pairing mode is what overwrites the key it stores for that
  slot. A slow flash is reconnect mode and will loop forever against a host
  that has no matching key.
- Let the keyboard initiate reconnection. It is `Trusted`. A host-initiated
  `connect` to a sleeping QMK board returns `Host is down` by design.
- `bluetoothctl` has no comment syntax. A trailing `#` comment is parsed as
  arguments and the command is silently rejected, printing nothing at all.
- `ClassicBondedOnly` stays `true`. Setting it `false` reopens the
  CVE-2023-45866 unauthenticated HID injection class on an adapter that is
  discoverable and pairable. The playbook refuses to proceed if it is `false`.
- Windows uses the keyboard by cable only, so no pairing slot is contested and
  the dual-boot link-key problem does not apply on this host.

## Known defects not fixed here

- **RTL8761B firmware.** `Bluetooth: hci1: unexpected cc 0x0c2d length: 3 < 4`,
  once per second while connected. Opcode `0x0C2D` is
  `HCI_Read_Transmit_Power_Level`, whose Command Complete must be four bytes and
  the controller returns three. Something polls it every second, most likely the
  Plasma Bluetooth applet's signal indicator. Log noise, not a link fault: it
  only occurs while a connection is up. Only a firmware update fixes it.
- **The lock screen.** Not solvable by configuration. The K1 Pro's switch is
  Cable / Off / Bluetooth, so it cannot be wired and on Bluetooth at once, and
  the link is not up when the lock screen appears. Keep a second wired keyboard
  for unlocking. Disabling lock-on-resume is rejected — Risk Register §13.
- **Permanently discoverable adapter.** `DiscoverableTimeout: 0`. Risk Register
  §12. The check script flags it; nothing here changes it, because the fix
  belongs with a decision about pairing windows.
