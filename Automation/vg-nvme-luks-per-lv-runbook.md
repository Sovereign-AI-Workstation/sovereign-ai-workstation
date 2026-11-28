---
type: runbook
scope: Operations
subject: Sovereign AI Workstation — vg_nvme re-layout, LUKS per LV (projects, lancedb encrypted; games, models plain)
artifact: runbook
status: executed
owner: Valdemar Lemche
concepts:
  - encryption
  - storage
  - workstation
  - performance
tags:
  - runbook
  - luks
  - lvm
  - tpm2
  - quantum
sources:
  - "Operator Reference"
  - "quantum-reinstall-dr-runbook"
  - "Live host 21 Oct 2026: fio raw and dm-crypt reads (Operator Reference §2b, CRYPT-1), pvs/vgs/lvs, df -H, systemd-cryptenroll /dev/nvme1n1p1"
  - "src/ansible/inventory/host_vars/quantum.yml storage_volumes (read 21 Oct)"
  - "Live host 22 Oct 2026: df -m, du -xsm of the temporary Steam libraries and steamapps/*; operator: games moved with Steam Storage Manager, projects tarballs deleted (copies on the external disk)"
date: 2026-10-21
aliases: [vg_nvme relayout, LUKS per LV]
title: vg_nvme re-layout — LUKS per LV
---

# vg_nvme re-layout — LUKS per LV

**Status: executed on quantum 22 Oct 2026.** Gates 3, 6 and 10 passed; §9: `models` 6,966 MB/s single stream (was 3,995 via `q-nvme`), `q-projects` 3,672 MB/s. §11 done the same evening (host_vars, Operator Reference, reinstall runbook pointer, Risk Register §38 and §33). Fixes found while running it are in the commands below. `/srv/scratch/_relayout-2026-10-22` deleted 22 Oct 22:28. Open: copy `/var/backups/luks-headers/` to the external disk; follow-ups MCP-1, OCP-1, WSI-1, BOOT-1, LUKS-1 (Operator Reference §6). Placement: `Automation/`. Results go to `Review/Findings <date> - vg_nvme relayout.md`.

Manual by decision: partitioning, LUKS and LVM work is run by hand from this file, not from a playbook (quantum-reinstall-dr-runbook 7.2a). Every section opens with a **Shell setup** block that derives its variables from the host. After a reboot or in a new terminal, run that section's block again. No command relies on a variable set in an earlier section.

## Change record

- **Intent:** Move the SN7100 from LVM-on-LUKS (one `q-nvme` container) to LUKS-on-LVM. `games` and `models` become plain ext4 at the drive's full single-stream speed. `projects` and `lancedb` each get their own LUKS2 volume, unlocked by TPM2 (PCR 7) like the root. Done = the layout in "Target" below, no prompt at boot, every mount present, and the §9 read figures recorded.
- **Why:** measured 21 Oct (Operator Reference §2b, CRYPT-1). Raw single-stream read is 7,361 MB/s. Through `q-nvme` it is 3,995 MB/s, which is one core's AES-XTS rate (`cryptsetup benchmark` 4,054 MiB/s). Four parallel streams reach 7,366 MB/s. So encryption costs only single sequential streams: model loads and game asset loads, both of which read public data.
- **Class:** guarded (partitions, LUKS headers, key material, deleting data).
- **Touches:** `nvme1n1p1` (SN7100), `vg_nvme` and its four LVs, `/etc/crypttab`, `/etc/cryptsetup-keys.d/q-nvme.key`, the LUKS header backups on the external disk. `/etc/fstab` is **not** touched: the `LABEL=q_*` lines resolve to the new devices unchanged.
- **Invariants checked:**
  - **4, secrets.** Passphrases are typed at prompts, never as arguments. The TPM2 slot holds no secret on disk. The old `q-nvme` keyfile is shredded.
  - **6, no classification policy.** This change applies a rule that does not exist yet. **Proposed for §4.1:** *public artefacts (downloaded model weights, game files) may sit unencrypted at rest; anything derived from private data (projects, embeddings, vector stores, fine-tunes, Modelfiles carrying private system prompts) stays encrypted.* Consequence: anything derived from private data must never be written under `/srv/models` or `/srv/games` — a LoRA trained on private documents, for example, belongs on an encrypted volume. Record the rule in §4.1 and the Risk Register in the same sitting (§11).
  - **7, coupled fixes.** The host_vars `storage_volumes` rows change with the host (§11). `roles/storage_identity` does not read them yet (it refuses until runbook 0.3), so nothing applies them automatically.
