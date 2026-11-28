---
type: note
scope: Review
subject: "Ansible hardware fidelity after the USB hub and SATA reordering"
artifact: findings-2026-10-03
status: draft
owner: Valdemar Lemche
concepts: [ansible, storage, usb, workstation, mlops]
tags: [review, findings, ansible, storage, local-ai]
knowledge_tier: EVIDENCE
source_type: live-host
sources:
  - "Live host, 3 Oct 2026: lsusb, lsusb -t, lsscsi, lsblk, swapon, findmnt --verify, blkid, /sys/class/nvme/*/serial"
  - "Live host, 3 Oct 2026: ansible-playbook --check --diff playbooks/storage.yml -e confirm_apply=true"
  - "Operator Reference §2, §5, §6"
  - "src/ansible/ (role tree, 2026-10-02)"
date: 2026-10-03
title: Findings 2026-10-03 — Ansible hardware fidelity
---

# Findings 2026-10-03 — Ansible hardware fidelity

Review of `src/ansible/` against the live host after the internal USB hub was
settled and the SATA drives were reordered. Read-only, plus one
`--check --diff` run of `playbooks/storage.yml`.

## Verdict

The tree carries no `/dev/sdX` anywhere. Every fstab row is `LABEL=` or a UUID
taken from live facts; the disk-identity check resolves the parent disk from
`ansible_facts.mounts` rather than from a letter; the udev rule for the Intel
Bluetooth controller matches `ATTR{idVendor}`; the OpenLinkHub pre-flight
matches `1b1c:0c3f`. Nothing in the tree needed editing to survive the change.

It survived **two** independent re-enumerations, not one. The NVMe controller
indices flipped as well, which no SATA cable can explain.

## 1. The new baseline

Device letters and NVMe indices as read 3 October 2026. **This supersedes
Operator Reference §2, which now carries the 27 September letters.**

| Disk                      | Serial            | 27 Sep    | 3 Oct         | Carries                                                                                |
| :------------------------ | :---------------- | :-------- | :------------ | :------------------------------------------------------------------------------------- |
| Samsung 860 EVO 1 TB      | `NVME2-SERIAL` | `sdb`     | **`sda`**     | `/boot/efi` (sda1, no label), `/` (sda2, `LABEL=kubuntu_2604`), `/srv/datalake` (sda3) |
| Crucial BX500 120 GB      | `SSD1-SERIAL`    | `sde`     | **`sdb`**     | `[SWAP]`, `LABEL=swap`, UUID `00000000-0000-4000-8000-000000000002`                    |
| WDC WD20EARS 2 TB         | `HDD0-SERIAL` | `sdd`     | **`sdc`**     | `/srv/corpora`, ntfs, `LABEL=Corpora`                                                  |
| Crucial BX500 120 GB      | `SSD2-SERIAL`    | `sdc`     | **`sdd`**     | `/var/lib/containers`, ext4, `LABEL=containers`                                        |
| WDC WD5002AALX 500 GB     | `HDD1-SERIAL` | `sda`     | **`sde`**     | `/var/backups`, ext4, `LABEL=backups`                                                  |
| Samsung 970 EVO Plus 1 TB | `NVME1-SERIAL` | `nvme1n1` | **`nvme0n1`** | `/srv/projects`, ntfs, `LABEL=Projects`                                                |
| WD_BLACK SN7100 2 TB      | `NVME0-SERIAL`    | `nvme0n1` | **`nvme1n1`** | `/media/windows` (p2), WinRE (p3), `LABEL=Windows`                                     |
| Samsung 970 EVO 250 GB    | `SSD0-SERIAL` | `nvme2n1` | `nvme2n1`     | `/var/lib/lancedb`, ext4, `LABEL=lancedb`                                              |

The NVMe index flip is the finding behind the finding: **enumeration order on
this host is not stable across boots for NVMe either**, so by-letter and
by-index addressing is unsafe for every transport, not only SATA.

