---
type: note
scope: Operations
subject: "fstab rework — ntfs3 ownership and LanceDB placeholder"
artifact: change-record
status: proposed
owner: Valdemar Lemche
concepts: [storage, ntfs3, fstab, workstation]
tags: [fstab, ntfs3, storage, change]
sources:
  - "lshw.txt (live host, 2026-09-21)"
  - "[02_Host_OS_Setup_fstab_and_Boot_Customization](../../Handbook/02_Host_OS_Setup_fstab_and_Boot_Customization.md)"
  - "[Sovereign Local AI Workstation - Architecture Review](../../Review/Sovereign%20Local%20AI%20Workstation%20-%20Architecture%20Review.md)"
  - "Linux kernel documentation, filesystems/ntfs3"
date: 2026-09-21
title: fstab rework
---

# fstab rework

`fstab.proposed` in this folder replaces `/etc/fstab` on `quantum`. **Status: untested on the host.** Syntax passes `findmnt --verify --tab-file` (0 parse errors); the ntfs3 options follow the kernel ntfs3 documentation but have not been exercised by a real mount yet.

## Change record

- **Intent:** every ntfs3 volume owned by `operator` (1000:1000), writable by the owner only; drop the options that do nothing; keep the LanceDB mount ready for the drive that has not arrived. Done = verification below passes after a reboot.
- **Class:** guarded (fstab).
- **Touches:** `/etc/fstab`; mount options on `/srv/projects`, `/srv/corpora`, `/media/windows`; root and ESP options.
- **Invariants:** none at risk. Closes one open defect: `/media/windows` is currently mounted world-writable.
- **Coupled:** Windows Fast Startup and hibernation must be off before any NTFS volume is mounted read-write (see pre-checks).

## What changes, line by line

| Mount | Live today (lshw) | Proposed | Why |
| :--- | :--- | :--- | :--- |
| `/srv/projects` | `uid/gid=1000, dmask=0002, fmask=0113, acl, iocharset=utf8, prealloc, noexec, nosuid, nodev` | `uid/gid=1000, dmask=022, fmask=133, noatime, windows_names` | Owner-only write; no no-op options; shared libraries (venvs, native node modules) can load again |
| `/srv/corpora` | same masks, `acl, iocharset, prealloc` | same as Projects **plus `noexec`** | Data only — nothing downloaded should ever run |
| `/media/windows` | `dmask=0000, fmask=0000` → **777**, `acl, iocharset, prealloc` | `uid/gid=1000, umask=022` → 755 | Closes the world-writable Windows volume. Exec bits kept for Proton |
| `/var/lib/lancedb` | not mounted (drive absent) | `LABEL=lancedb`, `nofail` | Inert until a filesystem labelled `lancedb` exists |
| `/` | `relatime, discard` | `noatime, errors=remount-ro` | TRIM via `fstrim.timer` instead of continuous discard; Ubuntu's default error policy |
| `/boot/efi` | `fmask/dmask=0022` | `umask=0077` | Ubuntu default; the ESP holds the systemd random seed |
| NTFS pass field | `2` in Ch 2 | `0` | No Linux fsck for NTFS; repair with `chkdsk` in Windows |
| swap | no `nofail` | `nofail` + timeout | The BX500 line is discontinued; a dead disk should not stall boot |

## Why the current options looked elaborate

NTFS stores Windows ACLs, not Unix owners or modes, so the driver has to *invent* them from mount options. That part is necessary. The rest was boilerplate:

| Option | What it actually does | Verdict |
| :--- | :--- | :--- |
| `uid=1000,gid=1000` | Presents every file as owned by you | **Keep** — the core of it |
| `dmask=0002,fmask=0113` | Dirs 775, files 664, execute stripped from everyone including you | Already met "others can't write", but group-writable and hard to read. Replaced by `022`/`133` |
| `dmask=0000,fmask=0000` (Windows) | Everything 777 | The one line that broke your rule — any local user or service could write to the Windows system volume |
| `acl` | Stores POSIX ACLs in NTFS extended attributes; Windows ignores them | **Drop** — unused, and lets per-file ACLs diverge from the masks |
| `iocharset=utf8` | Filename charset | **Drop** — already the Ubuntu kernel default |
| `prealloc` | Preallocates space as files grow | **Drop** — marginal; add back to Corpora if you write large files in parallel to the HDD |
| `nosuid,nodev,noexec` | These look like the fingerprint of `user` in fstab, which implies them and also lets any logged-in user unmount the volume | **Drop `user`**; keep `noexec` only on Corpora |
| `noatime`, `nofail`, `x-systemd.device-timeout` | No access-time writes; boot does not hang on a missing disk | **Keep** |

The Handbook's claim that `fmask=0113` "keeps scripts runnable" is wrong (0777 & ~0113 = 0664). With the new masks, run vault scripts as `bash script.sh`. If you want `./script.sh` on Projects, use `umask=022` there instead of the two masks.

## Pre-checks (read-only)