- **Rollback:** before §4 nothing is changed except copies. From §4 on, the old container is gone: rollback means rebuilding any layout (including the old one, reinstall runbook 7.2a steps 2–5) and restoring from the copies made in §3. See "Rollback".
- **Duration:** revised 22 Oct. The HDD (`/srv/corpora`) was too slow, so nothing is parked there. Games moved to two temporary Steam libraries on SSD, projects held only disposable tarballs (deleted), lancedb was empty. The one copy left is models (176 GB) to `/srv/scratch` (SATA SSD) and back: minutes, not hours (not measured).

## Target

```
Today:   nvme1n1p1 (8309, q-nvme-crypt) → LUKS2 q-nvme (keyfile + passphrase) → PV → vg_nvme → games, models, projects, lancedb
Target:  nvme1n1p1 (8e00, q-nvme-lvm)   → PV → vg_nvme → games    1000G  ext4 q_games    /srv/games        plain
                                                       → models    400G  ext4 q_models   /srv/models       plain
                                                       → projects  200G  LUKS2 q-projects → ext4 q_projects /srv/projects    TPM2 + passphrase
                                                       → lancedb    50G  LUKS2 q-lancedb  → ext4 q_lancedb  /var/lib/lancedb TPM2 + passphrase
```

Sizes are today's, unchanged. LUKS2 on each encrypted LV: 4096-byte sectors, `allow-discards no-read-workqueue no-write-workqueue` in the header, the same as every other volume on this host.

Trade-offs accepted with this layout: LVM metadata (LV names and sizes) is readable on the raw disk; each encrypted LV is its own unlock (two `crypttab` lines, two TPM2 enrollments); growing an encrypted LV is `lvextend` → `cryptsetup resize` → `resize2fs`.

---

## §1 Pre-checks (read-only)

**Shell setup:**

```bash
PART=$(readlink -f /dev/disk/by-id/nvme-WD_BLACK_SN7100_2TB_NVME0-SERIAL-part1)   # name the link exactly; the _1 variant also exists
```

```bash
echo "$PART"                                                      # expect /dev/nvmeXn1p1 (X is not stable)
lsblk -o NAME,TYPE,FSTYPE,SIZE,LABEL,MOUNTPOINTS "$PART"          # expect: crypto_LUKS → q-nvme → vg_nvme-{games,models,projects,lancedb}
sudo lvs vg_nvme; df -H /srv/games /srv/models /srv/projects /var/lib/lancedb /srv/scratch /srv/sync /srv/datalake
# expect: games 1000g, models 400g, projects 200g, lancedb 50g.
# gate (revised 22 Oct): /srv/scratch Avail > /srv/models Used
grep -n 'q-nvme' /etc/crypttab                                    # expect one line, keyfile /etc/cryptsetup-keys.d/q-nvme.key
grep -nE 'q_(games|models|projects|lancedb)' /etc/fstab           # expect four LABEL= lines; they stay as they are
test -e /sys/class/tpm/tpm0 && cat /sys/class/tpm/tpm0/tpm_version_major   # expect 2
systemctl show -p ActiveState systemd-cryptsetup@q\\x2dnvme.service       # expect active
ls /etc/lvm/devices/system.devices 2>/dev/null && sudo lvmdevices # if the devices file is in use: expect /dev/mapper/q-nvme listed
command -v rsync fio sgdisk blkdiscard                            # all four present
```

Before §6, have the two new passphrases stored offline: entries `quantum q-projects` and `quantum q-lancedb` in Password Safe, each a new generated passphrase (one shared passphrase for both is acceptable; record which). The external disk is **not** needed for this change (decided 22 Oct): if the Password Safe database you use lives only on it, save the two entries in a copy you can reach and merge them into the master later. The passphrase is the only way into these volumes when the TPM refuses to unseal.

---

## §2 Quiesce

Everything that holds the four mounts must stop. **Shell setup:**

```bash
MOUNTS="/srv/games /srv/models /srv/projects /var/lib/lancedb"
```