`findmnt --verify`: 0 parse errors, 0 errors. The ten "cannot detect on-disk
filesystem type" warnings are the unprivileged run, not a defect.

## 2. F1 — the disk-identity assert silently skipped the two disks that moved

Severity: high. `roles/storage_identity/tasks/preflight.yml`.

```
TASK [storage_identity : Assert each volume still sits on the disk it is supposed to]
ok: [quantum] => (item=Projects)
ok: [quantum] => (item=lancedb)
```

Corpora and backups do not appear. They were skipped by

```yaml
when:
  - _parent in ansible_facts.devices
  - (ansible_facts.devices[_parent].serial | default('', true) | trim) | length > 0
```

`ansible_facts.devices[*].serial` is read from `/sys/block/<dev>/device/serial`.
NVMe exposes it; ATA does not. So the check covered the two NVMe volumes and
silently dropped both SATA volumes — the two that had just changed letters.
`display_skipped_hosts = false` in `ansible.cfg` meant nothing was printed.

The comment above the task claims the pre-flight "fails closed". For these two
volumes it fails silent, which is the worse of the two failure modes for a
check whose only purpose is detecting a swapped disk.

`lsblk` reads `ID_SERIAL_SHORT` from udev and is uniform across transports —
the live `lsblk` output shows all eight serials.

### Fix (untested)

Resolve label to parent disk to serial entirely from `lsblk`, which also removes
the dependency on the volume being mounted and so covers swap, `/` and the ESP.

```yaml
# Replaces the two-condition `when` guard. ansible_facts.devices[*].serial comes
# from /sys/block/<dev>/device/serial, which NVMe exposes and ATA does not; on
# 2026-10-03 that silently skipped Corpora (sdc) and backups (sde), the two
# volumes that had just moved. lsblk reads ID_SERIAL_SHORT from udev.
- name: Read the block topology from udev
  ansible.builtin.command:
    argv: [lsblk, --json, --list, --output, "NAME,LABEL,PKNAME,SERIAL"]
  register: storage_lsblk
  changed_when: false
  check_mode: false

- name: Map every partition label to its parent disk and that disk's serial
  ansible.builtin.set_fact:
    _blk: "{{ (storage_lsblk.stdout | from_json).blockdevices }}"

- name: Build label-to-serial
  ansible.builtin.set_fact:
    storage_label_serial: >-
      {{ dict(_blk | selectattr('label', 'string') | selectattr('pkname', 'string')
              | map(attribute='label') | zip(
                _blk | selectattr('label', 'string') | selectattr('pkname', 'string')
                | map(attribute='pkname')
                | map('extract', dict(_blk | map(attribute='name')
                      | zip(_blk | map(attribute='serial')))) )) }}

- name: Assert a serial could be read for every declared volume
  ansible.builtin.assert:
    that: storage_label_serial[item.label] | default('', true) | trim | length > 0
    fail_msg: >-
      No serial resolved for {{ item.label }}. The disk-identity check cannot
      run; do not proceed on the assumption that it passed.
    quiet: true
  loop: "{{ storage_volumes }}"
  loop_control:
    label: "{{ item.label }}"

- name: Assert each volume still sits on the disk it is supposed to
  ansible.builtin.assert:
    that: storage_label_serial[item.label] | trim == item.serial
    fail_msg: >-
      {{ item.label }} sits on a disk reporting serial
      '{{ storage_label_serial[item.label] | trim }}', expected
      '{{ item.serial }}'. The storage layout has changed.
    quiet: true
  loop: "{{ storage_volumes }}"
  loop_control:
    label: "{{ item.label }}"
```

The chained `set_fact` is awkward in Jinja; a 10-line `lsblk -P` parse in a
filter plugin or a small `vars` lookup would read better. Either way the
invariant is: **no volume is ever skipped, and an unreadable serial is a
failure, not a pass.**