```bash
id -u; id -g                                   # expect 1000 and 1000
systemctl is-enabled fstrim.timer              # expect enabled (root drops `discard`)
sudo ls -A /var/lib/lancedb; sudo du -sh /var/lib/lancedb   # expect empty — if not, something writes vectors to root: stop and decide first
grep -vE '^\s*(#|$)' /etc/fstab                # record the current lines
find /srv/projects /srv/corpora -xdev \( -perm -o+w -o ! -user 1000 \) -print | head   # baseline of stray files
```

In Windows (admin terminal), once: `powercfg /h off` — disables hibernation and Fast Startup. A hibernated NTFS volume must not be mounted read-write from Linux; ntfs3 will refuse a dirty one, and with `nofail` that failure is silent.

## Apply

```bash
sudo timeshift --create --comments "pre: fstab rework"
sudo cp -a /etc/fstab /etc/fstab.$(date +%F-%H%M)

# Render the template to UUIDs
cp "/srv/projects/second-brain/Sovereign AI Workstation/src/fstab/fstab.proposed" /tmp/fstab.new
sed -i -e "s|@ROOT_UUID@|$(findmnt -no UUID /)|" -e "s|@EFI_UUID@|$(findmnt -no UUID /boot/efi)|" /tmp/fstab.new
for L in datalake containers swap backups Projects Corpora Windows; do
  dev=$(sudo findfs "LABEL=$L") && uuid=$(sudo blkid -s UUID -o value "$dev") \
    && sed -i "s|^LABEL=$L[[:space:]]|UUID=$uuid  |" /tmp/fstab.new || echo "MISSING: $L"
done

sudo findmnt --verify --verbose --tab-file /tmp/fstab.new   # only LABEL=lancedb may be unreachable
diff -u /etc/fstab /tmp/fstab.new                           # read it
sudo install -m 644 -o root -g root /tmp/fstab.new /etc/fstab
sudo systemctl daemon-reload && sudo findmnt --verify
```

Canary on the volume nobody is using, then reboot for the busy ones:

```bash
sudo umount /srv/corpora && sudo mount /srv/corpora   # "target is busy" → sudo fuser -vm /srv/corpora
findmnt -no OPTIONS /srv/corpora; stat -c '%A %U:%G' /srv/corpora
# Close Obsidian, VS Code, Steam and Claude desktop sessions on the vault, then:
sudo reboot
```

## Verify (after reboot)

```bash
findmnt -lo TARGET,FSTYPE,OPTIONS -t ntfs3                     # new options on all three
stat -c '%A %U:%G %n' /srv/projects /srv/corpora /media/windows  # drwxr-xr-x operator:operator
touch /srv/projects/.w && rm /srv/projects/.w                  # succeeds
sudo -u nobody touch /srv/projects/.w                          # Permission denied
touch '/srv/projects/a:b'                                      # fails — windows_names
find /srv/projects /srv/corpora -xdev \( -perm -o+w -o ! -user 1000 \) -print | head   # expect nothing
systemctl --failed; journalctl -b -k | grep -i ntfs3           # no failed mounts, no dirty-volume warnings
```

The `find` matters: files chmod'ed under Linux or written through WSL can carry their own stored mode, which ntfs3 may honour over the masks. Trust the result, not the option string. Until the LanceDB drive exists, a "Dependency failed for /var/lib/lancedb" line in the boot log is expected.

## Rollback

- A data volume misbehaves: `sudo cp -a /etc/fstab.<stamp> /etc/fstab && sudo systemctl daemon-reload`, then `umount`/`mount` that volume or reboot.
- Boot stops in emergency mode: only the root or ESP line can cause that — every other line is `nofail`. Ubuntu's root account is locked, so use the GRUB editor (`e`, append `init=/bin/bash`), then `mount -o remount,rw / && cp /etc/fstab.<stamp> /etc/fstab && sync && reboot -f`.

## Optional hardening

With `nofail`, a missing disk leaves an empty directory on the root filesystem that services will happily write into. Making the *underlying* directories immutable turns that into a loud failure. Mounting over them still works:

```bash
sudo mkdir -p /mnt/rootfs && sudo mount --bind / /mnt/rootfs
sudo ls -A /mnt/rootfs/srv/projects /mnt/rootfs/srv/corpora /mnt/rootfs/var/lib/lancedb   # must all be empty
sudo chattr +i /mnt/rootfs/srv/projects /mnt/rootfs/srv/corpora /mnt/rootfs/var/lib/lancedb
sudo umount /mnt/rootfs
```

## When the LanceDB drive arrives

`sudo mkfs.ext4 -L lancedb /dev/<new-partition>` — it mounts at the next boot or `sudo mount /var/lib/lancedb`. Then either keep the label or re-render that one line to its UUID.

## Sync after apply

- [02_Host_OS_Setup_fstab_and_Boot_Customization](../../Handbook/02_Host_OS_Setup_fstab_and_Boot_Customization.md) §1–2: replace the table and fstab; `/srv/projects` is ntfs3, not ext4.
- Playbook `fhs_mounts`: sets mode `0775` on `/srv/projects` and `/srv/corpora`. On ntfs3 that chmod may be stored and override `dmask` — set `0755` or drop the mode for NTFS mount points.
- Operator Reference §2 and §6; Risk Register: world-writable Windows volume closed.