```bash
sudo systemctl stop ollama-warm.service llama-moe.service ollama-cpu.service ollama.service 2>/dev/null
systemctl --user stop open-notebook-pod.service anythingllm-pod.service open-webui-pod.service 2>/dev/null
# quit Steam, editors and terminals that sit in /srv/projects; cd elsewhere in this shell
cd ~
for m in $MOUNTS; do echo "== $m"; sudo fuser -vm "$m" 2>&1 | tail -n +2 | grep -v 'kernel mount'; done
# gate: headers only. fuser -v always prints a "root kernel mount <path>" line for the mount itself: that is not a process
# and is filtered out. Anything else listed holds the mount: name it before going on; do not use fuser -k
# fuser misses mounts held inside another mount namespace (containers). Found 22 Oct: the gateway's Filesystem MCP
# container (auto-named, `node dist/index.js`, bind-mounts /srv/projects) kept vg_nvme-projects open through §4.
podman ps --format '{{.Names}}\t{{.Mounts}}' | grep -E '/srv/(games|models|projects)|/var/lib/lancedb'
sudo grep -lE '/srv/(games|models|projects)|/var/lib/lancedb' /proc/[0-9]*/mountinfo 2>/dev/null | cut -d/ -f3 | xargs -r ps -o pid,user,unit,cmd -p
# gate: both empty. A container listed: `podman stop <name>`. The MCP container belongs to the gateway; stopping it
# makes the gateway's file tools fail closed until it spawns a new one (D8), which is the intended behaviour
```

---

## §3 Copy out, then verify (no state change to the SN7100)

**As executed 22 Oct.** `/srv/corpora` (2 TB HDD) was too slow for bulk copies, so nothing goes to the HDDs. Three of the four LVs were emptied by hand before this section. Only `models` is copied here:

| LV | Used (21 Oct) | Where it is now | How |
| :-- | --: | :-- | :-- |
| games | 683 GB | Two temporary Steam libraries: `/srv/datalake/games` (13 games, `compatdata` 8.3 GiB = the Proton prefixes and saves) and `/srv/sync/src/SteamLibrary` (one game, app 1086940, no prefix) | Steam Storage Manager ("Move install folder"); the `/srv/games` library was then removed in Steam. Measured 22 Oct: 643,554 MiB (`du -xsm`) against ~651,400 before. The ~7.5 GiB difference is shader cache Steam does not move (it rebuilds it). App 1086940 has no Proton prefix in either library: Proton recreates it on first launch, saves come back from Steam Cloud |
| projects | 53 GB | Nowhere: the contents were leftover reinstall tarballs, deleted by the operator 22 Oct. Copies are on the external disk | — |
| lancedb | 2.2 MB | Empty (filesystem overhead only) | — |
| models | 176 GB | `/srv/scratch/_relayout-$STAMP/models` (vg_sata, ~186 GiB free on 22 Oct: ~23 GiB headroom) | `rsync` below. Also re-pullable with `make inference` |

`/srv/sync` is **99 % full (5.9 GiB free)** while BG3 sits there, and it holds the cloud-sync folders (`~/OneDrive`, `~/Dropbox`, `~/GoogleDrive`, `~/ObsidianVaults`). Pause the sync clients until §7 has moved the game back. `/srv/sync/src` is `~/src`, outside every sync folder, so the game is not uploaded.

`rsync -aHAX --numeric-ids` keeps owners by number (the `ollama` uid/gid), hard links, ACLs and xattrs. **Shell setup:**

```bash
STAMP=2026-10-22          # the day §3 runs; §7 uses the same value
D="/srv/scratch/_relayout-$STAMP/models"
```

**Copy** (§2 has stopped every Ollama unit):

```bash
sudo fuser -vm /srv/models                                         # gate: nothing listed
sudo install -d -m 0700 "$(dirname "${D:?run the shell setup}")"
sudo systemd-run --wait --pipe -p Slice=system.slice rsync -aHAX --numeric-ids --info=progress2 /srv/models/ "$D/"
df -H /srv/scratch
```

`systemd-run` keeps the copy out of the terminal's scope, so systemd-oomd cannot kill it with the tab (H17).

**Verify** by content, not size. A dry run with checksums must list nothing:

```bash
echo "== models"; sudo rsync -aHAXnci --numeric-ids --delete /srv/models/ "${D:?run the shell setup}/" | head -20
for m in /srv/games /srv/projects /var/lib/lancedb; do echo "== $m"; sudo ls -A "$m"; done   # expect: lost+found only, each
sudo du -xsm /srv/datalake/games /srv/sync/src/SteamLibrary                                 # expect ~491,000 + ~152,000 MiB
```

