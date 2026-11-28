---
type: change-record
scope: Operations
subject: Sovereign AI Workstation — follow-ups from the vg_nvme re-layout (WSI-1, OCP-1, BOOT-1, LUKS-1, CNT-1, MCP-1)
artifact: change-record
status: draft
owner: Valdemar Lemche
concepts:
  - workstation
  - boot
  - storage
  - podman
  - openclaw
tags:
  - change-record
  - quantum
  - followup
sources:
  - "Operator Reference §6 (WSI-1, OCP-1, BOOT-1, LUKS-1, CNT-1, MCP-1)"
  - "[vg-nvme-luks-per-lv-runbook](vg-nvme-luks-per-lv-runbook.md)"
  - "Live host 22 Oct 2026: systemd-analyze blame/critical-chain, NetworkManager and workstation-init journals, luksDump q-plus/q-sata, podman info, du ~/.local/share"
  - "src/ansible roles workstation_init, ollama, openclaw, podman_rootless, boundary, pki (read 22 Oct); src/sovereign-ai-gateway/internal/mcp/client.go; examples/mcp.json"
date: 2026-10-22
title: Follow-ups 2026-10-22 — change record
---

# Follow-ups 2026-10-22 — change record

**Status: draft. Code changes are written into `src/` (originals `*.2026-10-22-2245.bak` beside each file) and are untested on quantum; nothing has been applied.** Placement: `Automation/`. Each part stands alone and can be applied, verified and rolled back on its own. Every section opens with its own **Shell setup**; no variable carries over.

Order: **A** (no boundary restart) → **B** (crypttab, manual) → **C** (Podman store, boundary restart) → **D** (Quadlet network wait, after a version check) → **E** reboot and measure. MCP-1 needs no change (§F).

**Do not run a bare `make`.** `host_vars` changed on 22 Oct, so every step's stamp is older than its inputs and a bare `make` would re-converge all of them. Use the named steps below.

**Baseline to beat** (boot 22 Oct 22:03, `systemd-analyze`): userspace 1 min 38.1 s; `graphical.target` at 1 min 23.6 s; `cryptsetup.target` at 17.1 s.

## Change summary

| Ref | Defect | Fix | Where | Applies with |
| :-- | :-- | :-- | :-- | :-- |
| WSI-1 | `workstation-init` starts `openclaw.service` (does not exist) | `start_unit openclaw-gateway` | `src/workstation-init/workstation-init.sh` | `make init` |
| OCP-1 | `openclaw-prep` cannot set ACLs (`Read-only file system`) | ACL step as its own unit `openclaw-vault-acl.service`, pulled in by `Requires=` | `roles/openclaw` (new template, prep template, `tasks/prep.yml`) | `make openclaw` |
| BOOT-1 (Ollama part) | Desktop waits on Wi-Fi via `ollama.service` → `network-online.target` | Drop `After=`/`Wants=network-online.target` | `roles/ollama/templates/ollama.service.j2` | `make ollama` |
| LUKS-1 | Keyfile volumes derive the passphrase slot first | `key-slot=1` on four crypttab lines | `/etc/crypttab` (manual, as all storage work) | §B |
| CNT-1 | Rootless Podman store on the root disk; `containers` LV unused | Export volumes and images, point the graphroot at the LV, import; role now refuses an unmounted LV | `roles/podman_rootless` (guard added) | §C, `make podman-rootless H10_SETTLED=1` |
| BOOT-1 (Quadlet part) | `workstation-init` waits ~60 s starting `step-ca` | `[Quadlet] DefaultDependencies=false` on loopback-only Quadlets — **only if the installed Podman supports it** | `roles/pki`, `roles/caddy` | §D |
| MCP-1 | Filesystem MCP container up for a day | Not a leak: one container per gateway process, by design. Docs corrected | Operator Reference §3, §6 | §F |

---

## A. No-restart fixes: WSI-1, OCP-1, Ollama's network wait

- **Intent:** `workstation-init` stops failing at every boot; the nightly ACL step works; Ollama (and through it OpenClaw and `multi-user.target`) no longer waits for Wi-Fi.
- **Blast radius:** `make ollama` restarts `ollama.service` (unloads the pinned model; `ollama-preload` reloads it). `make openclaw` re-renders the OpenClaw units and runs the prep once. `make init` re-deploys the script and settings; it does not start anything now. No boundary service is touched.
- **Invariants:** Ollama's listener stays loopback (`ollama-env-check` still gates it). The ACL unit grants read only, fails closed (exit 1 stops the drift pack), and has no network.