## 3. F2 — `/var/lib/lancedb` is guarded by nothing

Severity: high. `roles/workstation_init/defaults/main.yml`.

The comment states the mount "is required again here". It appears in neither
list:

```yaml
init_required_mounts:
  [/srv/projects, /srv/corpora, /var/backups, /var/lib/containers]
init_optional_mounts: [/srv/datalake]
```

`roles/common/defaults/main.yml` pre-creates `/var/lib/lancedb` mode `0775`
owned by `operator`. With `nofail` in fstab and no guard in
`workstation-init.sh`, a drive that fails to enumerate leaves a writable
directory on the root disk and LanceDB writes into it — the defect the
27 September change was supposed to close.

### Fix (untested)

```diff
-init_required_mounts: [/srv/projects, /srv/corpora, /var/backups, /var/lib/containers]
+init_required_mounts: [/srv/projects, /srv/corpora, /var/backups, /var/lib/containers, /var/lib/lancedb]
```

## 4. F3 — H4 closed, by absence

`Operator Reference` §6 H4 can be closed. `/etc/initramfs-tools/conf.d/resume`
does not exist, and swap kept UUID `00000000-0000-4000-8000-000000000002`
across the move, so nothing holds a stale `/dev/sdX` resume path.

The corollary is that no resume target is declared anywhere. Confirm hibernate
is deliberately unconfigured rather than accidentally so:

```bash
cat /sys/power/resume                      # 0:0 means no resume device set
grep -rn RESUME /etc/initramfs-tools/
grep -o 'resume=[^ ]*' /proc/cmdline
```

## 5. F4 — the Corsair chain is two hubs deep

Severity: medium. `roles/openlinkhub/`.

```
Bus 003 root (6p, 480M)
 ├─ Port 005  1462:7c84  MSI MYSTIC LIGHT            3-5
 └─ Port 006  05e3:0608  Genesys Logic hub (4p)      3-6
     └─ Port 003  1a40:0201  Terminus FE2.1 hub (7p) 3-6.3
         ├─ Port 005  1b1c:0c3f  iCUE LINK System Hub  3-6.3.5  480M
         └─ Port 006  1b1c:1c27  HX1200i PSU           3-6.3.6   12M
```

The pump, the three radiator fans, the five RX140 chassis fans and the PSU now
share a single 480 Mbit root port behind two cascaded USB 2.0 hubs. HID traffic
makes bandwidth irrelevant, but this is the topology in which port power
management drops a device across suspend, and nothing in the role pins
`power/control` for any of it. `openlinkhub_config_defaults.resumeDelay: 15000`
is a daemon-side wait, not a kernel-side inhibit.

The `1b1c:0c3f` pre-flight assert is path-independent and still correct. No
change needed there.

### Fix (untested, guarded — touches udev)

```
# /etc/udev/rules.d/90-corsair-usb-power.rules
# Keep the iCUE LINK System Hub and the HX1200i out of USB autosuspend. Both sit
# behind two cascaded USB 2.0 hubs (3-6.3.x as of 2026-10-03), where port power
# management is the usual cause of fan and pump control dropping after resume.
ACTION=="add", SUBSYSTEM=="usb", ATTR{idVendor}=="1b1c", TEST=="power/control", ATTR{power/control}="on"
```

Narrow to vendor `1b1c` rather than setting `usbcore.autosuspend=-1`, which
would also keep the Razer headset and the BRIO awake. Measure before and after:
`cat /sys/bus/usb/devices/3-6.3.5/power/control` and a suspend/resume cycle with
`journalctl -b -u OpenLinkHub.service`.

## 6. F5 — the playbook is ahead of the host

The `--check` run reported `changed` for `Create the shared access group with a
fixed gid`, so group `quantum` (gid 6000) does not exist and `storage_identity`
has never been applied. All six managed fstab entries also reported `changed`.