**The other three are not quite empty** (found 22 Oct, 1 MiB each): `/srv/games/SteamLibrary` (Steam's empty library skeleton: `libraryfolder.vdf`, `steamapps/{common,compatdata,shadercache,…}`), `/srv/projects/workspace` (0755) and an empty `.Trash-1000`, `/var/lib/lancedb/anythingllm` (0700, AnythingLLM's vector store, mounted by its pod). All `1000:1000`. Owner and mode matter more than content here, so they are copied as they are rather than recreated from memory:

```bash
B="/srv/scratch/_relayout-${STAMP:?run the shell setup}"
for p in /srv/games:games /srv/projects:projects /var/lib/lancedb:lancedb; do
  s=${p%%:*}; n=${p##*:}
  sudo rsync -aHAX --numeric-ids --exclude=/lost+found "$s/" "$B/$n/" || echo "FAIL $n"
  echo "== $n"; sudo rsync -aHAXnci --numeric-ids --delete --exclude=/lost+found "$s/" "$B/$n/" | head -10
done
```

**Gate 3:** every `==` header (models, games, projects, lancedb) with nothing under it; both Steam libraries present at the sizes above. **Passed 22 Oct.** Anything else: stop and find out why before §4.

---

## §4 Tear down `q-nvme` — **irreversible from here**

**Shell setup:**

```bash
PART=$(readlink -f /dev/disk/by-id/nvme-WD_BLACK_SN7100_2TB_NVME0-SERIAL-part1)
KEY=/etc/cryptsetup-keys.d/q-nvme.key
```

```bash
for m in /srv/games /srv/models /srv/projects /var/lib/lancedb; do sudo umount "$m" || echo "STOP: $m busy"; done
findmnt -rno TARGET | grep -E '^/(srv/(games|models|projects)|var/lib/lancedb)$' && echo 'STOP: still mounted'
sudo vgchange -an vg_nvme
sudo vgremove vg_nvme                    # asks per LV: answer y. This is the data deletion
sudo pvremove /dev/mapper/q-nvme
sudo cryptsetup close q-nvme
lsblk -o NAME,TYPE,FSTYPE "${PART:?run the shell setup}"   # expect: the partition, crypto_LUKS, nothing open below it
```

Remove the `crypttab` line, reviewed before install:

```bash
sudo cp -a /etc/crypttab "/etc/crypttab.$(date +%F-%H%M).bak"
sudo awk '$1!="q-nvme"' /etc/crypttab > /dev/shm/crypttab.new
diff /etc/crypttab /dev/shm/crypttab.new                 # expect: only the q-nvme line removed
read -rp 'Install this crypttab? [y/N] ' a && [ "$a" = y ] && sudo install -m 0644 -o root -g root /dev/shm/crypttab.new /etc/crypttab
rm -f /dev/shm/crypttab.new
```

Destroy the header and the keyfile, then discard the whole partition (fast on NVMe; returns every block to the controller):

```bash
sudo cryptsetup erase "${PART:?run the shell setup}"      # type YES. Kills every keyslot
sudo wipefs --all "$PART"
sudo blkdiscard -f "$PART"
sudo shred -u "${KEY:?run the shell setup}"; sudo ls /etc/cryptsetup-keys.d/   # 0700 root: needs sudo. q-nvme.key gone; q-plus, q-sata, q-corpora, q-backups remain
# shred cannot guarantee an overwrite on an SSD (wear levelling). Irrelevant here: the header the key opened is erased
sudo systemctl daemon-reload                             # drops the generated systemd-cryptsetup@q\x2dnvme unit
```

---

## §5 Rebuild the partition as a plain PV

The partition keeps its 4 KiB-aligned bounds from 7.2a. Only its type and name change. **Shell setup:**

```bash
DISK=/dev/disk/by-id/nvme-WD_BLACK_SN7100_2TB_NVME0-SERIAL
PART=$(readlink -f "$DISK-part1")
```

