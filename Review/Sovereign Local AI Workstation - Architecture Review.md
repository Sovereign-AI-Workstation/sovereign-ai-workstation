---
type: note
scope: Reframe
subject: Sovereign Local AI Workstation - Architecture Review
initiative:
domain:
artifact: architecture-review
status: draft
owner: Valdemar Lemche
concepts:
  - local-ai
  - data-sovereignty
  - zero-trust
  - workstation
  - hybrid-ai
tags:
  - tooling
  - local-ai
  - architecture-review
  - sovereignty
  - zero-trust
  - mermaid
knowledge_tier: REFERENCE
source_type: review
semantic_weight: 3
capabilities: []
technologies: []
adrs: []
sources:
  - "[00_Sovereign_AI_Workstation_Handbook_Overview](../Handbook/00_Overview_and_Architecture.md)"
  - "[Local AI Architecture Blueprint](../Handbook/local-ai-architecture-blueprint.md)"
  - "[Sovereign Local AI Workstation Software Architecture](../Specification/Sovereign%20Local%20AI%20Workstation%20Software%20Architecture.md)"
  - "[Platform Specification](../Specification/Platform%20Specification.md)"
  - "Strategic Briefing - AI Agent Infrastructure and the Global Memory Supply Crisis (2026)"
date: 2026-08-30
aliases:
  - Sovereign Local AI Workstation - Architecture Review
  - Local AI Workstation Review
  - Workstation Review
title: Sovereign Local AI Workstation - Architecture Review
linter-yaml-title-alias: Sovereign Local AI Workstation - Architecture Review
date created: Sunday, August 30th 2026, 12:00:00 pm
date modified: Sunday, August 30th 2026, 12:00:00 pm
---

# Sovereign Local AI Workstation — Architecture Review

_A review of the Local AI corpus: what holds, what breaks, and the one decision that would make the whole thing coherent._