Consequences: the H7 device-timeout fix and the bare `15` on `backups` are still
only in the vault, and `/srv/projects` and `/srv/corpora` still carry
`uid=1000,gid=1000,dmask=0022,fmask=0133`. Any statement that the host "matches"
the code is false in this direction.

`/srv/projects` is held by 10 processes, so its options need a reboot.
`/srv/corpora` is free and can take a `umount`/`mount` cycle — it remains the
correct canary.

## 7. F6 — `--check --diff` cannot show what changes in fstab

`ansible.posix.mount` emitted no diff for any of the six entries under
`--check --diff`. The run tells you _that_ a line changes, not _how_. For a
guarded playbook whose stated purpose is editing fstab, that is a
reviewability gap; `backup.yml` copying fstab aside is the only safety net.

Consider a pre-apply task that slurps `/etc/fstab` and prints the live line
beside the intended one for each managed mount, so the operator reviews text
rather than a `changed` flag.

## 8. Documentation drift created by the change

Not code, but it is what the next operator will read.

| Where                                             | Says                                                     | Live 3 Oct                                              |
| :------------------------------------------------ | :------------------------------------------------------- | :------------------------------------------------------ |
| `src/bluetooth-hid/README.md` §undo               | `echo 1 \| sudo tee /sys/bus/usb/devices/1-4/authorized` | Intel BT is still `1-4`, so this one is correct by luck |
| `src/bluetooth-hid/README.md`, `CHANGE_RECORD.md` | BT500 on USB `1-5`                                       | BT500 is `5-4` (`0b05:190e`, Bus 005 Port 004)          |
| `inventory/host_vars/quantum.yml` comments        | `nvme1n1p2`, `sdd1`, `nvme2n1p1`, `sda1`                 | `nvme0n1p2`, `sdc1`, `nvme2n1p1`, `sde1`                |
| `Operator Reference` §2                       | the 27 September letters                                 | §1 of this note                                         |

The Intel AX200 Bluetooth function appears in `lsusb` at `1-4` with **no
interfaces bound** in `lsusb -t`, which is the signature of a deauthorized
device. `81-disable-intel-bt.rules` is working as designed.

## 9. Not verified in this pass

- H2: the power profiles (300 W / 350 W in `roles/automation/defaults`) were not
  re-measured, and what `rocm-smi` does with an out-of-range value is still
  unknown.
- `OLLAMA_MODELS` and the Podman graphroot still unread on the live host.
- Whether ntfs3 on this kernel honours changed `uid/gid/masks` across a
  remount — the `/srv/corpora` canary has not been run.
- A full `Operator Reference` §2 rebaseline needs privileged
  `findmnt -lo TARGET,SOURCE,SIZE,FSTYPE,OPTIONS` and `df -h` output, which this
  pass does not have.

---

## 10. Applied, 3 October 2026

All changes are in `src/`. **None has been applied to the host.** Every YAML file
in `src/ansible/` parses (77 files; the one failure is H13 below, pre-existing).

