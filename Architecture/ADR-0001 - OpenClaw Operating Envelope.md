---
type: note
scope: Architecture
subject: "ADR-0001 — OpenClaw operating envelope on quantum"
artifact: adr
status: proposed
owner: Valdemar Lemche
concepts:
  - openclaw
  - autonomous-agents
  - egress-control
  - zero-trust
  - local-ai
tags: [architecture, adr, openclaw, agents, security]
knowledge_tier: NORMATIVE
source_type: design
sources:
  - "Operator Reference"
  - "[Risk Register](Risk%20Register.md)"
  - "[AI Workflow Operating Model](../Specification/AI%20Workflow%20Operating%20Model.md)"
  - "[C4 Model - Implementation Decisions](C4%20Model%20-%20Implementation%20Decisions.md)"
  - "OpenClaw 2026.10.3 package docs (docs/ in the npm tarball), read 2026-10-14"
  - "Sandbox test runs of OpenClaw 2026.10.3 on Node 24.21.0, 2026-10-14 (Evidence below)"
date: 2026-10-14
aliases: [ADR-0001, OpenClaw ADR, OpenClaw Operating Envelope]
title: ADR-0001 - OpenClaw Operating Envelope
---

# ADR-0001 — OpenClaw operating envelope on quantum

## Status

**Proposed**, 2026-10-14. Implemented in `src/ansible/roles/openclaw` and
`roles/tetragon`. **Untested on quantum.** Tested in Claude's sandbox only, as
listed under *Evidence*. Becomes **Accepted** after `make agents` and the
verification in §Roll-out pass on the host.

## Context