```bash
sudo sgdisk -t1:8e00 -c1:q-nvme-lvm "${DISK:?run the shell setup}"   # 8e00 = Linux LVM
sudo udevadm settle; sudo sgdisk -p "$DISK"                          # expect: one partition, code 8E00, name q-nvme-lvm
sudo pvcreate "${PART:?run the shell setup}"
sudo vgcreate vg_nvme "$PART"
sudo lvcreate -L 1000G -n games    vg_nvme
sudo lvcreate -L 400G  -n models   vg_nvme
sudo lvcreate -L 200G  -n projects vg_nvme
sudo lvcreate -L 50G   -n lancedb  vg_nvme
sudo lvs vg_nvme; sudo pvs                                           # expect: PV on /dev/nvmeXn1p1; four LVs; VFree ≈ 213 G
ls /etc/lvm/devices/system.devices 2>/dev/null && sudo lvmdevices    # if in use: expect nvmeXn1p1 listed (by its wwid/serial), q-nvme gone
sudo mkfs.ext4 -L q_games  /dev/vg_nvme/games
sudo mkfs.ext4 -L q_models /dev/vg_nvme/models
```

---

## §6 LUKS2 on `projects` and `lancedb`, TPM2 unlock

Same pattern as the root (reinstall runbook 8.4 B): a passphrase slot as the fallback, then a TPM2 slot bound to PCR 7. **Shell setup:**

```bash
ENC="projects lancedb"
lvdev() { echo "/dev/vg_nvme/$1"; }
```

For each of the two, in turn. Prompts: `YES`, the new passphrase twice (from Password Safe), then that passphrase again for `open`, `refresh` and `systemd-cryptenroll`:

```bash
for lv in ${ENC:?run the shell setup}; do
  echo "=== $lv"
  sudo cryptsetup luksFormat --type luks2 --sector-size 4096 "$(lvdev $lv)" || break
  sudo cryptsetup open "$(lvdev $lv)" "q-$lv" || break
  sudo cryptsetup refresh --perf-no_read_workqueue --perf-no_write_workqueue --allow-discards --persistent "q-$lv" || break
  sudo mkfs.ext4 -L "q_$lv" "/dev/mapper/q-$lv" || break
  sudo systemd-cryptenroll --tpm2-device=auto --tpm2-pcrs=7 "$(lvdev $lv)" || break
  sudo cryptsetup luksDump "$(lvdev $lv)" | grep -E '^Version|sector|Flags'   # expect: 2, 4096, allow-discards no-read-workqueue no-write-workqueue
  sudo systemd-cryptenroll "$(lvdev $lv)"                                       # expect: slot 0 password, slot 1 tpm2
done
```

`crypttab` lines, reviewed before install. `none` = no keyfile; `tpm2-device=auto` = unseal from the TPM, fall back to a passphrase prompt:

```bash
sudo cp -a /etc/crypttab "/etc/crypttab.$(date +%F-%H%M).bak"
cp /etc/crypttab /dev/shm/crypttab.new   # as yourself, not sudo: the loop appends with your shell's >> (found 22 Oct)
for lv in ${ENC:?run the shell setup}; do
  grep -q "^q-$lv " /dev/shm/crypttab.new || \
    echo "q-$lv UUID=$(sudo blkid -s UUID -o value "$(lvdev $lv)") none luks,discard,tpm2-device=auto" >> /dev/shm/crypttab.new
done
diff /etc/crypttab /dev/shm/crypttab.new                 # expect: two lines added, q-projects and q-lancedb
read -rp 'Install this crypttab? [y/N] ' a && [ "$a" = y ] && sudo install -m 0644 -o root -g root /dev/shm/crypttab.new /etc/crypttab
rm -f /dev/shm/crypttab.new
```

**Prove the TPM unlock now, without a reboot:** close both, then let systemd open them from `crypttab`. No prompt may appear.

```bash
for lv in ${ENC:?run the shell setup}; do sudo cryptsetup close "q-$lv"; done
sudo systemctl daemon-reload
sudo systemctl start 'systemd-cryptsetup@q\x2dprojects.service' 'systemd-cryptsetup@q\x2dlancedb.service'
systemctl status --no-pager -n 5 'systemd-cryptsetup@q\x2dprojects.service' 'systemd-cryptsetup@q\x2dlancedb.service'
ls -l /dev/mapper/q-projects /dev/mapper/q-lancedb
```

**Gate 6:** both units `active (exited)`, both mappings present, no passphrase was asked. If a prompt appears, the TPM refused to unseal: type the passphrase, then read `journalctl -b -o cat -u 'systemd-cryptsetup@q\x2d*'`. The initramfs is not involved (these are not root volumes); `sudo lsinitrd -f etc/crypttab` must still show the root line only.

