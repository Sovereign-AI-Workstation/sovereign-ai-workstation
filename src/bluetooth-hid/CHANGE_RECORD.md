# Change record — Bluetooth HID

Chronological, host-facing. "On host" means the live state of `quantum`, which
beats every document.

## 2026-09-25 — recovering the keyboard

Symptom: the Keychron K1 Pro paired and dropped within seconds, and
host-initiated reconnects failed. Diagnosed over a live session; full evidence
in [Findings 2026-09-25 - Bluetooth HID and Cross-OS Disk Exposure](../../Review/Findings%202026-09-25%20-%20Bluetooth%20HID%20and%20Cross-OS%20Disk%20Exposure.md).

Root cause: a one-sided bond. The keyboard held a link key for the adapter; the
adapter's directory under `/var/lib/bluetooth/` held no device subdirectory at
all, and `ClassicBondedOnly = true` therefore refused the HID control channel
on every attempt. `Reason.Remote` in the BlueZ log was the keyboard hanging up.

Actions taken on the host, by hand, in this order:

| # | Action | Result |
| --: | :--- | :--- |
| 1 | `/etc/bluetooth/main.conf` reverted to defaults, then `FastConnectable = true` and `JustWorksRepairing = always` set | Applied |
| 2 | Asus BT500 (Realtek RTL8761B) added on USB `1-5` | Adapter `hci1` |
| 3 | `/etc/udev/rules.d/81-disable-intel-bt.rules` created; Intel AX200 BT function (USB `1-4`) deauthorized | Confirmed effective across a reboot — only `hci1` present |
| 4 | `/var/lib/bluetooth` cleared and the host rebooted | Both ends built a fresh bond; pairing succeeded and held |
| 5 | Keyboard paired on slot 3 of the BT500 | `[LinkKey] Type=4`, `Trusted=true`, HID SDP `0x1124` present |
| 6 | `bluetooth-resume.service` created and enabled, calling `systemctl restart bluetooth` directly | Enabled, **untested** |

Measured and cleared, so they are not causes: `btusb` autosuspend
(`enable_autosuspend=N`, adapter `power/control=on`), RF margin (eight unrelated
devices heard at −64 to −81 dBm, so the antenna works), Wi-Fi coexistence
(channel 44, 5220 MHz), initramfs (`btusb.ko` absent from the image), and the
dual-boot link key (Windows uses the keyboard by cable only).

Still open after that session: reconnect after resume from S3 took minutes,
with `Host is down (112)` and `Failed to set mode: Authentication Failed (0x05)`.

## 2026-09-25 — this directory created

`src/bluetooth-hid/` and `../sovereign-workstation-setup/bluetooth-hid.yml`
written so the host state above is declarative and reproducible.

Two pieces of drift the playbook is meant to close:

1. The host's `bluetooth-resume.service` calls `systemctl restart bluetooth`
   directly. The unit here calls `/usr/local/sbin/bluetooth-resume.sh`, which is
   **not yet on the host** — so the enabled unit currently points at a missing
   script. Deploy the playbook, or revert the unit, but do not leave it as is.
2. The host still carries both `/etc/modprobe.d/btusb.conf` and
   `/etc/modprobe.d/btusb_disable_autosuspend.conf`. The playbook installs one
   file and removes both.

Nothing in this directory has been applied to the host yet.

## Addendum, 2026-10-03 — USB paths in this file are historical

The internal USB hub was settled on 3 October and the bus paths recorded above
no longer hold. They are left as written because this is a change record, not a
reference; `Operator Reference` §2a carries the current topology.

| Device | Path when recorded | Path 2026-10-03 | Stable identifier |
| :--- | :--- | :--- | :--- |
| Asus BT500 | `1-5` | `5-4` | `0b05:190e` |
| Intel AX200 Bluetooth | `1-4` | `1-4` (unchanged by luck) | `8087:0029` |

`81-disable-intel-bt.rules` matches `ATTR{idVendor}=="8087"` and was unaffected.
Confirmed still in force on 3 October: the device appears in `lsusb` with no
interfaces bound in `lsusb -t`, which is what a deauthorized device looks like.

Both drift items listed above remain open. Nothing in this directory has been
applied to the host.