**Shell setup:**

```bash
ANS=~/src/github/LemcheNET/workstation/src/ansible
```

**Pre-checks** (read-only):

```bash
cd "${ANS:?run the shell setup}"
findmnt -T ~/src -no TARGET,SOURCE,OPTIONS            # OCP-1: rules out a read-only bind of ~/src (expect rw)
make plan-ollama   2>&1 | grep -A8 'ollama.service'   # expect: only the network-online lines removed
make plan-openclaw 2>&1 | grep -E 'openclaw-(vault-acl|prep)\.service' | head
```

**Steps:**

```bash
cd "${ANS:?run the shell setup}"
make ollama
make openclaw
make init
```

**Verify:**

```bash
systemctl show -p After,Wants ollama.service | tr ' ' '\n' | grep -c network-online    # expect 0
ollama ps                                                                                # chat model back, 100% GPU
grep -n 'openclaw-gateway' /usr/local/bin/workstation-init.sh                            # the fixed line
install -m 0600 /dev/null ~/src/github/LemcheNET/workstation/Review/.ocp1-probe   # 0600: unreadable to openclaw until the ACL step grants it
sudo systemctl start openclaw-prep.service; systemctl status --no-pager -n 3 openclaw-vault-acl.service openclaw-prep.service
journalctl -u openclaw-vault-acl -o cat -n 1 | python3 -c 'import json,sys; d=json.loads(sys.stdin.read()); print(d["granted"], d["remaining"], d.get("errors"))'   # expect granted ≥ 1, remaining 0, None
rm -f ~/src/github/LemcheNET/workstation/Review/.ocp1-probe
```

The 5 files from the 02:00 failure are granted in the same run.

**Rollback:** each changed file has its `*.2026-10-22-2245.bak` beside it; copy it back and run the same `make` step. `openclaw-vault-acl.service.j2` is new: delete it and `/etc/systemd/system/openclaw-vault-acl.service`.

---

## B. LUKS-1: try the keyfile slot directly (manual)

- **Intent:** each keyfile volume runs one Argon2id derivation at boot instead of two.
- **Blast radius:** `/etc/crypttab` lines of `q-plus`, `q-sata`, `q-corpora`, `q-backups`. A wrong slot number means that volume falls back to a passphrase prompt at boot (the volume is not lost; the recovery passphrase still opens it).
- **Not changed:** the key slots themselves (no key material is touched).

**Shell setup:**

```bash
VOLS="q-plus q-sata q-corpora q-backups"
```

**Pre-check:** prove slot 1 holds each keyfile (one Argon2id derivation each, ~1–2 s; opens nothing):

```bash
for v in ${VOLS:?run the shell setup}; do
  sudo cryptsetup open --test-passphrase --key-file "/etc/cryptsetup-keys.d/$v.key" --key-slot 1 "/dev/disk/by-partlabel/$v-crypt" \
    && echo "$v: keyfile is slot 1" || echo "STOP: $v keyfile is not slot 1"
done
```

**Steps** (reviewed before install):

```bash
sudo cp -a /etc/crypttab "/etc/crypttab.$(date +%F-%H%M).bak"
cp /etc/crypttab /dev/shm/crypttab.new
for v in ${VOLS:?run the shell setup}; do
  awk -v n="$v" '$1==n && $4 !~ /key-slot=/ {$4=$4",key-slot=1"} 1' /dev/shm/crypttab.new > /dev/shm/crypttab.tmp && mv /dev/shm/crypttab.tmp /dev/shm/crypttab.new
done
diff /etc/crypttab /dev/shm/crypttab.new        # expect: four lines changed, each gaining ,key-slot=1
read -rp 'Install this crypttab? [y/N] ' a && [ "$a" = y ] && sudo install -m 0644 -o root -g root /dev/shm/crypttab.new /etc/crypttab
rm -f /dev/shm/crypttab.new
sudo systemctl daemon-reload
```

**Verify:** at the reboot in §E. **Rollback:** restore the backup crypttab, `daemon-reload`.

---

## C. CNT-1: move the rootless Podman store onto the `containers` LV

