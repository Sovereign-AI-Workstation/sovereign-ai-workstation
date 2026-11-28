Here is a comprehensive **Risk Register and Threat Assessment** for your Sovereign AI Workstation.

This assessment qualifies the specific vulnerabilities inherent to running local RAG pipelines, autonomous agents, and multi-cloud AI routing, along with the precise architectural mitigations we have designed to neutralize them.

### 1. Hardware Resource Exhaustion (OOM Panics)

- **Cause:** Because your system is constrained to 32 GB of system RAM, attempting to load a 32 B model with a massive context window can cause the 24 GB GPU VRAM to "spill" into the host memory.
- **Probability:** **High** (especially during deep RAG document analysis).
- **Impact:** **High** (Triggers Linux Out-Of-Memory killer, silently crashing active model runners and background agents).
- **Mitigation:**
  - Configure **8-bit or 4-bit Key-Value (KV) cache quantization** to cut the attention memory footprint in half, allowing 32,768-token buffers to fit entirely inside the GPU's GDDR 6 silicon.
  - Tune the Linux kernel (`vm.swappiness=10`) to eagerly use the dedicated Crucial SATA SSD swap drive to protect system RAM.
  - Apply systemd protections (`OOMScoreAdjust=-1000` for Ollama, `-500` for OpenClaw) to make your AI daemons immune to the kernel's OOM-killer.

### 2. Vector Database Inversion & PII Leakage

- **Cause:** Vector databases store documents as numeric arrays, but they are not anonymized. The "Vec 2 Text" extraction vulnerability proves that attackers can reconstruct up to 92% of a 32-token text exactly from its embedding using only the retrieval API.
- **Probability:** **Medium**.
- **Impact:** **Critical** (Exposes highly sensitive personal data, corporate intellectual property, or source code).
- **Mitigation:**
  - Deploy a **Stateless Tokenization Middleware** (using Microsoft Presidio and Databunker/Acra) to intercept documents at the ingestion layer.
  - This scrubs Personally Identifiable Information (PII) and replaces it with format-preserving tokens _before_ it is embedded into LanceDB, rendering vector extraction mathematically useless to an attacker.

### 3. Autonomous Agent Host-Escape (Prompt Injection)

