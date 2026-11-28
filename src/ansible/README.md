---
type: note
scope: Operations
subject: "Sovereign AI Workstation — Ansible"
artifact: ansible-tree
status: draft
owner: Valdemar Lemche
concepts: [ansible, automation, workstation, operations]
tags: [automation, ansible, reference]
sources:
  - "src/sovereign-workstation-setup/ (the monolith being replaced)"
  - "Operator Reference"
  - "Live host, 27 Sep 2026"
date: 2026-09-27
title: "Sovereign AI Workstation — Ansible"
---

# Ansible

Roles and playbooks for `quantum`. This tree replaces
`src/sovereign-workstation-setup/`, which stays in place until this one has run
clean on the host.

## Running

```bash
cd src/ansible
make            # converge everything, in dependency order; re-run after each reboot
make plan       # dry-run every step, change nothing
make status     # converged / reboot pending / not run, per step
make rocm       # one step (plus anything before it not yet done)
make redo-rocm  # forget a step so the next `make` re-runs it
make verify-models  # catalogue: GPU fit per model, images via the gateway (evicts the preload)
make drift      # every applied step: converge dry run, in sync / DRIFT / FAILED (read-only)
make audit      # drift, then the live verify tags of each step found in sync
make reconcile  # re-converge the steps the last drift/audit found drifted
```

`make` replaces the hand-run sequence (added 2026-10-04, untested on quantum):

- `bin/prereqs` runs first, every time: finishes an interrupted dpkg (refuses
  if a kernel/GPU package is pending), fails on any all-NUL file in the tree
  (H13; restored from git where the vault has history), installs the collections, pins the Tetragon download
  against its release checksum and the amdgpu-install `.deb` by
  trust-on-first-use (asks), and reads the gateway's upstream API key without
  echo. (The OpenClaw GitHub token prompt is gone: ADR-0001 A9.)
- `bin/converge` runs each step: dry run; nothing to change → done; changes →
  apply (guarded steps show the diff and ask; `YES_GUARDED=1` skips that).
  Steps that need a reboot record the boot they ran in, offer to reboot, and
  verify themselves on the next `make`.
- State is per host, outside the vault: `~/.local/state/quantum-ansible/`
  (`stamps/`, `logs/`). A step re-runs when its playbook, its roles, or
  `ansible.cfg`/inventory change.
- Order: common → rocm → inference → agents → boundary → init → tetragon →
  openlinkhub → storage-corpora → storage-projects ⟳ → boot ⟳ → bluetooth ⟳
  (⟳ = reboot, one per boot-path change). `howdy` (PAM, guarded) waits on
  `common` only. Biopass is no longer a step (it never worked with the BRIO);
  `make biopass-remove` is its rollback, to run before `make howdy`.
- OneDrive (2026-10-16): the guarded `onedrive` step waits on `common` only.
  abraunegg/onedrive from OBS + OneDriveGUI AppImage; profiles in host_vars
  `onedrive_profiles`. Sign in once per profile in OneDriveGUI afterwards.
- Google Drive (2026-10-20): the guarded `gdrive` step waits on `common` only.
  Pinned rclone + `rclone bisync` user timer; ~/GoogleDrive bound from
  /srv/sync/GoogleDrive in fstab. Run `rclone config` once afterwards.
- libvirt (2026-10-20): the guarded `libvirt` step waits on `common` only and
  is in neither tier. System-mode libvirt for the Windows 11 guest; pools on
  vm, polkit-gated socket, NAT network off (guests use passt), smoke guest.
  `make plan-libvirt`, `make libvirt`, `make verify-libvirt`.
- Models (2026-10-15): `ollama_catalogue` in host_vars is the one list. The
  inference step pulls it and builds the tag-derived models; the apps step
  registers it in Open Notebook. `make verify-models` measures it.
- Speech (2026-10-16): the guarded `speech` step, between boundary and apps,
  runs Speaches (faster-whisper STT + Kokoro TTS, CPU) on `127.0.0.1:8030` on an
  `Internal=true` network after a one-time model download. With
  `speech_enabled: true` the apps step points Open Notebook's STT/TTS at it and
  registers both models. `make plan-speech`, `make speech`.