---

## §7 Mount and restore

`fstab` is unchanged: `LABEL=q_*` now resolves to `/dev/vg_nvme/{games,models}` and `/dev/mapper/q-{projects,lancedb}`. **Shell setup:**

```bash
STAMP=2026-10-22          # the value used in §3
B="/srv/scratch/_relayout-$STAMP"
```

```bash
sudo systemctl daemon-reload && sudo findmnt --verify && sudo mount -a
for m in /srv/games /srv/models /srv/projects /var/lib/lancedb; do findmnt -no TARGET,SOURCE,FSTYPE -M "$m" || echo "$m NOT MOUNTED"; done
# expect: games and models on /dev/mapper/vg_nvme-*, projects and lancedb on /dev/mapper/q-*
for p in /srv/models:models /srv/games:games /srv/projects:projects /var/lib/lancedb:lancedb; do
  t=${p%%:*}; n=${p##*:}
  sudo systemd-run --wait --pipe -p Slice=system.slice rsync -aHAX --numeric-ids --exclude=/lost+found "${B:?run the shell setup}/$n/" "$t/" || echo "FAIL $n"
  echo "== $n"; sudo rsync -aHAXnci --numeric-ids --delete --exclude=/lost+found "$B/$n/" "$t/" | head -20
done
# gate: four headers, nothing under any of them
stat -c '%U:%G %a %n' /srv/games /srv/models /srv/projects /var/lib/lancedb /var/lib/lancedb/anythingllm /srv/games/SteamLibrary
```

`rsync` of `"$B/<lv>/"` sets each filesystem root's owner and mode from the copy, so no `chown` is needed: the roots come back as they were before §4.

