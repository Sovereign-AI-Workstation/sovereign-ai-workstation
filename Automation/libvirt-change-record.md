---
type: change-record
subject: "libvirt/KVM on quantum for a Windows 11 guest"
artifact: change-record
status: applied
owner: Valdemar Lemche
concepts: [libvirt, kvm, qemu, polkit, apparmor, storage]
tags: [automation, ansible, virtualisation, guarded]
sources:
  - "src/ansible/roles/libvirt/"
  - "resolute archive debs, libvirt 12.0.0-1ubuntu5 (maintainer scripts, units, AppArmor profiles), read 2026-10-20"
  - "Operator Reference"
  - "Live host 20 Oct 2026: three make libvirt runs (19:57 check, 19:58 apply, 20:06+ apply), logs/ansible.log"
date: 2026-10-20
---

# Change: libvirt/KVM (system mode) with images on q_vm

- **Intent:** a working `qemu:///system` for a Windows 11 guest (Visio, Access) that is in place but not running. Done means `make libvirt` converges, the smoke guest passes and `make verify-libvirt` passes.
- **Class:** guarded. It adds a root daemon that writes an AppArmor profile per guest and that can be handed any host block device, and it changes who can reach that daemon.
- **Touches:** packages (`libvirt_packages`), `/etc/libvirt/libvirtd.conf` (`auth_unix_rw`), `/etc/systemd/system/libvirtd.socket.d/50-quantum-access.conf`, `/etc/default/libvirt-guests`, the `libvirt` group, `libvirtd-tcp/tls.socket` (masked), `/srv/vm` (root:root 0755), `/srv/vm/images` (pool `default`, root 0711), `/srv/vm/iso` (pool `iso`, operator 0755), the libvirt network `default` (kept off).
- **Not touched:** fstab, boundary services, Caddy, the gateway, nftables.

## Findings from the 26.04 packages

Each of these was read from the resolute debs, not observed on the host.

1. `libvirt-daemon-driver-qemu` postinst adds **every member of `sudo`** to `libvirt` on every configure, upgrades included. `60-libvirt.rules` gives the group passwordless `org.libvirt.unix.manage`, and the socket is `0660 root:libvirt` with `auth_unix_rw = "none"`. On a stock install that makes operator passwordless root.
2. `libvirt-daemon-config-network` puts the NAT network `default` in autostart on first install. When libvirtd starts from the postinst, that brings up virbr0, dnsmasq on 192.168.122.1:53/67 (a non-loopback listener, Invariant 3) and `net.ipv4.ip_forward=1` for the whole host.
3. 26.04 ships the monolithic `libvirtd` (`libvirtd.socket`), not the modular `virtqemud`.
4. The `virt-aa-helper` profile allows `/{media,mnt,opt,srv}/** r`, so images under `/srv/vm` need no AppArmor change.
5. Ubuntu's own `/var/lib/libvirt/images` is `root:root 0711`, which answers the original question: images are owned by libvirt-qemu per guest through `dynamic_ownership`, not by the user.

## Decisions encoded (host_vars)

- `libvirt_access: polkit`. The socket is 0666 with `auth_unix_rw = "polkit"`, and operator is removed from `libvirt`. virt-manager asks for the admin password through the KDE agent (`auth_admin_keep`). Background processes running as operator are refused, and verify proves this from a `systemd-run --user` scope. `group` is the Ubuntu default and the fallback.
- `libvirt_default_network: false`. Guests get passt NICs (virt-manager: Network source "Usermode networking", backend passt). Turning the NAT network on is a declared Invariant 3 exception and turns on forwarding.
- Pool `default` is moved to `/srv/vm/images`, so virt-manager never creates disks on the 250 GB root.

## Pre-checks

