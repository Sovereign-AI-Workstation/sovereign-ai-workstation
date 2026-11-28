---
type: note
scope: Reframe
subject: "Findings 2026-09-25 - Bluetooth HID and Cross-OS Disk Exposure"
initiative:
domain:
artifact: review-findings
status: draft
owner: Valdemar Lemche
concepts:
  - workstation
  - operations
  - data-sovereignty
  - zero-trust
tags: [review, findings, bluetooth, dual-boot, wsl2, secrets, workstation]
knowledge_tier: REFERENCE
source_type: review
semantic_weight: 2
capabilities: []
technologies: []
adrs: []
sources:
  - "Sovereign AI Workstation - Operator Reference"
  - "[03_Windows_and_WSL2_Physical_Drive_Mounting](../Handbook/03_Windows_and_WSL2_Physical_Drive_Mounting.md)"
  - "[Risk Register](../Architecture/Risk%20Register.md)"
  - "Live host, 25 Sep 2026: bluetoothctl 5.85, journalctl -b, lsinitramfs, /var/lib/bluetooth"
date: 2026-09-25
aliases: [Bluetooth HID Findings, Cross-OS Disk Exposure, Findings 2026-09-25]
title: Findings 2026-09-25 - Bluetooth HID and Cross-OS Disk Exposure
linter-yaml-title-alias: Findings 2026-09-25 - Bluetooth HID and Cross-OS Disk Exposure
---

# Findings 2026-09-25 - Bluetooth HID and Cross-OS Disk Exposure

Two findings from one session on `quantum`. The first is an input-availability defect, now largely resolved. The second surfaced from a remark made while diagnosing the first, and is a security finding that contradicts the stated design.

All evidence below is live host output, not corpus claims.

---

## Part 1 - Bluetooth HID: Keychron K1 Pro would not hold a connection

### Symptom

The keyboard paired but dropped within seconds, repeatedly, and host-initiated reconnects failed. Prior attempts through the KDE Bluetooth applet reported nothing useful.

### Root cause

**A one-sided bond.** The keyboard held a link key for the adapter's address; the adapter held no bond for the keyboard. `ls /var/lib/bluetooth/AA:BB:CC:00:00:01/` contained only `attributes`, `cache/` and `settings` - directory link count 3, therefore zero bonded devices. With `ClassicBondedOnly = true` in force (the BlueZ default, and `/etc/bluetooth/input.conf` was empty of overrides), the HID control channel could never come up.

The keyboard, being in reconnect mode rather than pairing mode, dialled the host unprompted and then closed the link itself:

```
[CHG] Device AA:BB:CC:00:00:02 Connected: yes
[SIGNAL] BREDR.Disconnected - org.bluez.Reason.Remote, Connection terminated by remote user
```

`Reason.Remote` is the far end hanging up. That is the signature to recognise next time.

```mermaid
sequenceDiagram
    participant K as Keychron K1 Pro (slot 3)
    participant A as Adapter
    participant B as bluetoothd
    K->>A: BR/EDR connect, holds link key for adapter MAC
    A->>B: connection up
    B->>B: look up bond in /var/lib/bluetooth/&lt;adapter&gt;/
    Note over B: no device directory, no link key
    B--xK: HID control channel refused (ClassicBondedOnly=true)
    K->>A: terminate link (Reason.Remote)
    Note over K,B: loop repeats indefinitely
```

### Resolution

`/var/lib/bluetooth` was cleared and the host rebooted, forcing both ends to build a fresh bond in one exchange. Pairing then succeeded and held. The resulting bond is sound: `SupportedTechnologies=BR/EDR;`, `[LinkKey]` `Type=4` (SSP, authenticated), HID SDP record `0x1124` present, `Trusted=true`, `WakeAllowed=true`, device `usb:v3434p0211d0132`.

### Hypotheses ruled out - do not re-chase these

| Hypothesis | Why it is dead |
| :--- | :--- |
| Dual-boot link-key collision | Windows uses the keyboard by cable only. Nothing competes for a pairing slot |
| Weak RF / antenna or GPU interference | A single -77 dBm inquiry sample was over-read. A 30 s scan heard eight unrelated devices at -64 to -81 dBm, so the antenna works and that is simply the ambient floor |
| Wi-Fi / Bluetooth coexistence | Wi-Fi is on channel 44, 5220 MHz. No 2.4 GHz contention from this host's own radio |
| LE-vs-BR/EDR bond mismatch | The bond is BR/EDR with a `[LinkKey]`, as it should be |
| `btusb` autosuspend | `/sys/module/btusb/parameters/enable_autosuspend` reads `N`, and the adapter's USB device reads `power/control=on` |
| `update-initramfs` / Bluetooth in initramfs | `lsinitramfs` shows neither `btusb.ko` nor `rtl_bt` firmware in the image - only the two `modprobe.d` files, which nothing there reads. Regenerating the initramfs has no effect on Bluetooth on this host. Root is not encrypted, so there is no early prompt to serve either |

