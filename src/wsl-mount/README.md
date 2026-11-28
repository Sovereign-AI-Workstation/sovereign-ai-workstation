---
type: runbook
subject: "Cross-OS disk sharing: which physical disks may be attached to WSL2"
artifact: code-readme
status: proposed — awaiting an operator decision
owner: Valdemar Lemche
concepts: [dual-boot, wsl2, data-sovereignty, zero-trust, secrets]
tags: [operations, runbook, wsl2, dual-boot, secrets, storage]
sources:
  - "[Findings 2026-09-25 - Bluetooth HID and Cross-OS Disk Exposure](../../Review/Findings%202026-09-25%20-%20Bluetooth%20HID%20and%20Cross-OS%20Disk%20Exposure.md)"
  - "[Risk Register](../../Architecture/Risk%20Register.md)"
  - "[03_Windows_and_WSL2_Physical_Drive_Mounting](../../Handbook/03_Windows_and_WSL2_Physical_Drive_Mounting.md)"
  - "Sovereign AI Workstation - Operator Reference"
date: 2026-09-25
---

# Cross-OS disk sharing

This directory replaces `Mount-Kubuntu.ps1` from Handbook Ch 3. **Nothing here
is deployed, and the replacement script attaches nothing until a policy
decision is recorded in it.** That is deliberate — see *The decision* below.

## The finding

Handbook Ch 3 §3 runs, from an elevated Windows shell:

```powershell
wsl --mount \\.\PHYSICALDRIVE1 --bare
wsl --mount \\.\PHYSICALDRIVE2 --bare
```

`PHYSICALDRIVE1` is the Samsung 860 EVO, which per the Operator Reference
storage map carries `/` (150 GiB ext4), `/boot/efi` and `/srv/datalake`.
`--bare` hands the whole block device to the WSL2 VM. Inside that VM a real
Linux kernel mounts ext4 with correct POSIX semantics, and root is one `sudo`
away by default.

The consequence is specific rather than theoretical. Risk Register §6 and
Operator Reference defect **D1** both rest on the same control: credentials in
`root:root` `0600` files injected by systemd — `/etc/credstore/openclaw.github-token`,
`ImportCredential=`. File mode protects a file from unprivileged users **of the
same kernel**. It protects nothing from root in another kernel holding the raw
device. So from the Windows side:

- `/etc/credstore/*` is readable.
- step-ca's root key material under `/etc/step-ca/certs/` is readable. That is
  the trust anchor for every mTLS site on this host.
- With write access, systemd units and `/etc` on the Linux root are modifiable,
  which makes a Windows-side compromise a path to root on the host that
  terminates the boundary.
- `/boot/efi` gains a second writer, compounding the existing finding that
  os-prober located Windows Boot Manager on `/dev/sda1`.

Integrity risk is *lower* than a third-party Windows ext4 driver would pose,
because WSL2 uses a real Linux kernel with correct journal handling.
Confidentiality and tamper exposure are not reduced at all.

There is a second, quieter defect: Windows disk indices are not stable. Selecting
by `PHYSICALDRIVE<n>` means a hardware change silently re-points the passthrough
at a different disk.

## The decision

No data-classification and egress policy exists for this host — Operator
Reference §4.1 calls it the single most important missing document. Which
volumes may cross the OS boundary is part of that policy, so this directory
proposes the rule and does not impose one.

The design cannot have both cross-OS ext4 sharing and file-mode-based secret
protection on the same disk. Pick per disk:

1. **Never attach the disk carrying `/`, `/boot/efi` and the credential store.**
   Not negotiable if `0600` is to mean anything.
2. **Check whether WSL is needed at all.** `/srv/projects` and `/srv/corpora`
   are already `ntfs3`, and `fmask` already makes them world-readable. Windows
   reads them natively, with no passthrough and no raw block access. If those
   are the volumes you actually want, delete the passthrough rather than fixing
   it.
3. **If ext4 sharing is genuinely required**, move that volume off the root
   disk. `/srv/datalake` (781 GiB) currently shares the 860 EVO with `/`.
   Attaching a disk exposes every partition on it, so partition-level scoping is
   not a control — the allowlist is per disk.
4. **Until 1–3 hold**, state wherever `0600` is claimed as a control that it
   protects against local unprivileged Linux users only. Secrets needing more
   belong in Databunker, or on a volume Windows cannot reach.

There is also a documentation defect to close either way:
`Claude outputs/project-instructions.md` line 9 asserts that Windows "never
mounts the Linux disks". Handbook Ch 3 and the live arrangement both contradict
it, so it is the losing document.

## Layout

```
check-cross-os-exposure.sh    Linux, read-only. Classifies every disk as
                              [UNSAFE] or [shareable], lists volumes Windows
                              already reads natively, and prints the allowlist
                              to paste into the PowerShell script.
Mount-SharedDisks.ps1         Windows, elevated. Attaches only allowlisted
                              serials. Empty allowlist attaches nothing.
```

## Use

On Linux first, because it is the only side that knows what each disk carries:

```bash
sudo bash "/srv/projects/second-brain/Sovereign AI Workstation/src/wsl-mount/check-cross-os-exposure.sh"
```

Exit status is the number of disks that carry secrets and are still in the
passthrough. Then on Windows, from an elevated shell:

```powershell
powershell -ExecutionPolicy Bypass -File Mount-SharedDisks.ps1 -List     # correlate serials
powershell -ExecutionPolicy Bypass -File Mount-SharedDisks.ps1 -WhatIf   # confirm intent
powershell -ExecutionPolicy Bypass -File Mount-SharedDisks.ps1
```

Windows and Linux sometimes report the same drive's serial with different
padding or byte order. `-List` exists for that correlation; where the serials
disagree, match on model plus size and record the decision here.

Detach with `wsl --unmount <DeviceID>`, or `wsl --unmount` for all.

## Status

| Piece | State |
| :--- | :--- |
| `check-cross-os-exposure.sh` | `bash -n` and `shellcheck -S warning` clean. **Not yet run on quantum** |
| `Mount-SharedDisks.ps1` | **Not run, and not testable from here** — no Windows host was available. Treat as a draft until it has been run with `-List` and `-WhatIf` |
| `$AllowedSerials` | **Empty.** The script refuses to attach anything until the operator fills it in |
| Handbook Ch 3 | Still documents the unsafe script. Update it once the rule above is chosen |
| `Mount-Kubuntu.ps1` | Still whatever is on the Windows host. Nothing here has removed it |