- **Intent:** images, layers and Podman volumes (including `llm-hasher`'s keys and Databunker's data) live on `vg_plus/containers` (970 EVO Plus) as the reinstall intended, not on the x1 root disk.
- **Why not a plain copy:** Podman's database records the graphroot it was created with and refuses a store moved under it. The supported route is export, switch, import.
- **Blast radius:** every rootless container stops for the duration (perimeter, boundary, apps, speech, monitoring). The cloud path fails closed while it is down (D8). **Boundary restart: needs your go-ahead.**
- **Invariants:** D11 / Invariant 7 — the volumes go across before anything starts on the new store, so no service can create a fresh, empty `vault-data` (which would mint a new `VAULT_KEY`). If one does, stop and re-import; do not continue with new keys unless you decide to.
- **Operator decision 22 Oct:** no data in the store is irreplaceable. The export is still taken, so the route keeps the hasher mappings and Databunker; the fallback is a fresh store.

**Shell setup:**

```bash
ANS=~/src/github/LemcheNET/workstation/src/ansible
D=/var/backups/podman-migrate-2026-10-22
OLD=~/.local/share/containers/storage
quadlets() { systemctl --user list-units --type=service --all --no-legend --plain | awk '{print $1}' \
  | while read -r u; do systemctl --user show -p SourcePath --value "$u" | grep -q '/containers/systemd/' && echo "$u"; done; }
```

**Pre-checks** (read-only):

```bash
findmnt -no SOURCE,FSTYPE,OPTIONS -M /var/lib/containers   # expect /dev/mapper/vg_plus-containers ext4; STOP if noexec is listed
sudo ls -la /var/lib/containers                            # expect lost+found (and maybe an empty sandbox/)
podman info --format '{{.Store.GraphRoot}} {{.Store.GraphDriverName}} {{.Host.DatabaseBackend}}'   # expect $OLD, overlay
ls ~/.config/containers/storage.conf 2>/dev/null || echo "no storage.conf (expected)"
podman volume ls; podman images --format '{{.Repository}}:{{.Tag}} {{.Size}}'
df -H /var/backups                                         # needs ~15 G
```

**1. Stop every rootless container.** The gateway first, so its Filesystem MCP container (MCP-1) goes with it:

```bash
systemctl --user stop sovereign-gateway.service
systemctl --user stop $(quadlets)
podman ps --format '{{.Names}}'                            # gate: empty
```

**2. Export volumes and images** (as yourself):

```bash
sudo install -d -m 0700 -o "$USER" -g "$USER" "${D:?run the shell setup}"
podman volume ls -q > "$D/volumes.txt"
while read -r v; do podman volume export "$v" -o "$D/vol-$v.tar" && tar -tvf "$D/vol-$v.tar" | sort > "$D/vol-$v.list"; done < "$D/volumes.txt"
podman images --format '{{.Repository}}:{{.Tag}}' | grep -v '<none>' | sort -u > "$D/images.txt"
podman save --multi-image-archive -o "$D/images.tar" $(cat "$D/images.txt")
wc -l "$D/volumes.txt" "$D/images.txt"; ls -lh "$D"
```

Gate: one `vol-<name>.tar` per line of `volumes.txt`, `images.tar` present. Images without a tag (`<none>`) are dangling build layers and are not needed.

**3. Switch the graphroot** (the role writes `~/.config/containers/storage.conf` → `/var/lib/containers/sandbox`, and now refuses if the LV is not mounted):

```bash
cd "${ANS:?run the shell setup}"
make podman-rootless H10_SETTLED=1
podman info --format '{{.Store.GraphRoot}}'                # expect /var/lib/containers/sandbox
podman images | wc -l; podman volume ls | wc -l            # expect 1 and 1 (headers only): a new, empty store
```

**4. Import, then compare:**

```bash
while read -r v; do podman volume create "$v" >/dev/null && podman volume import "$v" "$D/vol-$v.tar"; done < "$D/volumes.txt"
podman load -i "$D/images.tar"
while read -r v; do podman volume export "$v" | tar -tv | sort | diff -q - "$D/vol-$v.list" >/dev/null && echo "ok $v" || echo "DIFF $v"; done < "$D/volumes.txt"
diff <(podman images --format '{{.Repository}}:{{.Tag}}' | grep -v '<none>' | sort -u) "$D/images.txt" && echo "images ok"
```

Gate: every volume `ok` (listings compare names, sizes, modes and owners), `images ok`.

**5. Start everything:** `systemctl --user daemon-reload`, then reboot (§E) — the boot also tests A, B and D in one go. To check before rebooting instead: `systemctl --user start step-ca caddy sovereign-boundary.target` and the app pods.

**Verify** (after the start):

```bash
podman ps --format '{{.Names}}\t{{.Status}}' | sort
curl -s 127.0.0.1:8081/readyz; echo; curl -s 127.0.0.1:8080/readyz; echo
du -sh /var/lib/containers/sandbox; podman info --format '{{.Store.GraphRoot}}'
cd ~/src/github/LemcheNET/workstation/src/ansible && make drift-boundary    # read-only: the role agrees with what runs
```