### Open defects

| Ref | Defect | Evidence | Note |
| :--- | :--- | :--- | :--- |
| BT-1 | Reconnect after resume from S3 takes minutes | `control_connect_cb() ... Host is down (112)`, then `Failed to set mode: Authentication Failed (0x05)`, spanning 22:20:56 to 22:22:29 | `bluetooth-resume.service` created and enabled 25 Sep (**untested**). If insufficient, add a `btusb` module reload so the Realtek firmware is re-downloaded - the RTL8761B has no onboard firmware and may return in ROM mode after S3 |
| BT-2 | Realtek RTL8761B returns malformed HCI responses | `Bluetooth: hci1: unexpected cc 0x0c2d length: 3 < 4`, once per second while connected | Opcode `0x0C2D` is `HCI_Read_Transmit_Power_Level`; its Command Complete must be 4 bytes (status, handle, power) and the controller returns 3. Something polls it every second, most likely the Plasma Bluetooth applet's signal indicator. Log noise, not a link fault - the spam correlates with a **working** connection. Only a firmware update fixes it |
| BT-3 | No wired input path at the lock screen | Observed: password could not be entered after resume | Not solvable by configuration. The K1 Pro's switch is Cable / Off / Bluetooth, so it cannot be wired and on Bluetooth at once. Keep a second wired keyboard for unlocking. Disabling lock-on-resume is **not** an acceptable trade on the host that terminates the mTLS boundary |
| BT-4 | Adapter permanently discoverable and pairable | `Discoverable: yes`, `DiscoverableTimeout: 0x00000000` | See Risk Register |
| BT-5 | Duplicate `btusb` module configuration | `/etc/modprobe.d/btusb.conf` (`=0`) and `/etc/modprobe.d/btusb_disable_autosuspend.conf` (`=n`) | Both are copied into the initramfs; whichever sorts last wins, invisibly. Keep one |

### Operational rules

- The Intel AX200 Bluetooth function (USB `1-4`) is deliberately deauthorized by `/etc/udev/rules.d/81-disable-intel-bt.rules`, because Windows supports only one Bluetooth controller and the Asus BT500 (Realtek, USB `1-5`) is the shared one. Keep the rule and the running `authorized` state in agreement - a manual `authorized=1` survives only until reboot.
- **First check on any future "Bluetooth is broken"** is whether the keyboard is transmitting at all. Windows sessions leave the side switch on **Cable**, and booting Linux with it there produces silence that looks exactly like a stack fault:

```bash
bluetoothctl --timeout 10 scan on | grep -i keychron
```

  No output means the switch or the battery. Nothing in `/etc/bluetooth` is worth reading until that line produces a hit.
- Bonds are stored per adapter under `/var/lib/bluetooth/<adapter-MAC>/`. Changing controller invalidates every pairing, and the keyboard must be put back into pairing mode (`Fn`+slot held 4 s, fast flash) so it writes a key for the new address. Entering pairing mode is what overwrites the keyboard's stored key.
- Let the keyboard initiate reconnection. It is `Trusted`, and host-initiated `connect` to a sleeping QMK board returns `Host is down` by design.
- `bluetoothctl` has no comment syntax. A trailing `#` comment is parsed as arguments and the command is silently rejected - `pair` and `trust` both failed this way during the session with no error printed.
- Settings worth keeping in `/etc/bluetooth/main.conf`: `FastConnectable = true` (shortens post-resume page scan; default is `false`) and `JustWorksRepairing = always` (permits silent re-pairing; default is `never`, which is what allows the one-sided bond above to become permanent). Leave `[Policy]` empty - the stock `ReconnectIntervals` progression `1, 2, 4, 8, 16, 32, 64` is better than the `1, 2, 3` this host previously carried, which made BlueZ give up after roughly 18 seconds.

---

## Part 2 - Cross-OS raw block passthrough defeats the file-mode secret controls

### The contradiction

`Claude outputs/project-instructions.md` line 9 states that Windows 11 "dual-boots from its own NVMe and **never mounts the Linux disks**." That is false, and the corpus contradicts it in its own chapter:

- [03_Windows_and_WSL2_Physical_Drive_Mounting](../Handbook/03_Windows_and_WSL2_Physical_Drive_Mounting.md) §3 ships `Mount-Kubuntu.ps1`, which runs `wsl --mount \\.\PHYSICALDRIVE1 --bare` and `wsl --mount \\.\PHYSICALDRIVE2 --bare` from an elevated Windows shell.
- [sovereign-workstation-component-view](../Handbook/sovereign-workstation-component-view.md) documents the same path as "Raw SCSI Block Passthrough".
- Confirmed by the operator on 25 Sep: root is deliberately left unencrypted so the ext4 partitions can be reached from Windows via WSL2.

Per the source-of-truth order, the live host and Handbook Ch 3 win. The project-instructions line is the losing document.

### Why it matters