- git ai (2026-10-17): `roles/git_ai`, in the apps step and runnable alone with
  `make plan-git-ai` / `make git-ai`. User-level: `~/.local/bin/git-ai-commit`
  (from `../git-ai/`), `alias.ai`, the `[ai]` git config. It refuses non-loopback
  endpoints and Ollama cloud models, and checks the model before it writes
  anything. Runbook: `Automation/git-ai-runbook.md`.
- Drift (2026-10-20, `bin/audit`): `make drift` runs every stamped step's own
  playbook and arguments (`PLAY_<step>` in the Makefile, the same table the
  converge recipes and `make plan` use) under `--check --diff`, and lists the
  tasks that would change. `make audit` adds a live run of the step's verify
  tags (`VFY_<step>`), only for steps found in sync, because most verify tasks
  are skipped in check mode. Steps without a stamp are reported, not checked;
  stamps are never touched. `make reconcile` forgets the drifted stamps and
  converges them through `bin/converge` (guarded steps ask). One step:
  `make drift-<step>`, `make audit-<step>`. Report: `$STATE/audit/latest/`.
  Steps with no verify tags yet (drift only): common, bluetooth, perimeter,
  boundary, speech, apps, init, monitoring, lemonade, llama-moe, models.
- Deliberately outside `make`: D2 (set `ollama_run_unprivileged: true` in
  host_vars after storage-projects), `make models` (~60 GiB of copies),
  `make podman-rootless H10_SETTLED=1` (the graphroot holds the hasher keys).

Directly, without make:

```bash
sudo -v                       # required: see ansible.cfg
ansible-galaxy collection install -r requirements.yml
ansible-playbook --check --diff site.yml
```

`sudo -v` first is not optional. Kubuntu 26.04 ships sudo-rs 0.2.13, which wraps
rather than replaces the prompt Ansible passes with `-p`, so `-K` times out
whenever sudo actually has to ask. Cached credentials leave no prompt to
mismatch. Upstream: trifectatechfoundation/sudo-rs#1461, ansible/ansible#85837.

## Layout