**Rollback:** stop the containers, `rm ~/.config/containers/storage.conf`, `systemctl --user daemon-reload`, start them again: Podman is back on the untouched old store.

**Cleanup** (after a normal working day; data deletion, your call). The old store's files belong to subordinate uids, so remove it inside the user namespace:

```bash
podman unshare rm -rf --one-file-system ~/.local/share/containers/storage
sudo rm -rf --one-file-system /var/backups/podman-migrate-2026-10-22
```

---

## D. BOOT-1, Quadlet part: step-ca and Caddy without the network-online wait

`workstation-init` logged its mount checks at 22:03:07 and its next line at 22:04:10, three seconds after `NetworkManager-wait-online` timed out. It was blocked in `systemctl --user start step-ca`. Rootless Quadlets on Podman 5 are ordered after a wait for the system's `network-online.target` (`podman-user-wait-network-online.service`) unless `[Quadlet] DefaultDependencies=false` is set. **Not written into the roles yet:** on a Podman that does not know the key, the Quadlet generator rejects the file and the unit disappears, which would take the perimeter down. Check first:

```bash
podman --version
systemctl --user show -p After,Wants step-ca.service | tr ' ' '\n' | grep -iE 'network-online|wait-network'
man podman-systemd.unit 2>/dev/null | grep -n -A6 'DefaultDependencies'
```

If the man page documents the key, add to `roles/pki/templates/step-ca.container.j2` and `roles/caddy/templates/caddy.container.j2`:

```ini
[Quadlet]
# Loopback only: no wait for the system network (BOOT-1, 2026-10-22).
DefaultDependencies=false
```

then `make plan-…`/apply through the perimeter step (guarded: it restarts step-ca and Caddy). The boundary Quadlets order themselves after `network-online.target` explicitly (`roles/boundary/templates/quadlets/_unit.j2`); they start in parallel and do not hold the desktop, so they stay as they are for now.

**Separately, the cause:** Wi-Fi association needed three attempts (25 s each) on 22 Oct and was quick on 21 Oct. If it recurs: `journalctl -b -k | grep -iE 'iwlwifi|btintel|bluetooth' | tail -30`. One candidate (unverified): Bluetooth back on the same Intel AX200 since 20 Oct.

---

## E. Reboot and measure

```bash
systemd-analyze; systemd-analyze blame --no-pager | head -12
systemd-analyze critical-chain --no-pager | head -12
systemd-analyze blame --no-pager | grep cryptsetup
systemctl --failed --no-pager
```

Expect: no passphrase prompt; `systemctl --failed` empty (WSI-1 fixed, `openipmi` gone; `NetworkManager-wait-online` may still fail if Wi-Fi is slow, but nothing waits for it); `graphical.target` well under the 1 min 23.6 s baseline; the four keyfile volumes below their 10–15 s. Record the figures in the Operator Reference with the conditions.

---

## F. MCP-1: not a leak

`internal/mcp/client.go`: the gateway starts each STDIO MCP server once, at startup (`mcp.Start` → `podman-remote run --rm --interactive …`), and closes it on shutdown (stdin closed, kill after 5 s). The container therefore lives exactly as long as the gateway process; `great_wu` was a day old because the gateway was. `--rm` removes it when it exits. The Operator Reference §3 and the project instructions say "spawned per session", which is wrong.

Consequences, not defects: anything that unmounts `/srv/projects` must stop `sovereign-gateway.service` first (now in [vg-nvme-luks-per-lv-runbook](vg-nvme-luks-per-lv-runbook.md) §2 and step C1 here); and a hard kill of the gateway can leave the container running, which the §7 health-sweep line now shows. Whether file access should be per session (lazy start, idle stop) is a design decision for the gateway, not part of this change.

## Docs and code, same sitting

| Where | Change |
| :-- | :-- |
| Operator Reference §6 | WSI-1, OCP-1, LUKS-1, CNT-1 closed (or amended) with the §E figures; BOOT-1 amended; MCP-1 closed as "by design"; §3 Filesystem MCP row corrected |
| Project instructions ("spawns it per session") | Yours to edit: "once per gateway process" |
| `src/workstation-init/README.md` | Mentions the service order; check it names `openclaw-gateway` |
| Risk Register §7 | The gateway holds the rootless socket; unchanged, but the MCP container's lifetime is now stated correctly |