`PHYSICALDRIVE1` is the Samsung 860 EVO, which per the Sovereign AI Workstation - Operator Reference storage map carries `/` (150 GiB ext4), `/boot/efi` and `/srv/datalake`. Attaching it `--bare` hands the whole block device to the WSL2 VM, where a real Linux kernel mounts ext4 with correct POSIX semantics - and where root is one `sudo` away by default.

The consequence is specific, not theoretical. Risk Register §6 and Operator Reference defect **D1** both rest on the same control: credentials in `root:root` `0600` files, injected by systemd (`/etc/credstore/openclaw.github-token`, `ImportCredential=`). File mode protects a file from unprivileged users **of the same kernel**. It protects nothing from root in another kernel that holds the raw device. So:

- `/etc/credstore/*` is readable from WSL2.
- step-ca's root key material under `/etc/step-ca/certs/` is readable from WSL2, which is the trust anchor for every mTLS site.
- With write access, systemd units and `/etc` on the Linux root are modifiable from the Windows side, which makes a Windows-side compromise a path to root on the Linux host.
- `/boot/efi` gains a second writer, compounding the already-flagged finding that os-prober located Windows Boot Manager on `/dev/sda1`.

Integrity risk is *lower* than a third-party Windows ext4 driver would pose, because WSL2 uses a real Linux kernel with correct journal handling. Confidentiality and tamper exposure are not reduced at all.

### Proposed rule

The design cannot have both cross-OS ext4 sharing and file-mode-based secret protection on the same disk. Choose per disk:

1. **Never attach `PHYSICALDRIVE1` to WSL2.** The disk that carries `/`, `/boot/efi` and the credential store is not a sharing surface.
2. **Share only volumes that hold no secrets.** `/srv/projects` and `/srv/corpora` are already `ntfs3` and already world-readable by `fmask`, so Windows reads them natively with no WSL involvement and nothing is lost by scoping sharing to them.
3. If ext4 sharing is genuinely required, **move the shared ext4 volume off the root disk** - `/srv/datalake` currently shares the 860 EVO with `/`. Attaching a disk to the WSL2 VM exposes every partition on it, so partition-level scoping is not a control.
4. Until 1-3 hold, treat `0600` on the Linux root as protection against local unprivileged Linux users **only**, and state that scope wherever the control is claimed. Secrets requiring stronger protection belong in Databunker or on a volume Windows cannot reach.

---

## Documentation actions

| Document | Change |
| :--- | :--- |
| `Claude outputs/project-instructions.md` line 9 | Replace "never mounts the Linux disks" with the actual arrangement: Windows reaches the Linux disks through `wsl --mount --bare` per Handbook Ch 3, and root is unencrypted to permit it. Not changed here - it is the governing document and the operator should make the edit deliberately |
| Sovereign AI Workstation - Operator Reference §5 | Add a contradiction row: Windows/Linux disk mounting - project-instructions "never mounts" vs Handbook Ch 3 `Mount-Kubuntu.ps1`. Settle with Ch 3 and the operator's confirmation |
| Sovereign AI Workstation - Operator Reference §6 | Add defects: WSL2 raw passthrough of the root disk defeats `0600` credential controls (couples to D1); Bluetooth adapter permanently discoverable; duplicate `btusb` modprobe files |
| [Risk Register](../Architecture/Risk%20Register.md) | Entries added 2026-09-25 |
| [03_Windows_and_WSL2_Physical_Drive_Mounting](../Handbook/03_Windows_and_WSL2_Physical_Drive_Mounting.md) | Once a rule is chosen, `Mount-Kubuntu.ps1` must stop attaching `PHYSICALDRIVE1`, and the chapter must say why |

## Automation

Written 2026-09-25, not yet applied to the host:

| Path | What it is |
| :--- | :--- |
| `src/bluetooth-hid/` | The udev rule, the single `btusb` modprobe file, the resume unit and its helper script, a read-only triage script, README and CHANGE_RECORD |
| `src/sovereign-workstation-setup/bluetooth-hid.yml` | Guarded playbook deploying the above, with pre-change copies into `/var/backups/pre-bluetooth-hid-<timestamp>/` per the D12 convention |
| `src/wsl-mount/` | `check-cross-os-exposure.sh` (Linux, read-only, classifies every disk as shareable or unsafe) and `Mount-SharedDisks.ps1` (allowlist by serial, attaches nothing until the allowlist is filled in), plus README |

Two pieces of live drift the playbook is meant to close, both introduced on 25 Sep:

1. The host's `bluetooth-resume.service` calls `systemctl restart bluetooth` directly. The unit in `src/` calls `/usr/local/sbin/bluetooth-resume.sh`, which is **not yet on the host** - so the enabled unit currently points at a script that does not exist. Deploy the playbook, or revert the unit; do not leave it as is.
2. The host still carries both `/etc/modprobe.d/btusb.conf` and `/etc/modprobe.d/btusb_disable_autosuspend.conf`. The playbook installs one file and removes both.