[AI Workflow Operating Model](../Specification/AI%20Workflow%20Operating%20Model.md) gives the thinking work to Claude and Fable 5
and the research to NotebookLM. Nobody owns the repetitive work around the
vault: catching drift between the handbook and `src/`, finding generated-draft
residue, and normalising captures. Use case 6 in [Use Case](Use%20Case.md) ("Run Autonomous
Operations (OpenClaw)") names the tool but defines no envelope.

What the corpus specified for OpenClaw did not exist upstream:

- **The deployed role was fiction.** `roles/openclaw`, Ch 4 and the monoliths ran
  `python3 /var/lib/containers/openclaw/main.py` with `OPENCLAW_PORT` and
  `LLM_PROVIDER` variables. Upstream OpenClaw is a Node daemon
  (`openclaw gateway`, default port 18789). Its config is `openclaw.json`, with
  state in `OPENCLAW_STATE_DIR`. The AppArmor profile was written for python3.
- **The §5 contradictions stayed open.** Port 1234 vs 1984, and user
  `operator` vs `sandbox`.
- **D1, D3 and D5 were patched around a service that could not start.** The
  GitHub token had no consumer. `ProtectSystem` hardened a unit with no binary.
  Nothing restricted egress.

Upstream OpenClaw reaches the network by default in more places than its docs
suggest (see *Evidence*, E1–E3). On top of the documented update check,
telemetry, model-catalog refresh, OpenAI-default memory embeddings and mDNS, it
fetches the ClawHub plugin catalog at startup. No config key or environment
variable turns that fetch off in 2026.10.3. Configuration cannot be trusted as
the egress control.

Constraints: Invariants 1–8, and the open defects H1 (no `noexec` on the vault
volume), H16 (the vault has no version history), §4.1 (no classification
policy) and §4.3 (loopback bypass).

## Decision

OpenClaw runs on quantum as a **local-only, read-mostly night-shift clerk**. It
reads the vault and writes reports to an outbox outside the vault. It has no
shell, no web, no channels and no cloud model. Its egress is closed in the
kernel, not in its config.

| # | Decision | Closes / settles |
| :-- | :-- | :-- |
| A1 | **Upstream OpenClaw, pinned.** Node 24.21.0 LTS from the nodejs.org tarball (sha256 in host_vars). OpenClaw 2026.10.3 installed with `npm ci` from a lockfile committed in the role (412 integrity hashes), into versioned directories under `/opt/openclaw`. No auto-update. | The fictional Python service |
| A2 | **Dedicated system user `openclaw`**, home `/var/lib/openclaw`, no login shell, in no other group. Not `operator`, which owns the rootless Podman socket and `~/.config/sovereign-stack/credentials`. Not `sandbox`. | §5 "OpenClaw / rootless Podman user" |
| A3 | **Egress closed in the kernel.** The unit sets `IPAddressDeny=any` and `IPAddressAllow=127.0.0.1/32 ::1/128` (systemd cgroup-BPF). The resolver stub 127.0.0.53 is outside the allow list, so DNS does not resolve either. Tetragon observes every `tcp_connect` from the OpenClaw Node binary and **SIGKILLs** any loopback connection to a port other than Ollama's or OpenClaw's own. | D5 for this unit; E1–E3 |
| A4 | **Models: Ollama's native API, directly.** `models.mode: replace`, a single provider `ollama` (`api: ollama`, `http://127.0.0.1:11434`), and `plugins.allow: [ollama]`. No cloud provider exists in the config. OpenClaw's tool calling needs the native `/api/chat`; its docs warn that `/v1` breaks tool calls, and the gateway exposes only `/v1`. The local path is untokenized by design (D7). | Invariant 1 holds by construction |
| A5 | **No cloud escalation until §4.1 exists.** When the policy allows it, cloud access is added as a second provider pointing at the gateway (`127.0.0.1:8080`, `claude-*` names), with `:8080` added deliberately to the Tetragon port allowlist. Never as a direct provider. | Invariant 1, §4.1 |
| A6 | **Tool surface: `read`, `write`, `edit`, `ls` only.** `ls` (added 2026-10-15) lists a directory with Node's `readdir` and runs no subprocess; `find` and `grep` stay off, because they shell out to `fd` and `rg` and try to download them when missing. Denied: `group:runtime` (exec), `web`, `ui`, `messaging`, `nodes`, `media`, `automation` (the agent cannot schedule itself), `plugins` and `agents`. Exec approvals `security: deny`. `tools.fs.workspaceOnly: true`. Tool Search, Code Mode and elevated mode are off. Sandbox `off` in phase 1 (A12). | Risk Register §3 |
| A7 | **Data access.** The vault (`/srv/projects/second-brain`) is bind-mounted **read-only** at `workspace/vault`. Writes go only to `workspace/outbox`; `openclaw-outbox.path` gives new reports group read (the write tool creates them 0600). The workspace root is `root:openclaw 1770`, so the root-owned standing orders (`AGENTS.md`) cannot be replaced. Bootstrap persona files are skipped. **The agent never writes the vault in phase 1.** Read access is granted to the `openclaw` user alone by a POSIX ACL entry (`u:openclaw:rX`, plus a default entry on directories) on `vault_path`, except `.obsidian`, `.trash` and `.git`. `openclaw-vault-acl` reconciles it from the role and nightly from `openclaw-prep.service` (02:00), because tools that save through a temporary file leave 0600 files that a default ACL does not cover. The file's owner, group and mode bits are not changed. An excluded subtree gets no grant but is not hidden if it is already world-readable; hiding needs `InaccessiblePaths=`. | H1, H16, Risk Register §15; E10–E11 |
| A8 | **Background features off:** update check and auto-update, telemetry, model-catalog refresh, mDNS, the memory slot (`none`), Skill Workshop autonomy, heartbeat, all channels, and bundled and ClawHub skills. | E1–E4 |
| A9 | **Secrets.** The role generates the gateway token once into `/etc/openclaw/gateway-token`, owned by `openclaw`, mode 0400, in the root:openclaw 0750 config directory. The config references it as a file SecretRef. Not `LoadCredential=`: OpenClaw's file provider accepts only a private file the process owns, and systemd credential files are root-owned (failed on quantum 2026-10-15, reproduced and fixed in the sandbox). `/etc` is read-only to the unit, and `workspaceOnly` keeps the agent's tools away from it. The token never appears in env, units, the vault or a command line. **The GitHub token is dropped**: nothing consumes it. | D1 (closed by removal), Invariant 4 |
| A10 | **Port 1984, loopback.** The Control UI is reached only through the existing Caddy mTLS site `openclaw.sovereign.local`. Keeping 1984 leaves the Caddyfile and the perimeter step untouched. | §5 "OpenClaw port" |
| A11 | **Automations are declared, not clicked.** `openclaw_automations` in the role (overridable in host_vars) is reconciled by `openclaw-automations-sync`. Jobs prefixed `quantum-` are created, recreated on drift, or removed; other jobs are reported, never touched. Both shipped jobs are **created disabled**. Comparison work is done by scripts, not by the model: `openclaw-drift-pack` writes `workspace/inbox/drift-pack.md` at 02:00 (exact file:line references from the handbook chapters, host_vars and `src/ansible`), and `quantum-drift-report` only gives a verdict on each candidate. | Operator preference: one automated path; E10, E12 |
| A12 | **Confinement layering.** systemd hardening (`ProtectSystem=strict`, `ProtectHome`, `PrivateTmp`, `PrivateDevices`, no capabilities, `RestrictNamespaces`, `InaccessiblePaths` over the credential and data stores), plus the AppArmor named profile `openclaw`, **in complain mode first**. Node, V8, SQLite and the worker processes are unobserved on this host, which is the same path Ollama took (AA-1). Enforce after a clean capture. Podman sandboxing of tool runs (`sandbox.mode: all`, which `openclaw security audit` recommends for small models) is phase 2. | D3, AA-1 |
| A13 | **Resource envelope.** `MemoryHigh=3G`, `MemoryMax=4G` (idle RSS measured at 1.2 GiB), `maxConcurrent: 1`, and `OOMScoreAdjust=500`, so the agent dies before Ollama does. The old `-500` protected the least important process on the host. Jobs run 02:00–03:00 against `default_chat_model`, so they do not evict an interactive model. | Risk Register §1 |

```mermaid
---
config:
  theme: 'neo'
---
flowchart LR
subgraph UNIT["openclaw-gateway.service — user openclaw"]
  GW["OpenClaw gateway<br/>127.0.0.1:1984"]
  AG["agent turn<br/>tools: read · write · edit"]
  GW --> AG
end
subgraph WS["/var/lib/openclaw/workspace (root:openclaw 1770)"]
  AM["AGENTS.md<br/>root-owned, read-only"]
  VA["vault/ — read-only bind<br/>of /srv/projects/second-brain"]
  OB["outbox/ — the only writable output"]
end
OL["Ollama /api/chat<br/>127.0.0.1:11434"]
CA["Caddy mTLS<br/>openclaw.sovereign.local"]
NET(("Internet<br/>incl. DNS"))
AG -->|read| VA
AG -->|read| AM
AG -->|write| OB
AG -->|native API| OL
CA -->|Control UI| GW
UNIT -. "IPAddressDeny=any (cgroup BPF)" .-x NET
OP(["Operator"]) -->|reviews and promotes| OB
```

### Workloads

| Phase | Job | State |
| :-- | :-- | :-- |
| 1 | `quantum-drift-report`: handbook chapters vs `src/ansible` vs Operator Reference, as a report in the outbox | Declared, **created disabled** |
| 1 | `quantum-hygiene-report`: `[cite: NN]` markers, "Studio panel" preambles, missing frontmatter, broken wikilinks | Declared, **created disabled** |
| 2 | Capture inbox: normalise NotebookLM exports staged in the outbox | After the promotion path exists |
| 2 | Health-sweep narrative over Prometheus and the §7 read-only checks | Needs a read-only metrics path; not designed |

The deterministic parts of the hygiene check (regexes, frontmatter schema,
wikilink resolution) belong in a script under `make`. The agent adds value
only where a finding has to be read and judged.

## Consequences

**Positive**

- OpenClaw can start: an upstream binary, a valid config (`openclaw config
  validate` runs as `ExecStartPre=`), and a unit that matches the software.
- Egress fails closed whatever OpenClaw ships next. A new default call-home is
  dropped in the kernel, because no config change is needed to block it.
- The agent cannot reach the cloud, run a shell, write the vault, rewrite its
  own instructions, or schedule itself. Each of these was probed (E5).
- Three §5 contradictions and D1 close. D3 and D5 close for this unit.

**Negative / accepted**

- **Nothing the agent writes reaches Obsidian by itself.** The operator promotes
  outbox files by hand until phase 2. That manual step is the
  human-in-the-loop control (Risk Register §3), and it is deliberate.
- About 600 MB of Node modules under `/opt`, and a 15–45 s gateway start.
- Node and OpenClaw sit outside apt's signature chain. A bump means editing the
  host_vars pins and regenerating the lockfile.
- A 27B local model is weaker against prompt injection than a frontier model
  (the audit flags this). The tool surface, not the model, is the control.
- Vault content (read-only) is visible to the agent and to the local model.
  That is within D7 and leaves nothing on the host.

**Risks introduced** (Risk Register entries pending)

- The Tetragon policy uses two `matchArgs` on the same socket argument (address
  and port). That syntax is **untested**. If the policy does not reach
  `enabled`, `roles/tetragon` verify fails the step visibly, and `IPAddressDeny`
  stays the primary control in the meantime. Non-loopback connects are only
  observed by Tetragon, never killed. Killing them would kill the gateway on its
  ClawHub fetch, which the fence already drops.
- `IPAddressDeny=` needs cgroup v2 with BPF. That is the Kubuntu 26.04 default,
  but **unverified on quantum**. The verify step tests it from inside the
  unit's own cgroup.
- `/etc/credstore/openclaw.github-token` stays on disk until
  `openclaw_remove_github_token: true` is set, because deletion asks first.

## Evidence

Sandbox tests run 2026-10-14 against OpenClaw 2026.10.3 on Node 24.21.0, as a
non-root user, with the layout the role creates (`/opt/openclaw`,
`/etc/openclaw/openclaw.json` read-only, `/var/lib/openclaw`). Ollama was
replaced by a scripted stub that speaks `/api/chat`.

| # | Test | Result |
| :-- | :-- | :-- |
| E1 | Gateway start, documented defaults, `strace -e connect` | Outbound 443 to 4 hosts, including the hosted model catalog |
| E2 | Plus `update.checkOnStart: false`, `telemetry.enabled: false`, `catalogRefresh.enabled: false`, `plugins.allow: [ollama]`, `OPENCLAW_OFFLINE=1`, `DO_NOT_TRACK=1` | One remaining connection: **clawhub.ai** (plugin catalog feed, hardcoded in `official-external-plugin-catalog-source`) |
| E3 | Plus `OPENCLAW_CLAWHUB_URL` / `CLAWHUB_URL` overridden | Still clawhub.ai. No off-switch exists, hence A3 |
| E4 | Fresh state, default Skill Workshop and memory | Self-created jobs: `Memory Dreaming Promotion` and a weekly `skill-collection-review` with `exec` and `apply_patch`. Both gone after A8 |
| E5 | Scripted tool calls: `exec`, write `/tmp`, write `vault/`, overwrite `AGENTS.md`, read `/etc/passwd`, read `vault/note.md`, write `outbox/ok.md` | Not found · escapes root · EACCES · publish failed · escapes root · **read** · **written**. Same result from an isolated automation run |
| E6 | Tools offered to the model | `read`, `write`, `edit` (`read`, `write` for jobs with `--tools`). Before Tool Search and Code Mode were turned off, three meta-tools were also offered |
| E7 | `openclaw security audit` | Flagged world-readable config and state; the role sets 0640 and 0700. The small-model sandboxing note is phase 2 |
| E8 | `openclaw-automations-sync`: check, create, re-run, drift, re-run | Planned, created, no-op, recreated and removed, no-op |
| E9 | Config validation | `openclaw config validate` passes, and fails on an unknown key, so it is a real gate |
| E10 | **On quantum, 2026-10-15:** first manual run of `quantum-drift-report` (`qwen3.8:27b`, 32k context, tools `read`, `write`) | Failed after 658 s, nothing written. With no listing tool the model guessed about 30 chapter file names; 310 vault entries were 0600/0700 and unreadable to `openclaw` (EACCES); the context filled and auto-compaction left a final turn with no tools. The agent refused to invent a report |
| E11 | `openclaw-vault-acl` on ext4 with ACLs (sandbox): 0600 tree, 0711 root, excluded `.obsidian`, a symlink to `/etc/shadow` | Check reported the unreadable set; apply granted it; re-run was a no-op; the excluded file and the symlink target stayed unreadable. A new file under a granted directory is readable when created under umask 077, and **not** when created explicitly 0600 (`mkstemp`, atomic writes), hence the nightly reconcile. ntfs3 tested on quantum: E13 |
| E12 | `openclaw-drift-pack` on the staged chapters and host_vars, then the drift job against a scripted model with tools `read`, `write`, `ls` | Pack: 7.6 kB, 13 candidates (among them `/srv/projects` as ext4 in ch01/ch02, 64 GB RAM in ch01, GPU profiles at 290/410 W outside the 294–350 W cap range, amdgpu-install 6.3 against 31.50). The model was offered `openclaw_ls`, `read`, `write`; `ls`, a 20-line read of the pack, a 1-line read at a cited offset, and the outbox write all succeeded |
| E13 | **On quantum, 2026-10-15:** `make openclaw` with the ACL, pack and `ls` changes, then the drift job | ACLs on ntfs3 work: 335 of 1193 entries granted, 0 remaining. Pack: 16 candidates from 267 automation files. Job: 95 s, 75k tokens, no compaction, report written. Verdicts against the evidence: 13 correct, C1 wrong (8081 taken as hasher's, so "matches"), C10 and C11 right for the wrong reason. All three traced to the pack's wording (Risk Register §19). No quote was fabricated (C13, C14 checked against ch05:32–39). The report was 0600 despite `UMask=0027`: OpenClaw's write tool sets the mode itself, hence `openclaw-outbox.path` |
| E14 | **On quantum, 2026-10-15 10:58:** second drift run after the pack changes (`port-reassigned`, `unit-replaced`, compose header) | 132 s; report `2026-10-15-quantum-drift-report.md`, group-readable via `openclaw-outbox.path`. 15 candidates: 12 DRIFT correct, C1 now DRIFT with the compose-header evidence, C10–C12 UNSURE where DRIFT is right, 0 wrong, 0 fabricated. The hedging traced to the new "do not treat a match as proof" line; the pack now carries a verdict guide per kind and a `port-on-portless-service` kind, and Uncovered no longer lists units already reported as replaced. `quantum-drift-report` enabled through `openclaw_automations_enabled`. Also confirmed: quantum runs ROCm 10.0.0~pre4, so C2, C7, C15 were the handbook's drift, not the role's |

Not tested anywhere: the systemd unit (no systemd in the sandbox),
`IPAddressDeny`, AppArmor, Tetragon, the vault bind mount, `npm ci` on quantum,
and a real model turn.

## Roll-out

1. `make plan-openclaw` (dry run), then `make openclaw` (the `agents` step). This step installs,
   configures, starts and verifies. Verification is health, readiness, a
   denied outbound connect from inside the unit, an agent turn against
   `default_chat_model`, and the security audit with no critical findings.
2. `make tetragon` (guarded) loads `sovereign-openclaw-network`.
3. Run each job once by hand with `openclaw-ctl automations run <id>`
   (`automations list --all` shows the disabled jobs; `make openclaw` has just
   rebuilt the drift pack), then read the outbox. Add the job's name to `openclaw_automations_enabled` in host_vars when a report is useful.
4. After a week of complain-mode AppArmor logs: set
   `openclaw_apparmor_complain: false` and re-run `make agents`.
5. Phase 2, after H16 is closed and `storage-projects` is applied: promote
   outbox files into `Inbox/_agent/` in the vault, then sandbox tool runs in
   rootless Podman.

## Alternatives considered

- **Route OpenClaw through the gateway for every model call.** This gives one
  choke point and was proposed on 2026-10-14 in chat. It is rejected for the
  local path: the gateway speaks only `/v1`, and OpenClaw's tool calling
  breaks on `/v1`. A5 keeps the gateway as the only cloud path.
- **Rely on OpenClaw's own config for egress.** Rejected on E2 and E3.
- **Write directly into the vault through AppArmor-scoped paths.** Deferred.
  With no `noexec` (H1) and no history (H16), an agent write into the vault
  becomes code execution elsewhere and cannot be undone.
- **Keep the agent as `operator`.** Rejected (A2).