| Path | Holds |
| :--- | :--- |
| `ansible.cfg` | Inventory, roles path, `become`, the sudo-rs note |
| `inventory/hosts.yml` | One host, local connection. No SSH in this topology |
| `inventory/host_vars/quantum.yml` | **The declared state of the host.** Hardware, storage by label and serial, identity, paths, ports |
| `site.yml` | Convergence. Imports only the unguarded playbooks |
| `playbooks/storage.yml` | Guarded: fstab and service identity |
| `playbooks/inference.yml` | Ollama |
| `playbooks/openlinkhub.yml` | Guarded: udev, the OpenRGB handover, linger |
| `roles/storage_identity/` | `quantum` group, service accounts, mount options |
| `roles/ollama/` | Binary, units, `/etc/default/ollama`, start-up env check and model preload, AppArmor profile, derived models |
| `roles/openlinkhub/` | Corsair iCUE LINK fans, pump, PSU and lighting |
| `playbooks/agents.yml`, `roles/openclaw/` | Upstream OpenClaw (pinned Node + lockfile) as a local-only vault clerk: `openclaw-gateway.service`, kernel egress fence, read-only vault, outbox, `openclaw-ctl`, declared automations. `make plan-openclaw`, `make openclaw`. [ADR-0001 - OpenClaw Operating Envelope](../../Architecture/ADR-0001%20-%20OpenClaw%20Operating%20Envelope.md). Old role in `_superseded/` |
| `playbooks/howdy.yml`, `roles/howdy/`, `roles/ir_emitter/` | Guarded: Howdy 3.0 IR face unlock (built from source, dlib in a venv) for the login greeter (`sddm`) and the screen locker (`kde`); the BRIO's IR emitter re-armed from PAM. `Automation/howdy-install-runbook.md` |
| `playbooks/speech.yml`, `roles/speech/` | Guarded step `speech`: Speaches (local STT + TTS, OpenAI-compatible, CPU) as a rootless Quadlet on `127.0.0.1:8030`, `Internal=true` network, models in `/srv/datalake/speech/hub`. Warm-up downloads the models once; verify asserts loopback-only, no egress route, both models present and a TTS→STT round trip offline. Consumer: Open Notebook. Closes MOD-1 |
| `playbooks/onedrive.yml`, `roles/onedrive/` | Guarded step `onedrive`: abraunegg/onedrive from the OBS repository (key checked by fingerprint every run, package pinned to that origin, ≥ 2.5.11) and OneDriveGUI 1.3.2 AppImage (sha256) in `/opt/onedrivegui`, menu entry, autostart; seeds each profile in `onedrive_profiles` once and refuses any sync_dir overlapping the vault or `/srv`. `make plan-onedrive`, `make verify-onedrive`; rollback `-e onedrive_state=absent`. `Automation/onedrive-change-record.md`, Risk Register §32 |
| `playbooks/gdrive.yml`, `roles/gdrive/` | Guarded step `gdrive`: rclone 1.75.2 upstream release (sha256) in `/opt/rclone`, linked at `/usr/local/bin/rclone`; `/usr/local/libexec/gdrive-bisync` run by `gdrive-bisync.timer` (user, every 15 min, first run `--resync`); fstab bind `/srv/sync/GoogleDrive` → `~/GoogleDrive` (`nodev,nosuid,noexec,nofail`, immutable mount point). Fails closed when sync or the bind is down; refuses any sync_dir overlapping the vault or `/srv`; timer stays off until the `gdrive:` remote exists. `make plan-gdrive`, `make verify-gdrive`; rollback `-e gdrive_state=absent`. Risk Register §32 (extend to Google) |
| `playbooks/libvirt.yml`, `roles/libvirt/` | Guarded step `libvirt`: QEMU 10.2 + libvirt 12.0 (monolithic `libvirtd`), virt-manager, OVMF Secure Boot, swtpm, passt. Installed under a temporary `policy-rc.d` so nothing starts unconfigured. Pools `default` → `/srv/vm/images` (root 0711) and `iso` → `/srv/vm/iso` (admin_user); fails closed unless `/srv/vm` is vm. `libvirt_access: polkit` (socket 0666 + `auth_unix_rw = "polkit"`, admin_user removed from `libvirt`, which the package adds every sudo member to) or `group`. NAT network `default` off unless `libvirt_default_network: true` (dnsmasq on virbr0, ip_forward). `libvirtd-tcp/tls.socket` masked. Smoke: transient q35 guest with Secure Boot, TPM 2.0, qcow2 on vm and a passt NIC; fails on any AppArmor denial. `libvirt-guest-backup.timer` (03:40): shut-off guests → `/var/backups/libvirt/<guest>/<ts>/` incl. NVRAM and vTPM state (untested, no guest yet). `make plan-libvirt`, `make verify-libvirt`; rollback `-e libvirt_state=absent`. **Applied and verified on quantum 20 Oct.** `Automation/libvirt-change-record.md` |
| `playbooks/biopass.yml`, `roles/biopass/` | Superseded by Howdy (2026-10-07), kept for its rollback (`make biopass-remove`); not in `make`. `Automation/biopass-install-runbook.md` |

`inventory/host_vars/quantum.yml` is the point of the exercise. The corpus contradicts
itself on the mainboard, RAM, the filesystem under `/srv/projects`, the gateway
implementation, the ports and the service users. Every number a role needs is
declared once there and referenced by variable, so a correction lands in one
place instead of six documents.

It sits **under `inventory/`**, and that is not cosmetic. Ansible resolves
`host_vars/` relative to the inventory source and to the directory of the
playbook being parsed. With `import_playbook`, the second of those is
`playbooks/`, never the tree root — so the root-level `host_vars/` this tree
shipped until 2026-10-02 was never read by anything, including `site.yml`. Every
role referencing `admin_user`, `ports.*`, `quantum_gid`, `ollama_models_dir` or
`vault_path` would have failed on an undefined variable at first contact;
`playbooks/openlinkhub.yml` was simply the first one run. Measured against
ansible-core 2.21.4 in all four playbook/inventory combinations.