| #        | Change                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                                  | Files                                                                                                                                    |
| :------- | :-------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- | :--------------------------------------------------------------------------------------------------------------------------------------- |
| F1 / H12 | Disk identity rewritten. `lsblk --json --list` supplies label → parent disk → serial from udev `ID_SERIAL_SHORT`, uniform across ATA and NVMe. Three separate assertions — label present, serial readable, serial matches — and **no `when` guard on any of them**, so nothing can skip. An unreadable serial is now a failure. Added a duplicate-label assert, since labels are the sole addressing mechanism and `items2dict` would otherwise hide a collision. Added a swap-active assert, since swap is exempt from the mount check | `roles/storage_identity/tasks/preflight.yml`                                                                                             |
| A        | `storage_volumes` extended from 4 volumes to 8: added `datalake`, `containers`, `kubuntu_2604` (`/`) and `swap`. Swap carries `mounted: false`, and the mount assertion gained `when: item.mounted \| default(true)`. Every device letter and NVMe index removed from the comments — including from comments, because a letter written down is a stale fact waiting to mislead. The ESP stays out: it carries no filesystem label and is identified by GPT partition GUID instead                                                       | `inventory/host_vars/quantum.yml`                                                                                                        |
| F2 / H9  | `/var/lib/lancedb` added to `init_required_mounts`, and the comment corrected to say what the data now does                                                                                                                                                                                                                                                                                                                                                                                                                             | `roles/workstation_init/defaults/main.yml`                                                                                               |
| F4 / H11 | New udev rule pinning `power/control=on` for vendor `1b1c` only — the iCUE LINK hub and the HX1200i — matched by `idVendor`, not bus path. Gated on `openlinkhub_pin_usb_power`, with a removal task for the false case so the flag is reversible. Marked **UNTESTED** in the file header                                                                                                                                                                                                                                               | `roles/openlinkhub/files/90-corsair-usb-power.rules` (new), `roles/openlinkhub/defaults/main.yml`, `roles/openlinkhub/tasks/install.yml` |
| E        | BT500 and Intel AX200 identified by `0b05:190e` and `8087:0029` instead of `1-5` and `1-4`. The undo command now discovers the device by vendor rather than assuming a path. `CHANGE_RECORD.md` keeps its historical paths — it is a change record, not a reference — with an addendum mapping them to the current ones and to the stable identifiers                                                                                                                                                                                   | `bluetooth-hid/README.md`, `bluetooth-hid/CHANGE_RECORD.md`                                                                              |

### Verification before applying

```bash
cd "/srv/projects/second-brain/Sovereign AI Workstation/src/ansible"
. ~/.virtualenvs/ansible/bin/activate
sudo -v
ansible-playbook --check --diff playbooks/storage.yml -e confirm_apply=true
```

Expect **eight** `ok` lines on each of the three identity assertions, not two, and
no skips. `--check` still cannot show the fstab diffs (F6).

## 11. H13 — `playbooks/init.yml` is zeroed

Found while YAML-parsing the tree, not looked for.

```
-rw------- 1 operator operator 179 Sep 27 18:42 src/ansible/playbooks/init.yml
$ python3 -c "d=open('init.yml','rb').read(); print(len(d), sum(1 for b in d if b))"
179 0
```

179 bytes, **zero of them non-zero**. The size was committed and the data never
was, which is what an ntfs3 allocation looks like after an unclean shutdown —
on a `prealloc` volume, on a host with no UPS. `file` reports `data`.

`site.yml` imports this playbook, so a full convergence run fails at parse time.
That is fail-closed and therefore not urgent, but `workstation_init` is
unreachable until it is fixed, and that is the role carrying the H9 change above.

A sweep of all 380 non-empty files in the vault found **no others**, so this is
an isolated loss rather than filesystem-wide damage.

**Recover from git rather than retyping it.** `ai-obsidian-sync` commits every
30 minutes and the file has existed since 27 September, so a good copy is almost
certainly in history:

```bash
git -C /srv/projects/second-brain log --oneline -- '*/playbooks/init.yml'
git -C /srv/projects/second-brain show <rev>:'Sovereign AI Workstation/src/ansible/playbooks/init.yml'
```

A reconstruction from `site.yml` and the role would be three lines and a
guess at the comment, which is not the same thing as the file. Recover it, then
re-run the parse sweep:

```bash
python3 -c "
import yaml,glob
for f in sorted(glob.glob('src/ansible/**/*.yml', recursive=True)):
    try: list(yaml.safe_load_all(open(f, encoding='utf-8')))
    except Exception as e: print('FAIL', f, e)
"
```

This is also the first concrete instance of the risk H1 and Risk Register §15
describe in the abstract: the vault is on a volume whose integrity depends on a
filesystem shared with another OS, with no UPS behind it. One silent file loss
in a week of light use is the measurement.