**Games, through Steam** (the way they left, so Steam's library list stays consistent and it checks each game as it moves it):

1. Steam → Settings → Storage → add the library at `/srv/games/SteamLibrary` (the skeleton restored above; the same path as before §3).
2. Move every game from `/srv/sync/src/SteamLibrary` first (frees `/srv/sync`), then from `/srv/datalake/games`, into `/srv/games` ("Move install folder").
3. Remove both temporary libraries in Steam once they are empty, then check the directories really are empty: `sudo du -xsm /srv/sync/src/SteamLibrary /srv/datalake/games`.
4. Resume the sync clients paused in §3.

Expect `/srv/games` at ~643,500 MiB plus whatever shader cache Steam rebuilds.

---

## §8 Start services

```bash
sudo systemctl start ollama.service ollama-cpu.service ollama-warm.service
sudo systemctl start llama-moe.service 2>/dev/null       # only if it was running before §2
systemctl --user start open-webui-pod.service anythingllm-pod.service open-notebook-pod.service
ollama ps; journalctl -u ollama -b -o cat | grep 'inference compute' | tail -1   # library=ROCm, not cpu
systemctl --failed --no-pager                            # expect: 0 loaded units
```

---

## §9 Measure

Same fio line as Operator Reference §2b, single job, read-only. Record the results there.

```bash
for d in /dev/vg_nvme/models /dev/mapper/q-projects; do
  echo "== $d"
  sudo fio --name=seqread --readonly --direct=1 --rw=read --bs=1M --iodepth=32 --ioengine=io_uring \
    --runtime=20 --time_based --filename="$d" | grep -E '^ +READ:'
done
# expect: models ≈ 7.3 GB/s (raw drive), q-projects ≈ 4.0 GB/s (one core's AES-XTS)
```

Optional, and the number that motivated the change: a cold model load. Drop the page cache, load, read `load_duration`. Compare with the reinstall runbook's 1.1 baseline method.

---

## §10 Header backups, reboot gate

**Shell setup:**

```bash
H="/var/backups/luks-headers"   # local, on the encrypted backups HDD (q-backups); copied to the external disk later
```

```bash
sudo install -d -m 0700 -o root -g root "${H:?run the shell setup}"
for lv in projects lancedb; do
  sudo cryptsetup luksHeaderBackup "/dev/vg_nvme/$lv" --header-backup-file "/dev/shm/q-$lv.luksheader" \
    && sudo install -m 0600 "/dev/shm/q-$lv.luksheader" "$H/q-$lv-$(date +%F).luksheader" && sudo rm "/dev/shm/q-$lv.luksheader" && echo "saved q-$lv"
done
sudo ls -l "$H"                                             # two files, ~16 MiB each
```

The external disk is not used in this change (decided 22 Oct). A header backup on another disk of the same host covers the common failure, a damaged header, but not losing the machine. **Open:** copy `/var/backups/luks-headers/` to the external disk (`Secure/quantum-luks-headers-*`) the next time it is connected, and at the same time delete the `q-nvme-crypt` header backup there from 10.7: it describes an erased volume and holds no usable key, but must not be restored over the new PV by mistake (data deletion: your call).

Reboot. **Gate 10:**

```bash
systemctl list-units --all --no-pager 'systemd-cryptsetup@*'   # root, q-plus, q-sata, q-corpora, q-backups, cswap0/1, q-projects, q-lancedb: all active (exited); no q-nvme
for m in /srv/games /srv/models /srv/projects /var/lib/lancedb; do findmnt -no TARGET,SOURCE -M "$m" || echo "$m NOT MOUNTED"; done
lsblk -o NAME,TYPE,FSTYPE,LABEL,MOUNTPOINTS /dev/disk/by-id/nvme-WD_BLACK_SN7100_2TB_NVME0-SERIAL
systemctl --failed --no-pager                                  # expect: 0 loaded units
```

Pass = no prompt at boot (a successful TPM unlock logs nothing; the absence of a prompt is the evidence), every line above as expected.

**When PCR 7 changes** (Secure Boot toggled, keys reset, a `dbx` update, some firmware updates), the next boot asks for **three** passphrases: root, `q-projects`, `q-lancedb`. Re-seal all three:

```bash
ROOT=$(readlink -f /dev/disk/by-id/nvme-Samsung_SSD_970_EVO_250GB_SSD0-SERIAL-part3)
for d in "$ROOT" /dev/vg_nvme/projects /dev/vg_nvme/lancedb; do sudo systemd-cryptenroll --wipe-slot=tpm2 --tpm2-device=auto --tpm2-pcrs=7 "$d"; done
```

---

## §11 Code and documents, same sitting

| Where | Change |
| :-- | :-- |
| `src/ansible/inventory/host_vars/quantum.yml` `storage_volumes` | `q_games`, `q_models`: drop `crypt:` (or `crypt: none`). `q_projects`: `crypt: q-projects`. `q_lancedb`: `crypt: q-lancedb`. All four keep `vg: vg_nvme` and the serial. Header comment: data volumes unlock from keyfiles **except** `q-projects` and `q-lancedb` (TPM2, PCR 7, LUKS on LV) and the plain `q_games`/`q_models` |
| `roles/storage_identity` (rewrite under reinstall runbook 0.3) | Must model three cases: LUKS-under-LVM, LUKS-on-LV, plain LV. Its serial check (label → parent → serial) breaks on a LUKS-on-LV volume: two dm hops before the partition |
| Operator Reference §2b, §6 CRYPT-1 | New figures from §9; close CRYPT-1 or record what remains |
| Operator Reference §2 | Part of the pending rebaseline |
| quantum-reinstall-dr-runbook "Target layout", 7.2a steps 3–5, 8.3 | Superseded for the SN7100 by this file. Add a pointer, or fold §5–§6 in, so a future DR rebuild produces this layout |
| §4.1 (missing policy), Risk Register | The proposed at-rest rule from the change record; a row for "games and models unencrypted at rest", with the consequence that private derivatives (fine-tunes, private Modelfiles) never go there |

## Cleanup

The two temporary Steam libraries go in §7 (Steam removes them; check they are empty). Keep `/srv/scratch/_relayout-$STAMP` (models plus the three skeletons) until the reboot gate has passed and a normal working day has gone by, then delete it (data deletion: your call). `/srv/sync` must be back near 166 GB free and `/srv/datalake` near 568 GB once the games have moved home.

## Rollback

- **Before §4:** remount and restart. Nothing on the SN7100 has changed.
- **During or after §4:** the only sources are models in `/srv/scratch/_relayout-$STAMP`, the games in the two temporary Steam libraries, and the projects tarballs on the external disk. Build whichever layout you want (this file's §5–§6, or reinstall runbook 7.2a steps 2–5 plus 8.3 for the old one), then restore with §7.
- **If a TPM2 unlock fails at boot:** type that volume's passphrase; the volume opens. Re-seal as in §10.