| Command | Expected |
| :--- | :--- |
| `findmnt -no LABEL,FSTYPE /srv/vm` | `q_vm ext4` |
| `ls -l /dev/kvm` | character device (SVM on in the BIOS) |
| `ls /usr/sbin/policy-rc.d` | absent |
| `dpkg -l 'libvirt*' 'qemu-system*' \| grep ^ii` | what "partly installed" means today |
| `virsh -c qemu:///system pool-list --all; virsh -c qemu:///system list --all` (with sudo) | any pre-existing pools or guests, so the role's refusals make sense |

## Backup

Nothing stateful exists yet. If `virsh list --all` shows guests, `sudo cp -a /etc/libvirt /etc/libvirt.$(date +%F-%H%M)` first. `libvirtd.conf` gets a `.bak` from the role.

## Steps

```bash
cd ~/src/github/LemcheNET/workstation/src/ansible
make plan-libvirt     # dry run; read the diff
make libvirt          # guarded: shows the diff again and asks
```

Packages are installed under a temporary `/usr/sbin/policy-rc.d` (`exit 101`), so nothing starts before it is configured. The default network's autostart link is removed in the same block, and `always` removes policy-rc.d again.

## Verification

`make verify-libvirt` checks the following:

- `libvirtd.service` and `libvirt-guests.service` are enabled, the sockets are active, and tcp/tls are masked.
- Neither libvirtd nor dnsmasq has a TCP or UDP listener.
- `qemu.conf` VNC/SPICE listen settings are unset or 127.0.0.1.
- The socket mode, `auth_unix_rw` and group membership match `libvirt_access`. `pkcheck --action-id org.libvirt.unix.manage` for operator's own process, without `--allow-user-interaction`, returns 2 "authentication required" (polkit) or 0 (group). It never shows a dialog.
- Both pools are running, autostarted and on q_vm.
- The `default` network matches the declaration.
- The report shows `ip_forward` and that OVMF Secure Boot firmware is present.

The apply run also runs the smoke guest: a transient q35 guest with OVMF Secure Boot and enrolled keys, a swtpm TPM 2.0, a 64 MiB qcow2 in pool `default` and a passt NIC. It must stay running for 5 s under an enforcing `libvirt-<uuid>` label, with no AppArmor denial for libvirt, virt-aa-helper, swtpm, passt or qemu. Everything it creates is removed afterwards.

## Rollback