## Guarded playbooks are not in `site.yml`

Anything that edits fstab, the bootloader, the initramfs or a boundary service
runs deliberately and on its own. `playbooks/storage.yml` is guarded and
additionally refuses to write without `-e confirm_apply=true`.

## What the roles encode that the monolith did not

- **The D2 coupling is a dependency, not a comment.** `roles/ollama` declares
  `storage_identity` in `meta/main.yml`, and asserts that `/srv/projects` carries
  `gid={{ quantum_gid }}` before it will run the daemon unprivileged. Setting
  `ollama_run_unprivileged: true` without the storage change now fails at the
  assertion instead of starting a daemon that cannot write its store.
- **The AppArmor profile permits the ROCm runners.** The profile inlined in the
  monolith allowed neither `/usr/local/lib/ollama` nor `/opt/rocm`, so loading it
  in enforce mode would have left Ollama without a GPU. It also never permitted
  the real model store. Both fixed; the vault stays denied.
- **The unit is a template.** `OLLAMA_PORT` is gone — Ollama does not read it,
  and the live server listens on 11434 only because that is the default inside
  `OLLAMA_HOST`. Flash attention, KV cache type and max loaded models are set
  explicitly, verified against `envconfig/config.go` and the FAQ on 2026-09-27.
- **The thermals role replaces a procedure that could never have run.** Ch 5 §5
  and the OpenLinkHub block in the monolith clone
  `github.com/m-weigand/openlinkhub`, which does not exist, write an invented
  `/etc/openlinkhub/openlinkhub.json` schema against device names that were never
  real, and install `MODE="0666"` on every Corsair HID. `roles/openlinkhub`
  installs the pinned upstream release instead, as a systemd **user** service with
  group-owned device nodes, and removes those three artifacts if the monolith ever
  ran. Fan curves are not declarable: they live in the daemon's own database.
  `Automation/openlinkhub-install-runbook.md` §1 holds the full correction.
- **OpenRGB is a dependency, not a coincidence.** It and OpenLinkHub open the same
  `hidraw` nodes, and the first to arrive holds them. The role stops and disables
  OpenRGB and parks its autostart entry; it never uninstalls it.

- **No `shell` in the storage path.** Pre-flight reads `ansible_facts.mounts` and
  `ansible_facts.devices`; fstab is `ansible.posix.mount`; verification
  re-gathers mount facts. The predecessor was a shell script in YAML, and every
  defect found on 2026-09-27 came from procedural steps depending on each
  other's side effects under `--check`.

## Not yet ported

`common` (FHS directories, apt packages), `rocm`, `podman_rootless`,
`automation` (the cron scripts), `workstation_init`, `boot_plymouth`
(`sovereign-boot.yml`) and `bluetooth_hid` (`bluetooth-hid.yml`). The last two
are the best-written playbooks in the old tree and convert nearly mechanically.

The monolith's OpenLinkHub tasks (lines 116-175 of
`new_sovereign-workstation-setup.yml`) are **not** ported and must not be run.
They are superseded by `roles/openlinkhub`; delete them when the monolith goes.

Status: untested. Nothing here has run against `quantum`.

## Updating the container software (2026-10-14)

```bash
make update-check      # read-only: pinned vs latest stable, per update-manifest.yml
make update            # table, confirmation, backups, new pins, make compose, converge
make update-rollback   # restore the pins from before the last update
```

`bin/update` covers the app and monitoring containers only. It reads the newest
stable tag from the registry (same prefix/suffix as the pinned tag, no
pre-releases, SurrealDB capped at v2), resolves its digest, rewrites
`<name>_image` / `<name>_image_digest` in `host_vars/quantum.yml`, regenerates
`../compose/apps`, stops the app units, tars their data to
`$STATE/update/<timestamp>/`, and converges `apps` and `monitoring`. A tag that
now serves different content than the pin is reported RETAGGED and never
applied. The perimeter and boundary images are reported, not changed.
Status: UNTESTED on quantum (lookups and pin rewriting tested elsewhere).