> [!NOTE]
> **What this note is**
> A structured review of everything under `Architecture/Tooling/Local AI/` as it stood on 30 August 2026 — the nine-chapter handbook, the blueprint, the software architecture, the platform specifications and the Ansible automation. It is deliberately opinionated and organised by consequence, not by document order. Findings that were raised and then **corrected by the owner** are retained in [3. Corrections Accepted](#3-corrections-accepted) rather than deleted, so the reasoning survives.

---

## 0. Validation Pass — 31 August 2026

> [!WARNING]
> **The prose was corrected; the executable automation was not**
> A revision pass was applied to the corpus on 30 August. **The handbook chapters absorbed most of the technical corrections. `Automation/sovereign-workstation-setup-v2.yml` was not touched** (last modified 08:43, before the review). The documentation and the automation that provisions the machine now disagree — which is a worse state than before the review, because a reader who trusts the corrected chapters will run a playbook that still contains the original defects.

### 0.1 Status of findings

| Ref  | Finding                                        | Status                                                                                                                                                                               |
| :--- | :--------------------------------------------- | :----------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| D1   | `GITHUB_TOKEN` plaintext in unit file          | **Fixed in Ch 4** (`EnvironmentFile=/etc/openclaw/openclaw.env`) — still plaintext in the playbook                                                                                   |
| D2   | Ollama `User=root`                             | **Fixed in Ch 4** (`User=ollama`, `ProtectSystem=strict`, `ProtectHome=yes`, `ReadWritePaths=`) — still `root` in the playbook. **See [0.2 Regression introduced by the D2 fix](#02-regression-introduced-by-the-d2-fix)** |
| D3   | OpenClaw `ProtectSystem=full`                  | **Not fixed** — unchanged in both                                                                                                                                                    |
| D4   | AppArmor missing exec rule                     | **Fixed** — now `/usr/local/bin/ollama mix,`                                                                                                                                         |
| D5   | `network tcp,` permits arbitrary egress        | **Not fixed** — a comment now says "egress control is delegated to nftables", but no nftables ruleset exists anywhere in the corpus                                                  |
| D6   | `\${VAR}` escaping in shell scripts            | **Fixed in Ch 6 / Ch 7** — still present in `Automation/Setting up Architecture as Code.md` (lines 110, 145)                                                                         |
| D7   | `del ... empty_cache()` SyntaxError            | **Fixed**                                                                                                                                                                            |
| D8   | `CUDA_VISIBLE_DEVICES` after import            | **Fixed** — now `HIP_VISIBLE_DEVICES`                                                                                                                                                |
| D9   | 200 vs 100 loop mismatch                       | **Fixed**                                                                                                                                                                            |
| D10  | `rocm-smi` microwatts                          | **Fixed in Ch 5** (`290` / `355` watts) — still `290000000` in the playbook                                                                                                          |
| D11  | Rootless Podman `graphroot` ownership          | **Not fixed** — playbook untouched                                                                                                                                                   |
| D12  | Backup scope undeclared                        | **Not fixed**                                                                                                                                                                        |
| §4.1 | Data classification & egress policy            | **Not created** — no such document exists                                                                                                                                            |
| §4.2 | `OLLAMA_MODELS` still on NTFS                  | **Not fixed** — and now actively blocking, see below                                                                                                                                 |
| §4.2 | `fmask=0113` "keeps scripts runnable"          | **Not fixed** — claim unchanged in Ch 2                                                                                                                                              |
| §4.3 | Loopback bypass of the mTLS boundary           | **Not fixed**                                                                                                                                                                        |
| §6   | PCIe "15% to 20%" prefill claim                | **Not fixed** — unchanged in Ch 1                                                                                                                                                    |
| §6   | Vec2Text "92% of text records"                 | **Not fixed**                                                                                                                                                                        |
| §6   | Bifrost 11µs                                   | **Fixed** — now attributed "(according to vendor self-benchmarks at 5,000 RPS)"                                                                                                      |
| §6   | LiteLLM 257.7ms                                | **Not fixed** — still stated as fact                                                                                                                                                 |
| §6   | KV-cache quantization ignored                  | **Not addressed**                                                                                                                                                                    |
| §8   | Version suffixes in filenames                  | **Fixed** — all nine chapters de-versioned                                                                                                                                           |
| §8   | Blueprint ↔ Handbook build conflict            | **Not fixed** — Blueprint still specifies Ubuntu 24.04                                                                                                                               |
| §8   | "Gemini Notebook" byline, `[cite: NN]` markers | **Not fixed** — byline intact, 138 markers remain                                                                                                                                    |
| §2   | Hybrid reframe                                 | **Not applied** — Blueprint still reads "SaaS Decoupling Roadmap" and "Claude Pro and Gemini Pro Replacement"                                                                        |
| §7   | DDR4 figures in the memory briefing            | **Not added** — briefing remains DDR5-only                                                                                                                                           |

### 0.2 Regression introduced by the D2 fix

> [!CAUTION]
> **Ollama will not be able to write its model store**
> Chapter 4 now runs the daemon as `User=ollama` with `ReadWritePaths=/srv/projects/ollama_models`. But `/srv/projects` is an `ntfs3` mount with `uid=1000,gid=1000` — **every file and directory on that volume is owned by uid 1000 regardless of what systemd permits**. The `ollama` system user cannot write there, so model pulls and cache writes will fail.
>
> The two findings are coupled: the D2 fix is only safe once `OLLAMA_MODELS` moves to ext4 as recommended in [4.2 Narrow what lives on NTFS](#42-narrow-what-lives-on-ntfs). Applying D2 alone converts a security finding into a functional outage. Either move the model store, or the mount would have to be re-uid'd to the service account — which breaks the owner's own access to the shared volume.

### 0.3 New issues introduced by the revision

- **Duplicate source of truth.** `sovereign-ai-workstation-handbook.md` (83 KB, all 8 chapters) now sits at the folder root alongside the nine individual chapter files. Every future correction must be applied twice, and the consolidated copy already carries the unfixed claims — the PCIe figure, Vec2Text, `fmask`, the byline. Nominate one as normative and delete or clearly mark the other.
- **Chat transcript leaked into vault notes.** `Architectural Overview Diagram.md` opens with _"I have dispatched … directly to your Studio panel!"_ and closes with an offer to generate a docker-compose manifest. `Automation/openclaw-apparmor-profile.md` and `Automation/sovereign-workstation-setup.md` have the same pattern. These are assistant turns, not documents.
- **Frontmatter schema violation.** `Architectural Overview Diagram.md` has no YAML frontmatter at all, against the rule in the vault's own `CLAUDE.md`. It also renders its architecture as ASCII art rather than Mermaid, against the house standard.
- **Link breakage from the de-versioning.** Removing the version suffixes broke every wikilink that targeted them. This note's links have been repaired; a vault-wide check found no other affected notes.

---

## 1. Verdict

**As a build manual this is strong work. As an architecture it is not finished — and the gap is one document, not one hundred.**

The physical layer is the best part of the corpus and the part most worth keeping verbatim: PCIe lane-splitting analysis, workload-to-spindle allocation, FHS discipline, and the "unplug every SATA cable before installing Windows" isolation protocol. That is real systems-administration knowledge and it will prevent a rebuild.

What is missing is not ADR tooling — see [3. Corrections Accepted](#3-corrections-accepted) — but the **policy layer that the hybrid decision now demands**. Once frontier SaaS models are formally in scope, the gateway, the tokenizer and the mTLS mesh stop being ceremony and become the enforcement point for a rule that has not yet been written down.

| Dimension                    | Assessment                                                             |
| :--------------------------- | :--------------------------------------------------------------------- |
| Hardware topology & storage  | **Strong** — keep, correct two figures                                 |
| Host OS, dual-boot, fstab    | **Strong** — one filesystem decision to narrow                         |
| Software stack selection     | **Sound** — verify model line-up availability                          |
| Security & Zero Trust design | **Well-conceived, unevenly implemented**                               |
| Shipped scripts & unit files | **Not runnable as printed** — see [5. Defects in Shipped Artefacts](#5-defects-in-shipped-artefacts) |
| Strategic framing            | **Was the weakest layer; now corrected to hybrid**                     |
| Evidence & provenance        | **Weakest remaining layer**                                            |

---

## 2. The Reframe That Matters

The corpus was originally written as a **SaaS decoupling** programme — Phase 3 of [Local AI Architecture Blueprint](../Handbook/local-ai-architecture-blueprint.md) proposes DeepSeek-R1-Distill-32B at Q4, locked to 8k context, as the "Claude Pro and Gemini Pro replacement."

That claim does not survive contact with the requirement stated in [Platform Specification](../Specification/Platform%20Specification.md): output of _high intellectual value, for Senior IT Architects, where verification matters_. A 32B model at Q4 with an 8k window is excellent at bulk, private and repetitive work. It is not a frontier reasoning substitute, and designing as though it were guarantees disappointment about six months in.

The owner has since settled this: **the target is hybrid, not decoupled.** That single change cascades further than it first appears.

> [!IMPORTANT]
> **The hybrid decision rescues Chapter 8**
> In a purely local stack, mTLS between loopback services and Presidio redacting before a write to your _own_ vector database are largely ceremonial — you are encrypting against yourself. The moment a legitimate egress path to frontier models exists, both acquire a real job. The gateway becomes the **policy enforcement point and the audit boundary**: where classification is enforced, where tokenization happens _before egress_ rather than before a local write, and where a record exists of what actually left the building.

### 2.1 Revised target shape

```mermaid
---
config:
  theme: 'neo'
---
flowchart TB
%% ==== WORK SURFACES ====
subgraph SURF["Work Surfaces"]
direction LR
IDE["Continue.dev<br/>VS Code"]
RAG["AnythingLLM<br/>workspace RAG"]
AGT["OpenClaw<br/>autonomous agents"]
VAULT["Obsidian Vault<br/>system of record"]
end

%% ==== POLICY PLANE ====
subgraph POL["Policy Plane — the only egress path"]
direction TB
GW["AI Gateway<br/>Bifrost / LiteLLM"]
CLS["Classification &amp; Egress Policy<br/>MISSING ARTEFACT"]
TOK["Presidio / FAST tokenization<br/>applied before egress"]
AUD["Audit log<br/>what left, when, to whom"]
end

%% ==== EXECUTION ====
subgraph LOC["Local Execution — sovereign by default"]
direction LR
OLL["Ollama<br/>ROCm 7.2.x"]
LMS["LM Studio"]
CMF["ComfyUI<br/>Flux.1-dev"]
end

subgraph EXT["Frontier SaaS — by exception, by policy"]
direction LR
CLD["Claude"]
GEM["Gemini"]
CPT["Copilot"]
end

SURF --> GW
GW --> CLS
CLS --> TOK
TOK --> AUD
GW --> LOC
AUD --> EXT
LOC --> VAULT

%% ==== EGRESS CONTROL ====
NET["nftables / netns<br/>egress-deny for all but GW"]
NET -.enforces.-> LOC
NET -.enforces.-> POL
```

**The missing artefact is the data classification and egress policy** — which categories of data may reach which model tier, and what transformation is mandatory on the way out. It is one document. It turns "some things are local, some are not" into an architecture, and it is the piece that could be defended to a client.

---

## 3. Corrections Accepted

Three findings from the first pass were wrong or misdirected. They are recorded here because the corrected reasoning is more useful than the original.

> [!NOTE]
> **Code-first architecture tooling describes the **output**, not the workstation**
> Structurizr Lite, Kroki, D2, Niolesk and `adr-tools` exist to produce the architecture work products this workstation is _for_ — not to document the workstation's own design. The original criticism ("you have adr-tools and zero ADRs") aimed at the wrong target.
>
> **What this changes:** the workstation should be judged on whether it can _render a C4 model and a BPMN diagram fully offline, verify a claim against a source, and produce a client deliverable without content leaving the house_ — not on tokens per second. Under those fitness functions, ComfyUI and Graphify stop looking like nice-to-haves.

> [!NOTE]
> **The shared NTFS partition is a requirement, not an oversight**
> The design intent is a single live workspace visible from both Windows and Linux with no sync software and no duplicate-conflict class of failure. That is a legitimate constraint and the fix must preserve it — see [4.2 Narrow what lives on NTFS](#42-narrow-what-lives-on-ntfs).

> [!NOTE]
> **Backups run to a separate server**
> The original "there is no backup" finding was an assumption filling a documentation gap. It is withdrawn. The gap is real, though: the backup target is not named anywhere in [06_Harness_State_Preservation](../Handbook/06_Harness_State_Preservation_and_Backups.md), which is how the assumption arose.

---

## 4. Findings That Change the Design

### 4.1 The policy layer is unwritten — and now load-bearing

Covered in [2. The Reframe That Matters](#2-the-reframe-that-matters). Highest-value next action in the corpus.

A second-order consequence: with SaaS egress in scope, the correct network posture becomes **egress-deny by default for everything except the gateway**. The AppArmor profile in [08_Cryptographic_Data_Sovereignty_and_Zero_Trust](../Handbook/08_Cryptographic_Sovereignty_Zero_Trust_and_Biometrics.md) cannot express this — `network tcp,` permits arbitrary outbound. Egress control belongs in `nftables` with cgroup matching, or a dedicated network namespace, not in the MAC profile.

### 4.2 Narrow what lives on NTFS

The requirement stands; the blast radius should not. Today `/srv/projects` carries the vault, git repositories, _and_ the Ollama model store on a single `ntfs3` mount.

| Content                                                     | Verdict                                | Rationale                                                                                                                                      |
| :---------------------------------------------------------- | :------------------------------------- | :--------------------------------------------------------------------------------------------------------------------------------------------- |
| Obsidian vault (markdown + attachments)                     | **Keep on NTFS**                       | No POSIX semantics required; Obsidian is genuinely cross-platform                                                                              |
| Git working trees, venvs, `node_modules`, DevPod workspaces | **Move to ext4**                       | No symlinks or hardlinks on `ntfs3`; filemode churn; case-collision risk                                                                       |
| Ollama model store (`OLLAMA_MODELS`)                        | **Move to ext4**                       | Windows is the gaming/office boot per [Platform Specification](../Specification/Platform%20Specification.md) and never needs the weights; also removes the mmap and AppArmor interactions |
| Encryption at rest for the shared volume                    | **VeraCrypt or Cryptomator container** | Both are cross-platform; satisfies Chapter 8 _and_ the both-boots requirement, which native LUKS cannot                                        |

> [!CAUTION]
> **`fmask=0113` does not do what the handbook says**
> [02_Host_OS_Setup_and_fstab](../Handbook/02_Host_OS_Setup_fstab_and_Boot_Customization.md) states this "clears the execution bit for non-executables while keeping scripts runnable." For `ntfs3`, file permissions are `0777 & ~fmask` — so `0113` yields `0664`. **Nothing on that mount is executable.** If scripts must run from the shared volume use `fmask=0022` (→ `0755`); otherwise keep `0113` and state plainly that the mount is non-executable by design, which is arguably the safer posture.

### 4.3 The gateway boundary is currently bypassable

[08_Cryptographic_Data_Sovereignty_and_Zero_Trust](../Handbook/08_Cryptographic_Sovereignty_Zero_Trust_and_Biometrics.md) terminates mTLS at Caddy and reverse-proxies to `localhost:11434`. But Ollama still listens unauthenticated on loopback, and OpenClaw runs as a local user on the same host — so the component most in need of constraint can simply address the backend directly and bypass the entire policy plane.

**Fix:** bind inference backends to a network namespace or a unix socket reachable only by the proxy, and treat loopback as untrusted. Until then, the mTLS mesh documents an intention rather than enforcing one.

---

## 5. Defects in Shipped Artefacts

These are copy-paste blockers, not style notes. Everything below will fail on first execution.

| #   | Artefact                                             | Defect                                                                                                                                       | Fix                                                                                                                     |
| :-- | :--------------------------------------------------- | :------------------------------------------------------------------------------------------------------------------------------------------- | :---------------------------------------------------------------------------------------------------------------------- |
| D1  | `openclaw.service` ([04_Sovereign_Software_Stack](../Handbook/04_Sovereign_Software_Stack_and_Cross_OS_AI.md)) | `GITHUB_TOKEN=...` in a unit file at `/etc/systemd/system` (mode 0644, world-readable) — in the chapter about cryptographic sovereignty      | `LoadCredentialEncrypted=`, or `EnvironmentFile=` at mode 0600                                                          |
| D2  | `ollama.service`                                     | `User=root` inside a Zero Trust design                                                                                                       | Dedicated system user + `ProtectSystem=strict` + `ProtectHome=yes` + explicit `ReadWritePaths=`                         |
| D3  | `ollama.service`                                     | `ProtectSystem=full` protects `/usr`, `/boot`, `/etc` — not `/srv` or `/home`, which is where the data actually is                           | `ProtectSystem=strict` with allow-listed writes                                                                         |
| D4  | AppArmor profile                                     | Grants `mr` on the binary but **no `ix`/`px` exec rule** — the `ollama runner` subprocess will be denied                                     | Add an explicit child-profile or `ix` transition rule                                                                   |
| D5  | AppArmor profile                                     | `network tcp,` permits arbitrary outbound from the model runner                                                                              | Move egress control to `nftables`; see [4.1 The policy layer is unwritten — and now load-bearing](#41-the-policy-layer-is-unwritten--and-now-load-bearing)                    |
| D6  | `ai-state-backup`, `ai-obsidian-sync`                | Variables written as `\${VAR}` — in bash `\$` is a **literal** `$`, so `mkdir -p "\${BACKUP_DIR}"` creates a directory named `${BACKUP_DIR}` | Strip the backslashes; likely Jinja/Ansible escaping that leaked into the prose                                         |
| D7  | `stress_test_gpu.py`                                 | `del stress_tensor, A, B, torch.cuda.empty_cache()` is a **SyntaxError** — a call is not a deletable target                                  | Split into `del` and a separate `empty_cache()` call                                                                    |
| D8  | `stress_test_gpu.py`                                 | `CUDA_VISIBLE_DEVICES` set _after_ `import torch` has no effect; wrong variable for ROCm                                                     | Set `HIP_VISIBLE_DEVICES` before the import                                                                             |
| D9  | `stress_test_gpu.py`                                 | Prints "200 matrix multiplication loops" while `loops = 100`                                                                                 | Cosmetic, but it is a benchmark — the number is the output                                                              |
| D10 | `ai-power-control`                                   | `rocm-smi --setpoweroverdrive 290000000` — recent `rocm-smi` takes **watts**; microwatts is the sysfs `power1_cap` interface                 | Verify against the installed ROCm version before trusting the quiet profile                                             |
| D11 | Ansible playbook                                     | Rootless Podman `graphroot` under root-owned `/var/lib/containers` (the _rootful_ default) at `0775 root:root`                               | Point rootless storage at a user-owned path; verify `subuid`/`subgid` mapping                                           |
| D12 | `ai-state-backup`                                    | Backs up `anythingllm.db` only                                                                                                               | State a deliberate scope: LanceDB is regenerable and models are re-downloadable — say so rather than leaving it implied |

---

## 6. Claims to Verify Before They Harden Into Constraints

| Claim                                                        | Location                                             | Assessment                                                                                                                                                                                                              |
| :----------------------------------------------------------- | :--------------------------------------------------- | :---------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------- |
| "Populating `PCIEX16_2` degrades prompt prefill by 15–20%"   | [01_Physical_Motherboard_Topology](../Handbook/01_Hardware_Topology_and_PCIe_Optimization.md)                 | **Not supported.** Once weights are VRAM-resident the PCIe bus is near-idle during both prefill and decode; it governs model _load_ time. Keep the slot empty — it is free — but fix the reasoning                      |
| "Vec2Text: 92% of text records can be reconstructed exactly" | [08_Cryptographic_Data_Sovereignty_and_Zero_Trust](../Handbook/08_Cryptographic_Sovereignty_Zero_Trust_and_Biometrics.md) | **Overstated.** The Cornell result applies to ~32-token inputs against specific embedders, not text records generally. The design conclusion (treat vectors as plaintext) still holds                                   |
| "Bifrost 11µs vs LiteLLM 257.7ms p99"                        | [08_Cryptographic_Data_Sovereignty_and_Zero_Trust](../Handbook/08_Cryptographic_Sovereignty_Zero_Trust_and_Biometrics.md) | **Vendor self-benchmark.** Label it as such                                                                                                                                                                             |
| "Lock 32B models to 8,192 tokens"                            | [04_Sovereign_Software_Stack](../Handbook/04_Sovereign_Software_Stack_and_Cross_OS_AI.md)                      | **Too pessimistic** — the VRAM arithmetic is correct but ignores KV-cache quantization. At `q8_0` the 8.59 GB cache roughly halves; 32k context likely fits. Material, because 8k is painful for architecture documents |
| Gemma 4 26B Sparse MoE, Gemma 4 31B Dense, Qwen3-Coder-30B   | Multiple                                             | **Confirm availability and `gfx1100` support** before the model line-up becomes a design constraint                                                                                                                     |

---

## 7. The RAM Question

The upgrade path was weighed against Strategic Briefing - AI Agent Infrastructure and the Global Memory Supply Crisis (2026).

> [!WARNING]
> **The briefing has a blind spot that matters here**
> Every price point in it is **DDR5** — 32GB DDR5-6000, 128GB DDR5 kits, DDR5 surge percentages. For an X470/AM4 owner, DDR4 is the only number that matters, and it does not appear. Its figures are also drifting: it quotes 128GB kits "as high as $3,399" where the Tom's Hardware live tracker showed **$2,339** on 27 August 2026. Directionally right, specifically stale. Worth a refresh pass given that verification is a stated requirement of this vault.

### 7.1 Market position, 27 August 2026

| Capacity | DDR4     | DDR5   |
| :------- | :------- | :----- |
| 32 GB    | **$179** | $350   |
| 64 GB    | **$399** | $869   |
| 128 GB   | —        | $2,339 |

DDR4 is running roughly **2.2× cheaper per GB than DDR5**. That inverts the usual "wait for the platform swap" logic.

### 7.2 Options

| Option                                 | Cost                                       | What it actually buys                                                                                                | Verdict                              |
| :------------------------------------- | :----------------------------------------- | :------------------------------------------------------------------------------------------------------------------- | :----------------------------------- |
| **A — 64GB DDR4 on the current board** | ~$399                                      | Doubles the constrained resource; no platform risk                                                                   | **Recommended**                      |
| **B — X570**                           | ~$150–250 used + rebuild                   | PCIe 4.0, more chipset lanes, frees the "keep `PCIEX16_2` empty" constraint. **Zero** effect on RAM ceiling or cost  | Separate decision; not a memory play |
| **C — X870 / AM5**                     | ~$1,500–1,800 for 64GB; ~2× that for 128GB | Higher ceiling, DDR5 bandwidth, upgrade path — but buys DDR5 at peak, on the axis a GPU-resident design does not use | **Defer**                            |

### 7.3 Why the window is closing

This is not the ordinary "prices are high, wait for the dip." DDR4 is being **wound down**, not merely squeezed: Micron has discontinued DDR4, Samsung is executing a planned end-of-life, and industry reporting already notes certain DDR4 SKUs costing more _per gigabit_ than newer DDR5 because production is falling while legacy demand persists. TrendForce had DDR4 leading the legacy rally at up to +50% in Q1 2026; shortages are now forecast through at least Q4 2027.

For DDR4 specifically, there may be no dip — the supply window closes rather than reopens.

> [!TIP]
> **Buy it as a matched 2×32GB kit, not two more 16GB sticks**
> Four DIMMs on Zen 3 typically derate to 2666–2933 and mixing kits is a stability lottery. A matched dual-rank 2×32 runs at 3200 and leaves two slots free if 128GB ever becomes worthwhile while DDR4 still exists. The displaced 2×16GB has real resale value in this market.

### 7.4 The honest counterweight

**Inference is not what pressures the 32GB.** GGUF weights are mmapped into reclaimable page cache, so a resident model does not pin host RAM. The pressure comes from bulk corpus processing — which is the stated primary purpose in [Platform Specification](../Specification/Platform%20Specification.md) — plus the JVM containers (Kroki, Structurizr) and ComfyUI.

There is also a €0 mitigation: stream and batch the corpus work instead of loading it. So 64GB is **not forced**. It is $399 of option value in a market moving one direction, on the workload the machine was built for. At that price it is a good trade; it is not an emergency.

> [!NOTE]
> **Second-order supply finding**
> Micron exiting the Crucial consumer brand puts the two **Crucial BX500** SSDs in the to-be specification on a discontinued line. They are load-bearing (Podman sandbox and swap). Buy the spare now rather than in 2027.

---

## 8. Corpus Hygiene

- **Two documents specify conflicting builds.** [Local AI Architecture Blueprint](../Handbook/local-ai-architecture-blueprint.md) Phase 1–2 places the 970 EVO Plus 1TB in `M.2_1` hosting the OS and installs **Ubuntu 24.04**; [02_Host_OS_Setup_and_fstab](../Handbook/02_Host_OS_Setup_fstab_and_Boot_Customization.md) places the WD_BLACK SN7100 there with Windows and installs **Kubuntu 26.04**. Someone following the wrong file builds the wrong machine. Nominate one as normative and mark the other superseded.
- **Version numbers in filenames.** `-v6` / `-v7` / `-v8` / `-v3` with navigation links hardcoding them across nine files means a single version bump breaks every backlink in the set. The frontmatter already says "v2" while the body says "Version 4.0" — three version schemes in one file. Move versioning into frontmatter and let git carry history. (This has already produced one broken link: [AI Workflow Operating Model](../Specification/AI%20Workflow%20Operating%20Model.md) points at an unversioned `00_Sovereign_AI_Workstation_Handbook_Overview`.)
- **Provenance.** The handbook is bylined _"Gemini Notebook & Sovereign Systems Engineering Group"_ and carries several hundred `[cite: NN]` markers that resolve to nothing in the vault. In a corpus whose stated purpose is high-verification work for architects, unresolvable citations attributed to a fictional authority are worse than no citations. Either resolve the markers against [Local AI Workstation Sources](../Specification/Local%20AI%20Workstation%20Sources.md) or strip them.
- **Source stubs.** [Local AI Workstation Sources](../Specification/Local%20AI%20Workstation%20Sources.md) entries are Google _search_ URLs rather than resolved links, and the descriptions are template boilerplate rather than per-source summaries. This is what allowed the DDR5-only blind spot in §7 to go unnoticed.

---

## 9. Recommended Sequence

1. **Write the data classification and egress policy.** One document. Unlocks the meaning of the entire security plane. → see [2. The Reframe That Matters](#2-the-reframe-that-matters)
2. **Fix D1 and D2** (plaintext PAT, root-run Ollama). Cheap, and they contradict the corpus's own thesis.
3. **Resolve the Blueprint ↔ Handbook build conflict.** Nominate a normative source before anything is physically built.
4. **Repair the shipped scripts** (D6–D10) or mark them explicitly as untested illustrations.
5. **Narrow the NTFS footprint** and choose the cross-platform encryption container.
6. **Buy 64GB DDR4** while the window is open — and the BX500 spare with it.
7. **Re-baseline the memory briefing** with DDR4 figures and resolved sources.
8. **Close the loopback bypass** so the gateway becomes a real boundary rather than a documented intention.

---

## Open Points

- [ ] **Is the separate backup server offline or immutable in any sense?** A permanently mounted network target is reachable by whatever reaches the workstation. Name the target in [06_Harness_State_Preservation](../Handbook/06_Harness_State_Preservation_and_Backups.md) either way.
- [ ] **Has a restore actually been tested**, end to end, from that server?
- [ ] **Confirm the model line-up exists and runs on `gfx1100`** — see [6. Claims to Verify Before They Harden Into Constraints](#6-claims-to-verify-before-they-harden-into-constraints).
- [ ] **Decide whether X570 is worth pursuing on its own merits** (lane topology, Gen4 NVMe), decoupled from the memory question.
- [ ] **Decide the normative build document** between [Local AI Architecture Blueprint](../Handbook/local-ai-architecture-blueprint.md) and the handbook.
- [ ] **Measure rather than assume the KV-cache quantization gain** — if 32k fits on a 32B model at `q8_0`, several downstream constraints in [04_Sovereign_Software_Stack](../Handbook/04_Sovereign_Software_Stack_and_Cross_OS_AI.md) relax.
- [ ] **No UPS appears anywhere in the specification**, despite a 1200W PSU and resilience claims. Deliberate omission or gap?

---

## Provenance

Review conducted 30 August 2026 against the corpus as it then stood: [00_Sovereign_AI_Workstation_Handbook_Overview](../Handbook/00_Overview_and_Architecture.md) and chapters 1–8, [Local AI Architecture Blueprint](../Handbook/local-ai-architecture-blueprint.md), [Sovereign Local AI Workstation Software Architecture](../Specification/Sovereign%20Local%20AI%20Workstation%20Software%20Architecture.md), [Platform Specification](../Specification/Platform%20Specification.md), Strategic Briefing - AI Agent Infrastructure and the Global Memory Supply Crisis (2026), and the `Automation/` playbook and scripts.

Market figures in [7. The RAM Question](#7-the-ram-question) are external to the vault and dated **27–30 August 2026**; they will go stale quickly and should be re-checked before any purchase:

- Tom's Hardware — RAM price tracker: `https://www.tomshardware.com/pc-components/ram/ram-price-index-2026-lowest-price-on-ddr5-and-ddr4-memory-of-all-capacities`
- Microchip USA — Samsung / SK Hynix DDR4 lifecycles: `https://www.microchipusa.com/industry-news/samsung-and-sk-hynix-extend-ddr4-lifecycles`
- TrendForce — DDR4 leads legacy memory rally: `https://www.trendforce.com/news/2026/01/19/news-ddr4-reportedly-leads-legacy-memory-rally-with-q1-prices-up-to-50-ddr3-in-tight-supply/`
- Wccftech — shortages through Q4 2027: `https://wccftech.com/memory-ddr5-ddr4-shortages-last-till-q4-2027-higher-prices-throughout-2026/`

Sections [3. Corrections Accepted](#3-corrections-accepted) and [2. The Reframe That Matters](#2-the-reframe-that-matters) incorporate owner feedback given during the review; they are decisions, not findings.

**Related:** [AI Workflow Operating Model](../Specification/AI%20Workflow%20Operating%20Model.md) ∙ [00_Sovereign_AI_Workstation_Handbook_Overview](../Handbook/00_Overview_and_Architecture.md) ∙ [Local AI Architecture Blueprint](../Handbook/local-ai-architecture-blueprint.md) ∙ [Platform Specification](../Specification/Platform%20Specification.md) ∙ [Sovereign Local AI Workstation Software Architecture](../Specification/Sovereign%20Local%20AI%20Workstation%20Software%20Architecture.md)