- Trigger: virt-manager can't connect after authenticating, or the smoke test fails in a way that can't be fixed forward.
- Command: `ansible-playbook playbooks/libvirt.yml -e libvirt_state=absent`. This tightens the socket first and then sets auth back to none (Ubuntu's model). Add `-e libvirt_remove_packages=true` to also remove the packages (not purged). `/srv/vm`, pools and guests are never touched.

## Run log (20 Oct 2026)

| Time | Run | Result |
| :--- | :--- | :--- |
| 19:57 | dry run | Clean. Starting point: libvirt-daemon-system, libvirt-clients, virtinst, virt-manager, swtpm, swtpm-tools missing; QEMU, OVMF, passt already present. `/srv/vm` was **operator:operator 0700** (changed by hand after the reinstall), set back to root:root 0755 |
| 19:58 | apply | Everything up to the smoke test applied: packages under `policy-rc.d`, autostart link removed, polkit access, admin_user out of `libvirt`, tcp/tls masked, pool `default` on `/srv/vm/images`, pool `iso`. The role's own root `virsh` calls worked after the polkit switch. **Smoke failed:** `<graphics type='none'/>` is invalid in libvirt 12.0 (`Invalid value for attribute 'type'`). Fixed: no `<graphics>` element = headless |
| 20:06 | dry run | **Failed in verify:** an inline `X if c else Y` in an `assert` conditional does not parse on the host's ansible-core (it is wrapped in `{% if %}`); it passed off-host on 2.21.5. Rewritten as `(A and …) or (B and …)`. The `systemd-run --user` probe was replaced by `pkcheck` (below) |
| after 20:06 | apply | **Green.** Smoke guest ran under an enforcing `libvirt-<uuid>` label with OVMF Secure Boot + enrolled keys, swtpm TPM 2.0, qcow2 on q_vm and a passt NIC, no AppArmor denials; verify passed |

Measured, not assumed: polkit lets root through without a prompt; passt works as a system-mode backend under AppArmor; `journalctl --since @<epoch>` works.

### Why the probe changed

polkit maps a process with no logind session (a `systemd --user` scope) to the user's display session. The verify step's connection attempt from `systemd-run --user` would therefore have raised a password dialog on the desktop, not been refused silently. `pkcheck` without `--allow-user-interaction` asks the same question and never prompts.

### Finding LV-1: polkit prompts from the desktop (closed 20:45)

After the install, and again after a reboot, the desktop repeatedly showed "System policy prevents management of local virtualized systems" (`org.libvirt.unix.manage`). A per-user `libvirtd --timeout=120` (`qemu:///session`) was running at the same time.

- polkit's journal named the caller: `FAILED to authenticate … for unix-process:27136:… [virsh -c qemu:///system list --all --name] (owned by unix-user:operator)`, five times in the same second.
- The per-user daemon's cgroup was `…/session.slice/plasma-plasmashell.service`.
- Source: the third-party `plaintop` widget (`~/.local/share/plasma/plasmoids/org.s1dd1.plaintop`, v0.5). Its `contents/code/services.sh` polls the system instance read-write, then falls back to the session instance, which spawned the per-user daemon.

Fix: both `virsh` calls in `services.sh` now pass `--readonly`, which uses `libvirt-sock-ro` (no polkit; it can list but not manage). The original is beside it as `services.sh.2026-10-20-2045.bak`. This is a local patch to a third-party widget: an update from the KDE Store overwrites it. Re-apply it then, or get it fixed upstream.

Rule: anything that only reads libvirt state uses `virsh --readonly`. A prompt from anything else is worth the same investigation (`sudo journalctl -b -u polkit | grep org.libvirt`).

## Windows 11 guest: decisions (20 Oct)

The role defines no guest. These are the settings the guest is created with in virt-manager, written down so a reinstall can reproduce it. If the guest becomes permanent, declare it in the role.

**Before building it:** confirm that the employer's Intune/Entra policy accepts a VM with a software TPM. It may require hardware attestation, flag virtual devices, or keep them out of Autopilot and conditional access. If it doesn't accept one, nothing below matters.

| Setting | Value | Why |
| :--- | :--- | :--- |
| Connection | `qemu:///system` (virt-manager: "QEMU/KVM", not "user session") | Pools, AppArmor confinement and the backup apply only here. virt-manager falls back to the session instance (`~/.local/share/libvirt/images`) when it cannot open the system socket |
| Disk | qcow2 in pool `default` (`/srv/vm/images`), virtio-scsi, `cache='none' io='native' discard='unmap'` | **Not a raw LV.** The gain (no qcow2 + ext4 layer) is small next to the SATA SSD and the double encryption, and is unmeasured. An LV would need free extents in vg_sata, manual disk prep and a `<disk type='block'>` outside any pool. A libvirt `logical` pool on vg_sata is ruled out: it would list q_sync, q_vm and q_scratch as deletable volumes. BitLocker's default "used space only" plus TRIM through `discard='unmap'` keeps the qcow2 thin. Revisit with fio in the guest if I/O becomes a problem |
| Firmware | OVMF `OVMF_CODE_4M.secboot.fd`, MS keys enrolled | Windows 11 Secure Boot |
| TPM | `tpm-crb`, emulator (swtpm), 2.0 | Windows 11 requirement; BitLocker seals its key to it |
| NIC | Usermode (passt), virtio | The NAT network is off by design |
| Drivers | virtio-win ISO in `/srv/vm/iso` (not packaged in Ubuntu), or SATA + e1000e for the install | |
| BitLocker | Required by the employer. Recovery key escrowed to Entra ID; check after the first encryption | A lost vTPM state means recovery-key boot |

## Guest backup and restore

**What:** `libvirt-guest-backup.timer` (daily 03:40, `Persistent=true`) runs `/usr/local/sbin/libvirt-guest-backup` as root. For each persistent guest that is **shut off** it writes `/var/backups/libvirt/<guest>/<timestamp>/` containing:

- `domain.xml` (`--inactive --security-info`)
- `disk-<target>.<ext>` (file-backed disks, sparse copy)
- `nvram.fd` (OVMF variables)
- `swtpm.tar` (`/var/lib/libvirt/swtpm/<uuid>`)
- `SHA256SUMS`

A set is assembled in `.partial-<ts>` and moved into place only if the guest is still shut off afterwards. A running guest is skipped and logged. The two newest sets are kept (`libvirt_backup_keep`). Block disks are reported but not copied.

**Why the TPM state matters:** BitLocker seals its key to the vTPM, so the disk without `swtpm.tar` opens only with the recovery key. That also means a set contains the ciphertext **and its key** (Risk Register §37). It is root 0700 on q_backups (LUKS2) and nowhere else.

**Not covered:** a guest that is never shut off at 03:40 is never backed up. Shut it down after use; `make verify-libvirt` reports the newest set per guest, or `NO BACKUP YET`.

**Restore (untested, needs a guest to try it on).** Run as root, with the guest undefined or shut off and `G`, `S` set in this block:

```bash
G=win11; S=$(ls -1d /var/backups/libvirt/$G/2* | tail -1)          # newest set; pick another by name
(cd "$S" && sha256sum -c SHA256SUMS)                                  # stop here on any mismatch
UUID=$(sed -n 's|.*<uuid>\(.*\)</uuid>.*|\1|p' "$S/domain.xml")
DISK=$(sed -n "s|.*<source file='\([^']*\)'.*|\1|p" "$S/domain.xml" | grep '^/srv/vm/images/' | head -1)
NVRAM=$(sed -n 's|.*<nvram[^>]*>\([^<]*\)</nvram>.*|\1|p' "$S/domain.xml")
cp --sparse=always "$S"/disk-*.qcow2 "$DISK"                          # one disk; repeat per target if more
cp "$S/nvram.fd" "$NVRAM"
rm -rf "/var/lib/libvirt/swtpm/$UUID" && tar -C /var/lib/libvirt/swtpm -xf "$S/swtpm.tar"
virsh -c qemu:///system define "$S/domain.xml"
virsh -c qemu:///system pool-refresh default
virsh -c qemu:///system start "$G"                                   # BitLocker should NOT ask for the recovery key
```

The restore test is done when Windows boots without asking for the recovery key. Record the date here.

## Sync

- [x] `roles/libvirt/`, `playbooks/libvirt.yml`, Makefile step `libvirt` (+ `plan-`, `verify-`, `redo-`), README, host_vars
- [x] Makefile drift tables: `PLAY_libvirt := libvirt.yml`, `VFY_libvirt := libvirt-preflight,libvirt-verify` (by hand 20 Oct; the patch's hunk 2 predated the drift patch)
- [x] Operator Reference: change log, §3, §6 (LV-1), §7, §8, §9.5
- [x] Risk Register §35 (libvirt socket and the `libvirt` group), §36 (a guest is an egress path outside the gateway)
- [x] Handbook Ch 3: marked superseded (dual boot removed 18 Oct; Windows is now a libvirt guest)
- [x] LV-1: the `plaintop` widget; patched to `virsh --readonly` (local, not role-managed)
- [x] Guest backup: `tasks/backup.yml`, timer, verify report (untested: no guest yet)
- [ ] Restore test, once the guest exists
- [ ] The Windows 11 guest itself is not defined by the role (virt-manager, by hand). If it becomes permanent, declare it (a `libvirt_guests_defined` list or its own role) so a reinstall reproduces it

## Status

**Applied and verified on quantum, 20 Oct 2026.** Two defects in the first version were found on the host and fixed the same evening (run log above). Not yet exercised: a real Windows 11 install, `libvirt-guests` at host shutdown, a reboot (pool autostart, network staying off), and a libvirt package upgrade, which re-adds operator to `libvirt`.