- **Cause:** Background agents like OpenClaw autonomously parse directories, fetch web content, and execute shell skills. Adversarial instructions hidden in a retrieved RAG document or a web page can trick the LLM into executing malicious shell commands.
- **Probability:** **High** (Prompt injection is the OWASP #1 vulnerability for LLM applications).
- **Impact:** **Critical** (Compromises the host operating system, allowing lateral movement or data destruction).
- **Mitigation:**
  - Enforce **Kernel-level AppArmor Mandatory Access Control (MAC)**. The profile strictly limits OpenClaw's write access to its isolated container directory (`/var/lib/containers/openclaw/`) and explicitly blocks read/write access to sensitive credential directories like `~/.ssh/` and `~/.gnupg/`.
  - Implement **Human-in-the-loop approvals** for high-risk actions (like deployment or filesystem writes) before the tool executes.

### 4. Local Network Loopback Bypass

- **Cause:** Even with external mTLS enforced by Caddy, binding Ollama or LM Studio to `127.0.0.1:11434` leaves it listening unauthenticated on the host’s local loopback interface. A compromised local container or unprivileged user can address the backend directly, bypassing your reverse proxy's security filters.
- **Probability:** **Medium**.
- **Impact:** **High** (Renders perimeter mTLS and network tokenization useless).
- **Mitigation:** Configure inference engines to bind exclusively to a **UNIX Domain Socket** (e.g., `/run/ollama/ollama.sock`) instead of a TCP port, or isolate them in a dedicated Linux Network Namespace restricted to your Caddy container, forcing all traffic through the mTLS authorization flow.

### 5. State Corruption via Power & Thermal Events

- **Cause:** The workstation runs a 355 W GPU alongside a Ryzen 9 5900 X. Improper fan configuration can cause opposing airflows to violently collide, creating a "heat trap" that bakes the M.2 NVMe drives housing your active databases. Additionally, sudden power brownouts during LanceDB/SQLite writes will corrupt the state.
- **Probability:** **Medium**.
- **Impact:** **High** (Hardware degradation and permanent database corruption).
- **Mitigation:**
  - Implement a unidirectional **"Upward-and-Backward Chimney Flow"** fan layout (front/bottom intake, top/rear exhaust) to immediately evacuate CPU/GPU heat away from the motherboard.
  - Install a **1500 VA / 900 W Line-Interactive UPS** to condition power and provide a 5-minute automated shutdown window to gracefully close databases during an outage.

### 6. Plaintext Credential Exposure

- **Cause:** Storing master API keys (like `GITHUB_TOKEN`) directly inside world-readable systemd unit files (`0644` permissions), environment variables, or scripts.
- **Probability:** **High** (Common configuration oversight).
- **Impact:** **High** (Allows local privilege escalation and unauthorized external API access).
- **Mitigation:** Move all credentials into dedicated environment files (e.g., `/etc/openclaw/openclaw.env`), assign strict ownership (`root:root`), set permissions to `0600`, and inject them into services securely using systemd's `EnvironmentFile` directive.

---

## Added 2026-09-22 (code review of `src/`)

Sources: [Code Review 2026-09-22](../Review/Code%20Review%202026-09-22.md). These entries are verified against the code, not generated.

### 7. Gateway compromise equals host-user compromise

- **Cause:** The gateway container mounts the rootless Podman socket so it can start the Filesystem MCP server. Anything that controls the gateway can start a container with any of the socket owner's files mounted.
- **Probability:** Low. The gateway is loopback-only, behind mTLS.
- **Impact:** Critical. The whole account behind the socket is exposed, including the vault and the `llm-hasher` keys in its volume.
- **Mitigation (open):** Run the MCP server inside the gateway image as a plain child process and remove the socket mount.

### 8. Unauthenticated LAN access to TLS-only sites, and mTLS without per-site authorization

- **Cause:** Caddy listens on `:443` on every interface of a dual-homed host. AnythingLLM, Structurizr, Kroki and Niolesk need no client certificate. On the mTLS sites, any certificate issued by step-ca is accepted by all of them.
- **Probability:** Medium.
- **Impact:** High. AnythingLLM holds documents; a laptop certificate issued for the gateway also opens Databunker and Presidio.
- **Mitigation (open):** Bind TLS-only sites to loopback, or require client certificates on them. Issue site-scoped certificates from a dedicated intermediate and match on it per site.

### 9. Expired mapping writes a surrogate to disk

- **Cause:** When a mapping has expired (`MAPPING_TTL`, 24 h after last use), `detokenize` leaves the surrogate in place by design, and `write_file` then writes the surrogate where the secret used to be. Since 22 September detokenizing also refreshes the TTL, which narrows the window without closing it.
- **Probability:** Low.
- **Impact:** High. The config file is silently corrupted, for example with a fake API key.
- **Mitigation (open):** Keep hashes of purged tokens as tombstones and make `write_file` refuse content that contains one.

### 10. Agent write access to code in the vault

- **Cause:** OpenClaw may write anywhere in `/srv/projects/second-brain`. That tree holds Obsidian plugin JavaScript, VS Code tasks, git hooks, and the `src/` code and playbook that the operator runs as root.
- **Probability:** Medium, via prompt injection (see §3).
- **Impact:** Critical. A write there becomes code execution in another context.
- **Mitigation (partly done):** The OpenClaw AppArmor profile now denies writes to `.obsidian/`, `.vscode/`, `.git/` and `src/`. It is not yet loaded on the host. Open: narrow the writable area to a single inbox folder.

---

## Added 2026-09-25 (live-host session: Bluetooth HID and dual-boot disk exposure)

Sources: [Findings 2026-09-25 - Bluetooth HID and Cross-OS Disk Exposure](../Review/Findings%202026-09-25%20-%20Bluetooth%20HID%20and%20Cross-OS%20Disk%20Exposure.md). Verified against live host output, not generated.

### 11. Cross-OS raw block passthrough defeats the file-mode secret controls

- **Cause:** Handbook Ch 3's `Mount-Kubuntu.ps1` runs `wsl --mount \\.\PHYSICALDRIVE1 --bare`, attaching the Samsung 860 EVO - which carries `/`, `/boot/efi` and `/srv/datalake` - to the WSL2 VM. Root is deliberately left unencrypted to permit this. Root inside that VM is one `sudo` away and reads any file on the mounted ext4 regardless of mode. This directly undercuts §6 above and defect D1, both of which rest on `root:root` `0600` files injected by systemd.
- **Probability:** High. The passthrough is documented, scripted and in routine use.
- **Impact:** Critical. `/etc/credstore/*` and step-ca's root key material under `/etc/step-ca/certs/` - the trust anchor for every mTLS site - are readable from the Windows side. With write access, systemd units and `/etc` are modifiable, making a Windows-side compromise a path to root on the host that terminates the boundary. `/boot/efi` gains a second writer, compounding the Windows Boot Manager finding on `/dev/sda1`.
- **Note on integrity:** WSL2 uses a real Linux kernel, so journal handling is correct and corruption risk is far lower than a third-party Windows ext4 driver. Confidentiality and tamper exposure are unreduced.
- **Mitigation (open):** Never attach `PHYSICALDRIVE1`. Scope cross-OS sharing to `/srv/projects` and `/srv/corpora`, which are already `ntfs3` and already world-readable by `fmask`, and which Windows reads natively without WSL. If ext4 sharing is required, move that volume off the root disk - attaching a disk exposes every partition on it, so partition-level scoping is not a control. Until then, state explicitly wherever `0600` is claimed as a control that it protects against local unprivileged Linux users only; secrets needing more belong in Databunker or on a volume Windows cannot reach.
- **Documentation defect:** `Claude outputs/project-instructions.md` line 9 asserts Windows "never mounts the Linux disks". It is the losing document and needs correcting.

### 12. Bluetooth adapter permanently discoverable and pairable

- **Cause:** `bluetoothctl show` reports `Discoverable: yes` with `DiscoverableTimeout: 0x00000000` (never expires) and `Pairable: yes`, on the host that terminates the mTLS boundary. Observed on the Intel AX200 before it was deauthorized; verify the same on the Realtek BT500 now in use.
- **Probability:** Medium. Requires radio proximity.
- **Impact:** Medium. Unnecessary attack surface, and the precondition for the unauthenticated HID-injection class of bug (CVE-2023-45866 and successors). `ClassicBondedOnly = true` is currently the mitigating default and must not be relaxed.
- **Mitigation (open):** Set a finite `DiscoverableTimeout` and leave the adapter non-discoverable outside pairing windows. Keep `ClassicBondedOnly = true`.

### 13. Single input path at the lock screen

- **Cause:** The only keyboard is a Keychron K1 Pro whose hardware switch is Cable / Off / Bluetooth - it cannot be wired and on Bluetooth simultaneously. On Bluetooth, the link is not up when the lock screen appears, and reconnection after resume from S3 has been measured at minutes.
- **Probability:** High. Reproduced 25 Sep 2026.
- **Impact:** Medium. The operator cannot unlock the host. Not data loss, but it removes console access from the machine that runs the boundary services.
- **Mitigation:** Keep a second wired keyboard permanently attached. Disabling lock-on-resume is rejected: it trades console authentication for convenience on the host holding the key material. `bluetooth-resume.service` addresses reconnect latency but not the lock screen, and is untested.

---

## Added 2026-09-26 (live-host session: block layout, EFI partition, kernel eBPF capability)

Sources: live host output — `lsblk`, `findmnt`, `ls /boot/efi/EFI`, `/boot/config-$(uname -r)`, `/sys/kernel/security/{lsm,lockdown}`. Verified, not generated. See Sovereign AI Workstation - Operator Reference §2 and §6.

### 14. Windows and Linux share one EFI System Partition

- **Cause:** The Windows NVMe (`nvme0n1`, WD_BLACK SN7100) carries **no EFI System Partition** — its three partitions are a 16 MB Microsoft Reserved, the 1.8 TB NTFS data volume mounted at `/media/windows`, and an 855 MB WinRE recovery volume. `/boot/efi/EFI` on `sda1` (300 MB FAT32, Samsung 860 EVO) contains `BOOT`, `Microsoft` and `ubuntu`. Windows Boot Manager therefore lives on, and is updated on, the Linux boot partition. This confirms the "to check" item recorded 24 Sep from `os-prober`, and it is a distinct mechanism from §11: it operates through the native Windows boot path, with no WSL2 involvement.
- **Probability:** **High.** Windows feature updates rewrite their bootloader as a matter of course, and the partition is mounted and writable from both operating systems.
- **Impact:** **High.** Three separate consequences:
  - A Windows update can reorder the firmware boot entry or overwrite `EFI/BOOT/bootx64.efi`, and Ubuntu stops booting. This is the ordinary dual-boot failure, and the host is fully exposed to it.
  - **Removing the Windows NVMe does not isolate Windows.** Any containment plan that assumes physical separation of the two operating systems is wrong as built.
  - The host runs `lockdown=integrity` with Secure Boot and IMA/EVM active, but the partition anchoring that boot chain is writable by the other OS. The measured-boot story terminates at the ESP. `/boot/efi` also has a second writer through §11's raw passthrough, so there are two independent write paths to it.
- **Note:** 300 MB is also small for a shared ESP. shim, GRUB, fwupd capsules and the Microsoft bootloader compete for it, and a full ESP fails firmware updates quietly.
- **Mitigation (open):** Preferred — give Windows its own ESP on `nvme0n1` and remove `EFI/Microsoft` from `sda1`, so each OS owns its boot path. This is bootloader work and must be done with recovery media to hand. Interim — record SHA-256 baselines of `/boot/efi/EFI/{BOOT,ubuntu}` and verify them at boot, so a Windows-side rewrite is detected rather than discovered at the next reboot. eBPF and runtime tracing are **not** a control here: the writes happen while Linux is not running.

### 15. The vault is on a volume Windows can write, and writes there are code execution

- **Cause:** `/srv/projects` is `nvme1n1p2`, NTFS, on a disk carrying a Microsoft Reserved partition — it was partitioned by Windows and is natively readable and writable from a Windows session, with no WSL2 mount required. That volume holds `src/` (the Ansible playbook and scripts the operator runs as root), git hooks, Obsidian plugin JavaScript and VS Code tasks. `fmask=0113` makes every file world-readable on the Linux side.
- **Probability:** **Medium.** No adversary is required — an ordinary Windows-side compromise, or a synchronisation tool with a drive letter on that volume, suffices.
- **Impact:** **Critical.** Identical to §10 in effect: a write into that tree becomes execution in the operator's root context the next time the playbook is run.
- **The contradiction to settle:** §11's proposed mitigation scopes cross-OS sharing to `/srv/projects` and `/srv/corpora` on the grounds that they are "already world-readable by `fmask`, so nothing is lost". That reasoning holds for **confidentiality** and fails for **integrity**. §10 states that write access to this tree is a path to code execution. Both entries cannot stand as written. The corpus currently recommends sharing the one volume it elsewhere identifies as a code-execution surface.
- **Mitigation (open):** Pick one and record it as a decision: (a) share `/srv/corpora` only, and keep `/srv/projects` off the Windows side; (b) move `src/` off `/srv/projects` onto an ext4 volume Windows cannot reach, leaving only notes on the shared volume; or (c) accept the exposure and verify `src/` by signature or checksum before every playbook run. Option (b) also resolves the `noexec` friction recorded in §6. Until one is chosen, `src/` must not be executed without checking `git status` against a known-good remote.

---

## Amendments 2026-09-27 (post-hardware-change rebaseline)

Sources: live host — `lsblk -o …SERIAL`, `findmnt`, `/etc/fstab`, `dmidecode -t memory`, `power1_cap_min/max`, `efibootmgr -v`. See Sovereign AI Workstation - Operator Reference §2 and §6. A hardware change on 27 September added a dedicated NVMe for LanceDB, replaced the backup disk, shifted every SATA device letter, and rewrote `/etc/fstab`. Four existing entries change as a result. No entry is closed.

### §15 amended — the mitigation it silently relied on has been removed

`/srv/projects` was mounted `noexec` when §15 was written on 26 September. It is not any more: the rewritten fstab gives `LABEL=Projects` no `noexec`, while `LABEL=Corpora` keeps it.

`noexec` was never named as a control, but it was doing the work of one. It meant a file written into the vault from a Windows session could not be executed in place — `./script.sh` failed, and only a deliberate `bash script.sh` ran it. That friction was recorded in the Operator Reference as a *defect*, and removing it was reasonable on its own terms. Its removal also deletes the only barrier between "Windows can write the vault" and "Windows can plant an executable in the vault".

**Probability is now High rather than Medium.** Impact is unchanged at Critical. The three options in §15 stand, with a fourth that is cheaper than any of them: restore `noexec` on `LABEL=Projects`, keep invoking vault scripts as `bash script.sh`, and record that the friction is deliberate. The OpenClaw AppArmor profile's denial of writes to `src/`, `.git/`, `.obsidian/` and `.vscode/` is now the principal remaining control for the agent path — and it is still not loaded on the host.

### §1 amended — `/tmp` is now RAM

`/etc/fstab` mounts `/tmp` as tmpfs with `defaults,noatime,mode=1777` and **no `size=`**, so it may claim up to half of RAM: `findmnt` reports 15.6 GiB available on a 32 GiB host, with 1.7 GiB already resident. The host was at 20 GiB used with 10 GiB available at the time of measurement.

This is a new OOM path that the entry did not previously account for. A model download, a ComfyUI render or a corpus extraction writing into `/tmp` now competes directly with VRAM spillover, the Presidio containers and the JVM behind Structurizr for the same 32 GiB. The `vm.swappiness=10` and `OOMScoreAdjust` mitigations already listed do not bound a tmpfs. **Add: set an explicit `size=` on `/tmp`** — a few GiB is ample for this workload — or move it back to disk.

*2026-10-15:* `storage_identity` now declares the `/tmp` row with `size={{ tmp_size }}`, default `16G` (operator's choice), and resizes the live tmpfs. Not yet applied. At 16G the cap is pinned against RAM changes but is no smaller than the implicit 15.6 GiB, so this entry stays open until `tmp_size` is lowered.

Note also that usable VRAM is smaller than the entry assumes. `rocm-smi` reports 14 % of 24 GiB allocated at idle, roughly 3.4 GiB, consumed by three HDR displays. Size models against **~20.6 GiB**, not 24.

### §11 amended — the by-number mount is now actively unsafe

`Mount-Kubuntu.ps1` attaches `\\.\PHYSICALDRIVE1` by number. Adding an NVMe and replacing a SATA disk renumbered the Linux device letters wholesale (the 860 EVO carrying `/` moved from `sda` to `sdb`), and Windows `PHYSICALDRIVE` numbering is no more stable than that. The script may now attach a different disk than the one it was written for, in either direction: the intended target silently missed, or an unintended disk exposed to the WSL2 VM.

`src/wsl-mount/Mount-SharedDisks.ps1` already allowlists by serial and is the correct replacement. The serials are recorded in the Operator Reference §2. **Retire the by-number script**, including the three copies under `.trash/` if they are ever consulted. Until then, treat any `PHYSICALDRIVE` number appearing in the corpus as unverified.

### §14 amended — confirmed a second time, with the partition GUID

`efibootmgr -v` shows `Boot0000` (Windows Boot Manager, `\EFI\MICROSOFT\BOOT\BOOTMGFW.EFI`) and `Boot0002` (ubuntu, `\EFI\UBUNTU\SHIMX64.EFI`) resolving to the **same GPT partition, `00000000-0000-4000-8000-000000000004`**, at offset `0x1000` for `0x96000` sectors — 300 MiB, which is `sdb1` on the Samsung 860 EVO. `nvme0n1` still has no ESP. `BootOrder: 0002,0000`, firmware timeout 1 s.

One improvement: the ESP is now mounted `umask=0077` instead of `0022`, so it is no longer world-readable from Linux. That closes a read exposure and does nothing about the Windows write path, which is the actual risk. The entry stands unmitigated.

### Unchanged by the hardware change

- **§1 (RAM ceiling):** still 32 GiB. `dmidecode` confirms 2 × 16 GB `CMR32GX4M2C3200C16` at 3200 MT/s, one per channel, with `DIMM 1` empty in both channels. The Review §7 upgrade has not happened. An upgrade must match this kit or the four-module set may not train at 3200.
- **§5 (power and thermal):** **no UPS was added.** Nothing on USB matches, NUT is not installed. LanceDB now has its own NVMe, which changes where a brownout corrupts data, not whether it does. GPU thermals at rebaseline: edge 50 °C, junction 57 °C, **memory 72 °C** at 82 W — worth a second reading under sustained load, since memory junction is the sensor that matters for the M.2 heat-trap concern.
- **§2, §3, §6 to §10, §12, §13:** unaffected.

### Related defect, not a risk entry

Both documented GPU power profiles are outside what the driver accepts. `power1_cap_min` is 294 W and `power1_cap_max` is 350 W, while `sovereign-workstation-setup.yml` sets `--setpoweroverdrive 290` (below minimum) and `355` (above maximum), and Handbook Ch 5 specifies 410 W. Recorded as H2 in the Operator Reference §6 rather than here, because it is a correctness defect in the automation rather than a threat.

---

## Added 2026-10-07 (Biopass face authentication)

Sources: [biopass-install-runbook](../Automation/biopass-install-runbook.md), upstream source at `de2ffa4` (`auth/core/auth_config.cc`, `auth/core/model_registry.cc`, `auth/pam/helper.cc`), and `biopass_1.4.1_amd64.deb` (objdump, strace). Read from source and the binary. Not live-host output.

### 16. Biometric PAM policy is user-writable

- **Cause:** Biopass's `biopass-helper` takes its decision inputs from the authenticating user's home: `~/.config/com.ticklab.biopass/config.yaml` (thresholds, anti-spoofing, `ignore_services`) and `biopass.db`, which maps model ids to the file paths it loads into onnxruntime. In any root-run PAM stack (sudo, su, polkit-1, sshd, `common-auth`) the helper runs as root and obeys files `operator` can write. Separately, the 1.4.1 binaries carry `RUNPATH=/home/runner/work/biopass/...`, which is searched before the system library paths.
- **Probability:** Low while scoped to the screen locker. It becomes High the moment Biopass is added to sudo or polkit, because any process running as `operator` (an agent, a rootless container escape, a package script) could then grant itself root without a human present.
- **Impact:** Critical in a privileged scope. The sudo password, the only barrier between `operator` and root, is reduced to one file edit. Medium at the screen locker, where the risk is a presentation attack (a photo) by someone at the console. IR anti-spoofing with the BRIO mitigates that.
- **Mitigation (in place, untested):** `roles/biopass` scopes Biopass to `kde` (the screen locker), which runs as the user. It refuses `sudo`, `su`, `polkit-1` and `sshd` without `biopass_accept_root_escalation_risk: true`, and refuses `common-auth` outright. It diverts the `.deb`'s `pam-auth-update` profile so that profile cannot be enabled, removes Biopass from any PAM service outside the declared scope, diverts the package's `ld.so.conf.d` entry, and rewrites the RUNPATH of the four affected binaries from `/home/runner/...` to `/usr/lib/biopass`, so the bundled libcamera and onnxruntime are visible to Biopass alone.
- **Positive side effect:** Face unlock gives the lock screen a second input path for §13.
- **Residual:** The upstream design can only be fixed upstream. A root-owned per-user policy, for example under `/etc`, that the helper prefers under root would remove the issue for privileged scopes. Worth raising with TickLabVN before anyone considers sudo.

---

## Added 2026-10-15 (OpenClaw rebuilt on upstream)

Sources: [ADR-0001 - OpenClaw Operating Envelope](ADR-0001%20-%20OpenClaw%20Operating%20Envelope.md), OpenClaw 2026.10.3 package docs, sandbox test runs of 14 October (ADR §Evidence). Observed in Claude's sandbox, not on quantum.

### §3 amended — the mitigation now matches the software

The §3 mitigation described an AppArmor profile for a Python service that does not exist upstream. In `src/` as of 15 October, `roles/openclaw` does the following:

- Runs upstream OpenClaw as user `openclaw`.
- Removes the shell from the tool surface. The only tools are `read`, `write` and `edit`. Exec approvals are set to `deny`. `workspaceOnly` is set.
- Bind-mounts the vault read-only.
- Lets the agent write only to `/var/lib/openclaw/workspace/outbox`.
- Makes the standing orders root-owned, in a sticky directory, so the agent cannot rewrite them.

Prompt injection probes were run in the sandbox: exec, a write outside the workspace, a write into the vault, overwriting `AGENTS.md`, and reading `/etc/passwd`. Every one was refused. The human-in-the-loop control is the outbox: nothing reaches the vault until the operator promotes it. **Residual:** a 27B local model can still be steered into writing a misleading report. The operator reads reports as drafts.

### §15 amended — OpenClaw no longer writes the vault

The open mitigation ("narrow the writable area to a single inbox folder") is closed in `src/` by going one step further: the agent has **no** write path into the vault. Phase 2 of ADR-0001 adds one, behind H16 (version history) and the storage-projects step.

### 17. Upstream defaults call home, and one cannot be turned off

- **Cause:** OpenClaw 2026.10.3 contacts these services by default:
  - the update check
  - telemetry
  - the hosted model catalog
  - OpenAI for memory embeddings, when no provider is set
  - mDNS
  - **the ClawHub plugin catalog feed**. Its URL is hardcoded and no setting or environment variable disables it.

  Out of the box it also schedules its own background agent jobs ("dreaming" memory promotion and a weekly Skill Workshop review with `exec` and `apply_patch`).
- **Probability:** Certain. This is default behaviour.
- **Impact:** Medium. These calls carry metadata, not vault content, but every one is an egress path that Invariant 1 does not cover, and the jobs are unattended agent runs with write tools.
- **Mitigation (in `src/`, untested on quantum):** every documented switch is off (ADR-0001 A8). Egress is closed in the kernel by `IPAddressDeny=any` with a loopback-only allow list, which also blocks DNS, so whatever the config misses is dropped. Tetragon `sovereign-openclaw-network` kills any OpenClaw process connecting to a loopback port other than Ollama's or its own. Version bumps are pinned and deliberate: no auto-update.
- **Residual:** each OpenClaw upgrade can add a new default. Re-run the `strace -e connect` check from ADR-0001 E1–E3 before bumping `openclaw_version`.

### 18. OpenClaw runs outside apt's signature chain

- **Cause:** Node comes from a nodejs.org tarball. OpenClaw and 340 dependencies come from npm.
- **Probability:** Low per release. It accumulates with every bump.
- **Impact:** High. This code reads the whole vault.
- **Mitigation (in `src/`):**
  - The Node tarball is sha256-pinned in host_vars, checked from two vantage points.
  - OpenClaw is installed with `npm ci` from a committed lockfile (412 integrity hashes), as root, with the filesystem read-only except the install directory.
  - Only OpenClaw's own postinstall script runs.
  - The installed tree is root-owned and not writable by the service.

### 17 amended — automatic triage (observed on quantum 2026-10-15)

After a failed start, OpenClaw 2026.10.3 runs "automatic triage" by itself. It tried to update its own package (refused: `/opt/openclaw` is read-only to the unit) and looked for a Codex or Claude Code CLI on its PATH to hand the failure to (none found). `OPENCLAW_SERVICE_REPAIR_POLICY=external` does not stop it, and no setting disables it. Containment: the unit's PATH is `/opt/openclaw/node/bin:/usr/bin:/bin`, egress is fenced to loopback, and the AppArmor profile in **enforce** mode allows exec of `node`, `sh` and `dash` only. Until enforce mode, do not install an agent CLI into `/usr/bin`.

### 19. The agent trusts the framing of its input pack (observed on quantum 2026-10-15)

- **Cause:** `quantum-drift-report` judges candidates that `openclaw-drift-pack` prepares, and its prompt says the pack is exact. In the first run, 13 of 16 verdicts were right for the right reasons. The three misses (C1, C10, C11) each repeated a weakness in the pack's wording: a port that exists in host_vars was taken as proof the chapter was right, and "no `.service` template" was read as "unmanaged".
- **Probability:** High for any wording the script gets wrong. A 27B local model does not second-guess a source it was told is exact.
- **Impact:** Low while reports are drafts that Valdemar reads. It rises if reports are promoted into the vault unread (ADR-0001 roll-out step 5).
- **Mitigation (in `src/`):** the pack is the control, so fixes go into the script, not the prompt. `port-owner` became `port-reassigned`, with the owning service and the compose header named. `unit-unmanaged` is split into `unit-replaced` (with where the service is deployed) and `unit-unmanaged`. The compose header is read, and proxy upstreams are not flagged.
- **Residual:** every new check kind needs one run reviewed by hand before it is trusted. Spot-check the verdicts against the pack after any change to the script.

## Added 2026-10-15 (Lemonade Server for image generation)

### 20. A local inference server that can route to the cloud

- **Cause:** Lemonade Server 11.x can forward requests to cloud providers (`cloud_providers`, `wire_format: anthropic`), with keys from `LEMONADE_<PROVIDER>_API_KEY` or `POST /v1/cloud/auth`. Its API has no authentication on quantum, so any loopback client can configure a provider at runtime. That path would skip the gateway and tokenization (Invariant 1).
- **Probability:** Low. It needs a local process to configure a provider deliberately.
- **Impact:** High. Raw workstation text would reach a provider.
- **Mitigation (in `src/ansible/roles/lemonade`, untested on quantum):** the service runs on a Podman network with `Internal=true`, so the container has no route out. `config.json` sets `cloud_providers: []`, `offline: true` and `no_fetch_executables: true`. The play fails if the network is not internal, if the container is attached to any other network, or if its environment carries a `LEMONADE_*API_KEY`. No Caddy site and no hostname.
- **Residual:** rootless port publishing on an internal network is unverified on this Podman version. If it fails, the play fails at the health check. The fallback is a Tetragon connect policy like OpenClaw's, not a default network.

### 21. Warm-up downloads outside any egress policy

- **Cause:** the first `make lemonade` runs a throwaway container with egress. It pulls the model from Hugging Face and lets Lemonade fetch its sd-cpp backend binary from GitHub. Neither download is checksum-pinned by this corpus.
- **Probability:** Low per run.
- **Impact:** Medium. An unpinned binary runs with GPU access, with no egress afterwards.
- **Mitigation:** the image is digest-pinned. The warm-up runs once per (model, backend, image digest) and is recorded by a marker file. The service never fetches again.
- **Open:** §4.1 (classification and egress policy) has to rule on model and binary downloads in general, Ollama's included.

## Added 2026-10-15 (Hermes Agent)

### 22. An agent with a shell and a cloud model

- **Cause:** Hermes Agent runs shell commands chosen by a model, and its main model is Claude (through the gateway). A prompt injection in a cloned repository or an issue body can steer it.
- **Probability:** Medium. It reads untrusted GitHub content by design.
- **Impact:** High without containment: loopback services are unauthenticated (§4), and the vault is world-readable on ntfs3 (`fmask=0133`).
- **Mitigation (in `src/ansible/roles/hermes_agent`, untested on quantum):** uid `hermes` with no groups; every session is a transient systemd unit (`ProtectSystem=strict`, `ProtectHome`, `PrivateDevices`, data stores in `InaccessiblePaths`, writes only to its state and `/srv/datalake/hermes/work`); nftables fence `inet hermes_fence` allows loopback only to the gateway and off-host only to GitHub's published ranges; the launcher refuses to start without the fence. `make verify-hermes` probes all of it from inside the sandbox.
- **Residual:** what the agent can do on GitHub with the token (push, open PRs) and in the workspace. DNS queries through the stub resolver are an exfiltration channel the fence does not close.

### 23. GitHub hosts models too

- **Cause:** the fence allows GitHub by IP range. GitHub Models and Copilot endpoints can share those ranges, so a raw-text route to a cloud model is not excluded by the network layer alone (Invariant 1).
- **Mitigation:** no GitHub provider is configured; the token must be fine-grained with no `Models` or `Copilot` permission (the role's prompt says so); Hermes' OAuth providers are unused. The verification cannot prove this; it is a token-scope control.
- **Open:** check which `api.github.com/meta` keys cover `models.github.ai` and `api.githubcopilot.com`, and exclude them if they are separable.

### 24. Install-time supply chain

- **Cause:** `make hermes` fetches the Hermes source (GitHub, pinned commit), uv (GitHub release, sha256-pinned), a managed Python (GitHub) and the Python dependencies (PyPI, hash-locked by the repo's `uv.lock`). The commit pin is trust-on-first-use; upstream ships many optional integrations.
- **Mitigation:** install runs as root outside the fence and produces a root-owned venv that `hermes` cannot modify; `hermes update` cannot write it. Updates are a deliberate re-pin.

### 25. Agent workspace on the datalake volume

- **Cause:** clones and builds land in `/srv/datalake/hermes/work`, shared with Lemonade's models.
- **Mitigation:** `MemoryMax`/`TasksMax` on sessions; the launcher refuses if the volume is not mounted. No disk quota yet.

### §21 amended

- Hermes adds GitHub egress for uid `hermes`, enforced by its own fence. The D5 egress policy should absorb `inet hermes_fence` when it lands.

## Added 2026-10-15 (Cowork VM reaches host loopback)

### 26. The Claude desktop app's VM reaches host loopback services (observed on quantum 2026-10-15)

- **Cause:** the Claude desktop app runs a Linux VM for Cowork sessions (`device_bash`). Its user-mode NAT forwards the VM's gateway address `10.0.2.2` to the host's loopback. From inside the VM, `curl http://10.0.2.2:11434/api/version` returned Ollama `0.34.0`, and `/api/tags` and `/api/ps` listed the installed and loaded models. No other port was probed.
- **Why it differs from §4:** §4 assumes a local container or an unprivileged user on the host. Here the client is a VM that a **cloud model** drives remotely. A Cowork session can run local inference, and it can probably reach every other loopback listener too: LM Studio `:1234`, `llm-hasher :8081`, the gateway `:8080`, and Databunker `:3000`, which holds the token mappings. All of this bypasses Caddy mTLS (Invariant 5). If `llm-hasher` or Databunker answers, the tokenization boundary can be reversed from the cloud side (Invariant 1).
- **Probe (read-only, `GET /` plus one health path per port, approved 2026-10-15):**

  | Port | Service | From the VM |
  | :- | :- | :- |
  | 443 | Caddy | TCP open; TLS handshake refused without a client certificate (expected) |
  | 1234 | LM Studio | closed (not running) |
  | 3000 | Databunker | TCP accepted, then reset. Inconclusive: Databunker down, or the rootless port forwarder has no backend |
  | 5001 / 5002 | Presidio analyzer / anonymizer | HTTP; `/health` on 5002 returned 200 |
  | 8000 | Kroki | HTTP 200 |
  | 8017 | Niolesk | HTTP 200 |
  | 8080 | gateway | HTTP 404 on `/` and `/health`: **reachable** |
  | 8081 | `llm-hasher` | HTTP 404 on `/` and `/health`: **reachable** |
  | 8090 | Structurizr | HTTP 302 |
  | 8188 | ComfyUI | closed (not running) |
  | 11434 | Ollama | HTTP 200 |

  No tokenize, detokenize, inference or write endpoint was called.
- **Probability:** High. Observed.
- **Impact:** Critical. The gateway and `llm-hasher` answer the VM directly, without mTLS. Whether `llm-hasher` will detokenize for an unauthenticated caller is the open question. Re-test Databunker once its state is known.
- **Mitigation (open):**
  - The §4 fix closes this path too: move the backends to a UNIX socket or a network namespace that only Caddy reaches. It is coupled with running Ollama as a non-root user on ext4 (Operator Reference, Invariant 7).
  - Interim: a uid-based nftables rule cannot tell the VM apart from the desktop user's own clients, because both run as the same uid. Two interim options: put an nftables match on traffic from the VM's process or cgroup, or disable the Cowork VM's network when the session doesn't need it. Check which of these the desktop app supports.
- **Open:** §4.1 (classification and egress policy) has to decide whether a Cowork session may use local inference at all.

## Added 2026-10-16 (local speech service)

### 27. An unauthenticated speech service on loopback

- **Cause:** Speaches (`127.0.0.1:8030`, `roles/speech`) has no API key: a key would have to be an environment variable (Invariant 4). Any local process can submit audio for transcription or text for synthesis, can download further models through `POST /v1/models/{id}` if it ever had a route out, and per §26 the Claude desktop app's VM can probably reach it too. Speaches also has a chat/realtime path that forwards to `CHAT_COMPLETION_BASE_URL`.
- **Probability:** Medium (reachable by design, like Ollama).
- **Impact:** Low. The service stores no transcripts or audio and holds no credentials; the abuse is CPU time and a channel to run local inference on supplied audio.
- **Mitigation (in `src/ansible/roles/speech`, untested on quantum):** `Internal=true` network (no route out, so the chat path and model downloads fail), `HF_HUB_OFFLINE=1`, Gradio UI off, published on `127.0.0.1` only; the play fails if the network is not internal, the container is on any other network, or a key variable is in its environment. No Caddy site, no hostname.
- **Residual:** as §20 — rootless publishing on an internal network is unverified; the §4.3 fix (UNIX socket or namespace) would cover this service too.

### 28. Audio cannot be tokenized

- **Cause:** the boundary tokenizes text. Audio and synthesized speech carry the same content with no redaction possible, and Open Notebook's UI lets anyone with the app password add a cloud STT/TTS provider (OpenAI, ElevenLabs, Deepgram, Azure) with a stored credential.
- **Probability:** Low (needs a deliberate UI action).
- **Impact:** High. Raw spoken content of sources would leave the host, around the gateway (Invariant 1).
- **Mitigation:** the role registers only the local service, without a stored credential, and points the `_STT`/`_TTS` endpoints at loopback. **Proposed rule for §4.1: speech never goes to a cloud model.** Not technically enforced: Open Notebook's container has egress (it reaches the gateway via pasta, but nothing blocks a provider URL).
- **Open:** §4.1 has to adopt or reject the rule; enforcement would be an egress fence on the Open Notebook pod (D5).

### §21 amended

- `make speech` adds a second warm-up with egress: Speaches downloads both models from Hugging Face at their current revision (not pinned by this corpus). It runs once per (STT model, TTS model) pair; an image update does not re-open egress.

## Added 2026-10-16 (inference tiers: CPU Ollama, MoE in RAM, warm set)

### 29. Two more unauthenticated inference listeners on loopback

- **Cause:** `ollama-cpu` (`127.0.0.1:11435`, `roles/ollama_cpu`) and `llama-moe` (`127.0.0.1:11436`, `roles/llama_moe`) answer any local process without auth, as Ollama and LM Studio do (Invariant 5), and per §26 the Claude desktop app's VM may reach them.
- **Probability:** Medium (reachable by design).
- **Impact:** Low–medium. Local inference and embeddings on supplied text; neither stores prompts. `ollama-cpu` cannot write the model store (read-only mount, AppArmor `deny … wl`, `DynamicUser`) and has no network beyond loopback (`IPAddressDeny=any`); `llama-moe` the same, plus it serves one fixed model.
- **Mitigation (`ollama-cpu` applied and verified 16 Oct, zero AppArmor denials in enforce; `llama-moe` not applied):** loopback bind asserted by both roles, no Caddy site, no hostname, `NoNewPrivileges`, `ProtectSystem=strict`, AppArmor (`ollama-cpu` enforce, `llama-moe` complain until a capture is clean).
- **Residual:** the §4.3 fix (UNIX socket or namespace) has to cover these two as well.

### 30. llama-moe runs on Ollama's bundled runtime and reserves VRAM permanently

- **Cause:** Ollama 0.34 cannot place MoE experts in RAM, so `roles/llama_moe` runs `/usr/local/lib/ollama/llama-server` with `GGML_BACKEND_PATH` pointing at Ollama's `rocm_v7_2` backend. That is not a supported interface: an Ollama upgrade can rename the backend directory, change flags, or drop the binary. Separately, the ~3.5–5 GiB it holds is gone from Ollama's budget for as long as it runs.
- **Probability:** High for the VRAM effect, medium for breakage on upgrade.
- **Impact:** Medium. `qwen25-32b-q4km-8k` (21.2 GB VRAM delta, MOD-4) no longer fits beside the chat model plus llama-moe; Ollama would evict or spill layers to the CPU (the H14 symptom, silently slow). After an upgrade, llama-moe may fail to start (visible) or start on the CPU backend (slow, not visible).
- **Mitigation:** the role asserts the binary and backend exist, refuses to start without `llama_moe_vram_needed_gib` free, and fails verification if any Ollama model is not fully on the GPU or llama-moe holds more than `llama_moe_vram_max_gib`. It is not part of `make`; `make llama-moe` is guarded. Re-run it after every Ollama upgrade.
- **Applied 16 Oct 13:21.** 721 MiB VRAM free with both resident. A switch to any other Ollama GPU model evicts the chat model, and its reload then competes with llama-moe's reservation: the H14 spill becomes possible. Operating rule in the change record (`ollama ps` after a switch; restart Ollama on any CPU share; stop llama-moe before the 32B or image work).
- **Found and fixed 16 Oct:** a second ROCm process beside Ollama's runner kept the GPU at 100 % / ~190 W while idle (~100 W around the clock). `GPU_MAX_HW_QUEUES=1` on llama-moe restores idle (92 W) at no measured decode cost. Applies to any future second GPU process (LM Studio, ComfyUI, Lemonade).
- **Open:** a monitor (blackbox or the GPU textfile collector) alerting when a resident Ollama model is not 100 % GPU; a check that llama-moe is on ROCm (`ROCm0` in its log).

### 31. RAM is now a shared budget

- **Cause:** 125 GiB now carries the page-cache warm set (≤ 40 GiB, reclaimable), `ollama-cpu` (MemoryMax 12G), `llama-moe` experts (~17 GiB RSS, MemoryMax 28G), Speaches, Presidio and the JVM containers, ComfyUI's model offload, and `/tmp` (tmpfs, H5).
- **Probability:** Low today (105 GiB available at idle, 16 Oct).
- **Impact:** Medium. Under pressure the page cache goes first (by design), then systemd-oomd acts on user slices (H17).
- **Mitigation:** every new consumer has a `MemoryMax=`; nothing is `mlock`ed (`ollama_warm_pin` deliberately not implemented); the warm set has a budget assert.

## Added 2026-10-16 (OneDrive client and GUI)

### 32. A file-sync path to Microsoft that bypasses the gateway

- **Cause:** `roles/onedrive` (`make onedrive`) installs abraunegg/onedrive and OneDriveGUI for `operator`. Every file placed under a `sync_dir` leaves the host for Microsoft untokenized. That is outside Invariant 1 (storage, not a model), and §4.1, which should rule on it, does not exist. Same class as the Copilot AppImage (Operator Reference §4).
- **Probability:** Medium. A copy, a symlink or an agent's output landing in `~/OneDrive` is an easy mistake.
- **Impact:** Medium–high, depending on what gets synced. Deletions sync both ways too (the client's `classify_as_big_delete` guard is 1000 items).
- **Mitigation (in `src/ansible`, untested):** preflight refuses a `sync_dir` that is the home itself, a dot-directory, a symlink, or overlaps the vault, `/srv`, `/var/lib`, `/etc` or `/opt`, in either direction; `skip_symlinks = "true"` seeded per profile; one sync engine per account (the systemd units are kept disabled); the AppImage is root-owned and sha256-pinned; the OBS key is checked by fingerprint every run and the package pinned to that origin.
- **Residual:** nothing stops a process running as `operator` from writing into `~/OneDrive`. OpenClaw and Hermes run as their own users and cannot. The refresh token (`~/.config/onedrive/accounts/<profile>/refresh_token`, 0600) is a bearer credential to the whole OneDrive and is readable by anything running as `operator`, including from Windows over the WSL2 passthrough (§11). Proposed §4.1 rule: only Public and Internal data may be placed in a sync_dir; nothing derived from the vault, the corpora or a tokenized session.
- **Supply chain:** OBS project `home:npreining` (third party, maintainer scripts run as root) and a GitHub-released AppImage. Both pinned; neither reproducible here.

## Added 2026-10-17 (reinstall: TPM-only unlock of the root volume)

### 33. The root volume unlocks without a secret

- **Cause:** decision 17 Oct for the reinstall (quantum-reinstall-dr-runbook Phase 0.3, 8.3): the LUKS2 root on the 970 EVO 250 GB gets a TPM2 token bound to **PCR 7 only** (Secure Boot state), no PIN. The SN7100 volumes unlock from a keyfile on root, so one TPM unseal opens every disk.
- **Probability:** Low (needs physical access).
- **Impact:** High if it happens. (a) **Whole machine stolen:** it boots to the SDDM login, so the disks are protected only by the login password and the running system's attack surface. (b) **Evil maid:** `/boot` and the initramfs are unencrypted and outside PCR 7; someone with brief physical access can add a hook to the initramfs that captures the unsealed key at the next boot. Secure Boot verifies the kernel, not the initramfs.
- **What it still protects:** a drive removed from the machine, or the machine booted from other media or with Secure Boot off, stays locked (PCR 7 changes, the TPM refuses to unseal). Disposal and RMA are covered.
- **Mitigation:** Secure Boot on with a firmware password, so PCR 7 cannot be changed casually; autologin off; screen lock; passphrase and a `systemd-cryptenroll` recovery key kept as fallback slots, stored offline (never in the vault or a cloud chat). Upgrade path without reinstall: `systemd-cryptenroll --wipe-slot=tpm2 --tpm2-device=auto --tpm2-pcrs=7 --tpm2-with-pin=yes`.
- **Residual:** accepted by the operator (17 Oct). Rationale: theft of the whole desktop is a burglary, where the workstation's data is not the main loss; TPM-only unlock matches the posture of his employer's BitLocker deployment on laptops. Revisit if the machine leaves the house or holds data whose classification (§4.1, still missing) says otherwise.

## Added 2026-10-20 (reinstall: boundary state not recoverable)

### 34. The boundary's state is in no backup and was not harvested

- **Cause:** found during the reinstall DR test (quantum-reinstall-dr-runbook Phase 12, 20 Oct). The Phase 9 harvest did not include the llm-hasher volume (`sovereign_vault-data`: the tokenization vault and its key), Databunker's volume (`sovereign_databunker-data`) or `~/.config/sovereign-stack/env` (which held `DATABUNKER_MASTERKEY`). The nightly backup (`ai-state-backup`, D12) covers AnythingLLM only. The old disks were wiped, so all three are gone.
- **Probability:** Certain on any rebuild until fixed; it has now happened once.
- **Impact:** Medium today, rising with use. Every surrogate issued before 20 Oct that is stored anywhere (notes, exports, agent outputs, app histories) can no longer be detokenized; Databunker records are lost. Fail closed, so nothing leaks, but the data behind the surrogates is unrecoverable.
- **Done 20 Oct:** the boundary was started fresh. `roles/boundary` now generates the Databunker master key once into `credentials/databunker.env` (0400, never in the journal) and seeds the non-secret env file; neither is overwritten on later runs. Untested at the time of writing.
- **Open:** add both volumes (`podman volume export`) and `credentials/databunker.env` to the backup, encrypted, and to the harvest list in the runbook (Phase 9). Write a restore test. Decide whether mappings are meant to outlive `MAPPING_TTL=24h` at all; if not, record that the vault is ephemeral by design and back up only Databunker.

## Added 2026-10-20 (libvirt/KVM for a Windows 11 guest)

### 35. The libvirt socket is root, and Ubuntu hands it to every sudo user

- **Cause:** on 26.04 (libvirt 12.0.0-1ubuntu5), the `libvirt-daemon-driver-qemu` postinst adds every member of `sudo` to `libvirt` on every configure, upgrades included. `60-libvirt.rules` lets that group manage `qemu:///system` without a password. Whoever can talk to that socket can give a guest any host block device or path, which is root in all but name. Any process running as operator would inherit it: the desktop, the Claude desktop app's shell, anything an agent or a browser exploit starts as uid 1000.
- **Probability:** Certain on a stock install, and again after every libvirt upgrade.
- **Impact:** High: a passwordless path from uid 1000 to root.
- **Mitigation (applied 20 Oct, [libvirt-change-record](../Automation/libvirt-change-record.md)):** `libvirt_access: polkit`. `libvirt-sock` is 0666 and `auth_unix_rw = "polkit"`, so every connection from operator needs the admin password (`auth_admin_keep`, KDE agent), and `pkcheck` confirms that non-interactive processes are not allowed. `roles/libvirt` removes operator from `libvirt`. Its verify fails while he is a member, so `make drift` / `make audit` catch the post-upgrade re-add. TCP and TLS sockets are masked.
- **Residual:** between a libvirt upgrade and the next role run, operator is passwordless root again. That window is open until something re-runs the role after `apt upgrade`; nothing does today. LV-1 (closed 20 Oct): the prompts after install came from the `plaintop` desktop widget polling the read-write socket; it now uses `virsh --readonly`. The gate worked as intended; the residual lesson is that desktop software assumes `libvirt` membership, and the pressure to "just add the group" is how this risk gets reopened.

### 36. A guest is an egress path that does not go through the gateway

- **Cause:** the Windows 11 guest (Visio, Access) reaches the network over passt as an ordinary host process would. Windows and Microsoft 365 send telemetry by default, sync to OneDrive, and offer Copilot. Copilot is a **cloud model**. Anything copied into the guest (a shared folder, the clipboard, a file dropped into `/srv/vm/iso`) can leave by those routes, and none of them passes the tokenization boundary.
- **Probability:** Medium: the guest exists "just in case", but whatever is opened in it is workstation data.
- **Impact:** High where Invariant 1 applies. Copilot in the guest is exactly the direct cloud-model call the gateway exists to prevent.
- **Mitigation (applied):** no NAT network (no dnsmasq listener on virbr0, no host-wide `ip_forward`). No shared folders or clipboard integration are configured by the role. The guest's AppArmor profile confines QEMU to its own images.
- **Open (needs §4.1):** proposed rule: workstation data classified above public is not opened in a guest with network access; the guest runs with its NIC removed or link-down except for activation and updates; Copilot is disabled in the guest (Group Policy `TurnOffWindowsCopilot`, Microsoft 365 Copilot off). Not a decision until the classification policy exists.

### 37. A VM backup set holds the BitLocker disk and its key together

- **Cause:** the Windows guest must use BitLocker (employer requirement), sealed to the guest's vTPM (swtpm). The vTPM state lives in `/var/lib/libvirt/swtpm/<uuid>` on the root fs, and `libvirt-guest-backup` copies it next to the disk image, because a disk restored without it opens only with the recovery key. Whoever has a full set can boot the guest with the same OVMF and swtpm and unseal BitLocker. The guest's encryption gives no protection *within* a backup set.
- **Probability:** Low (it needs read access to `/var/backups` as root, or the disk itself).
- **Impact:** High: a work-managed Windows disk, decrypted.
- **Mitigation (in `src/ansible`, untested):** sets live only on q_backups (LUKS2, keyfile in `/etc/cryptsetup-keys.d` on the TPM-unlocked root, Risk Register §33), root 0700, two kept. Never copy a set off the host without separate encryption. BitLocker's recovery key is escrowed by the employer (Entra ID), not stored on quantum.
- **Open:** libvirt can encrypt the swtpm state with a libvirt secret (`<encryption secret='…'/>` on the TPM backend). That would split the key from the set, but the secret then needs its own backup. Not done; decide when the guest exists.

## Added 2026-10-22 (vg_nvme re-layout: LUKS per LV)

### 38. Model weights and game files are unencrypted at rest

- **Cause:** since 22 Oct the SN7100's `games` (`/srv/games`) and `models` (`/srv/models`) LVs are plain ext4 ([vg-nvme-luks-per-lv-runbook](../Automation/vg-nvme-luks-per-lv-runbook.md)). Encryption there cost ~46 % of single-stream read speed (Operator Reference CRYPT-1) and protected public data only. `projects` and `lancedb` stay encrypted (LUKS2 on the LV, TPM2 PCR 7).
- **Probability:** Medium that something private lands there by habit: a fine-tune or LoRA trained on private documents, a Modelfile whose system prompt carries private context, an Ollama derivative, a game screenshot or save with personal content.
- **Impact:** Medium. Whoever gets the disk reads those files without any key. The rest of the host is unaffected.
- **Mitigation:** proposed §4.1 rule (not decided): *public artefacts (downloaded model weights, game files) may sit unencrypted at rest; anything derived from private data (projects, embeddings, vector stores, fine-tunes, Modelfiles with private prompts) stays encrypted.* Consequences: private derivatives go to an encrypted volume (`/srv/projects`, `/srv/datalake`), never `/srv/models`; `ollama_catalogue` derivatives built by `roles/ollama` carry only public parameters.
- **Open:** the rule needs §4.1. A check that `/srv/models` holds only catalogue blobs (digests known from the registry) would make it enforceable.

### §33 amended — two more volumes unlock without a secret

`q-projects` and `q-lancedb` unlock by TPM2 (PCR 7, no PIN), like the root, so the §33 risk (a stolen machine boots to the login screen with its data volumes open) now covers them too; before 22 Oct the SN7100 unlocked from a keyfile on the TPM-unlocked root, which is equivalent. Their passphrase slots are the fallback when PCR 7 changes; the header backups are in `/var/backups/luks-headers/` (q-backups) only, until copied to the external disk.


## Added 2026-10-24 (vault/code split, ADR-0002)

### 39. The whole vault is synced to Google in plaintext

- **Cause:** [ADR-0002 - Vault in Google Drive](ADR-0002%20-%20Vault%20in%20Google%20Drive.md). The vault's work tree lives in the Google Drive bisync tree (`roles/gdrive`), so every note, including the Operator Reference, this register and `Review/`, is stored by Google in plaintext. Same class as §32 (OneDrive): a file path to a third party that bypasses the gateway and tokenization.
- **Probability:** Certain that Google holds the content; Low that it is read by someone who should not (account takeover, a mis-shared folder, a Drive-connected app with broad scope).
- **Impact:** Medium. The reader learns the host's design, its open defects and where its credentials live (not their values, which never enter the vault: Invariant 4). High if something forbidden by ADR-0002 §6 (secrets, raw corpora, unredacted personal data, session transcripts) is written into the vault anyway.
- **Mitigation:** bisync never uploads `.git`, `.obsidian/plugins/*/data.json`, `.obsidian/workspace*.json` or `.vscode/` (`gdrive_vault_excludes`), and stops when its filters file is missing; the three plugin credentials were rotated before the split and purged from both histories; ADR-0002 §6 lists what must never be written into the vault; Google account 2FA (operator, not verified here).
- **Open:** a pre-sync scan (secret patterns) that fails the bisync closed, as the 20 Oct plan's publisher did. Not written.

### 40. Git dirs under a root the cloud-path tool loop can write

- **Cause:** after the split both git dirs sit under `/srv/projects` (`/srv/projects/workstation/.git`, `/srv/projects/workstation-vault.git`). The gateway's Filesystem MCP server mounts `/srv/projects` read-write for the lifetime of the gateway (Operator Reference §3, MCP-1), and its path validator has no deny rule for `.git`. A model on the cloud path, steered by a prompt injection in any file it reads, can write `.git/hooks/*` or `.git/config` (`core.hooksPath`, `core.fsmonitor`, `core.sshCommand`): the next `git` command run by `operator` executes it.
- **Probability:** Low (needs a cloud session with file tools and a successful injection), but the write needs no further foothold.
- **Impact:** High: code execution as `operator`, who holds the rootless Podman socket and the GitHub SSH key.
- **Mitigation (proposed, split plan D7):** narrow the Filesystem MCP root to `/srv/projects/workspace` (exists, empty) — a boundary change, gateway restart. Defence in depth: deny any path segment `.git` in `PathValidator.ts`. `vault-split check` refuses to proceed while the root is `/srv/projects` unless `VS_ACCEPT_MCP=1`.
- **Open:** decision D7.
