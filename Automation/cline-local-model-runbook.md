---
type: runbook
scope: Operations
subject: "Cline on local models (Ollama / LM Studio)"
artifact: cline-local-model-runbook
status: untested
owner: Valdemar Lemche
concepts: [local-ai, agentic-coding, inference, vram-budget, egress]
tags: [runbook, automation, local-ai, cline, ollama, lm-studio]
knowledge_tier: OPERATIONAL
source_type: synthesis
sources:
  - "Operator Reference"
  - "src/ansible/roles/ollama/defaults/main.yml"
  - "src/ollama-modelfiles/README.md"
  - "src/compose/sovereign-stack.yml"
  - "[Models](../src/ansible/roles/biopass/tasks/models.yml) (Scaffolding — research, not specification)"
date: 2026-10-02
title: Cline on local models — Ollama and LM Studio
---

# Cline on local models — Ollama and LM Studio

**Status: UNTESTED.** No step below has been executed on `quantum`. I had no shell
on the host when this was written — only the vault mount — so every state claim
here is from `src/`, not from live output. Run §1 first and correct this file.

## 0. What `Scaffolding/Models.md` gets wrong for this task

`Models.md` sits at tier 6 of the source-of-truth order: research, not
specification. Three of its conclusions do not survive contact with `src/`:

| `Models.md` says | The constraint | Consequence |
| :--- | :--- | :--- |
| Qwen 2.5 Coder 32B Q4_K_M is "the primary workhorse", ~20 GB, fits in 24 GB | Usable VRAM is **~20.6 GiB**, not 24 — three HDR heads hold ~3.4 GiB at idle (Operator Reference §1). The 32B Q4_K_M is ~19.8 GiB of weights | Leaves under 1 GiB for KV and compute buffers. Cline cannot run in that. **The 32B coder is not a Cline model on this host**, and no such GGUF is in the serving set anyway |
| DeepSeek-R1 distills for architecture work | True for chat. Cline drives a tool loop and needs clean, stop-token-terminated, instruction-following output | R1 distills emit `<think>` traces and are documented as weak at tool/agentic protocols. `r1-qwen-32b-q4km-8k` is additionally baked at **8k context**, below Cline's own system-prompt overhead | 
| Pair the engine with **Continue.dev** | Continue does inline completion *and* chat. Cline is an agent only — it has no autocomplete provider | You do **not** need a second small completion model for Cline. `OLLAMA_MAX_LOADED_MODELS=1` is therefore not a problem here, where it would be for Continue |

The serving set that actually exists is the five derived models in
`src/ansible/roles/ollama/defaults/main.yml`. Against that set, for Cline:

| Model | Baked ctx | Est. resident | Verdict for Cline |
| :--- | ---: | ---: | :--- |
| `qwen25-14b-q4km-64k` | 64k | ~14.8 GiB (q8_0 KV) | **Primary.** The only member with enough context headroom for Cline's prompt plus real files |
| `qwen25-coder-7b-q4km-32k` | 32k | ~5.5 GiB | **Fallback.** Fast, fits trivially; weaker at multi-step tool discipline. Use for single-file edits |
| `llama31-8b-q4km-32k` | 32k | ~6 GiB | Usable, no coding advantage over the 7B coder |
| `r1-qwen-14b-q4km-32k` | 32k | ~10 GiB | No. Reasoning traces fight the tool loop |
| `r1-qwen-32b-q4km-8k` | 8k | ~20.5 GiB | No. Context too small, VRAM too tight |

Resident figures are **calculated, not measured** — they come from the Modelfile
headers and agree with my own KV arithmetic to within ~1 GiB. §5 replaces them
with measurements.

Cline's system prompt plus tool schemas is large — on the order of 10–17k tokens
before a single file is read, and more with MCP servers attached. Treat 32k as
the floor and 64k as workable. This figure is an estimate; §5 measures it.

## 1. Pre-checks (read-only, no sudo)

```bash
cat /opt/rocm/.info/version; rocminfo | grep -m1 -o 'gfx[0-9]*'   # expect gfx1100
rocm-smi --showmemuse                                             # idle VRAM floor
ollama --version; curl -s 127.0.0.1:11434/api/version             # expect 0.34.0
systemctl show ollama -p Environment                              # KV type, model store
ollama list                                                       # are the five imported?
ss -tlnp 'sport = :11434' ; ss -tlnp 'sport = :1234'              # must be loopback
ls /srv/projects/models/lmstudio-community/                       # GGUFs present?
code --version && code --list-extensions | grep -i cline          # is Cline installed?
```

Decision points from the output:

- `Environment=` empty, or no `OLLAMA_KV_CACHE_TYPE` → the server is running `f16`
  KV. **Do not import or run `r1-qwen-32b-q4km-8k`.** The 14B at 64k also will not
  fit at `f16` (~13 GiB of KV alone). Apply `src/ollama-service/10-sovereign.conf`
  first — that is a boundary-service restart and needs a go-ahead.
- `ollama list` empty → §2 step 1 applies; expect ~59.8 GiB of blob-store copies if
  you import all five, and check free space on the model volume before you do.
- No `code` binary → install VS Code (or VSCodium) before §4. Cline is also
  published for JetBrains; the settings in §4 map one-to-one.

## 2. Path A — Ollama

**Intent:** serve one derived model on loopback with context baked, and point
Cline at it.
**Blast radius:** the Ollama blob store (disk) and whichever model is resident.
No boundary service changes if the drop-in is already applied.

1. Import, if `ollama list` is short. One import serves both Linux and Windows
   Ollama, since the store is shared:

   ```bash
   cd "/srv/projects/second-brain/Sovereign AI Workstation/src/ollama-modelfiles"
   ollama create qwen25-14b-q4km-64k -f qwen25-14b-q4km-64k.Modelfile
   ollama create qwen25-coder-7b-q4km-32k -f qwen25-coder-7b-q4km-32k.Modelfile
   ```

   `/srv/projects` lost `noexec` (defect H1), so invoke scripts as `bash script.sh`
   regardless; nothing here executes from the vault.

2. Confirm the import is whole and fully on the GPU:

   ```bash
   ollama show qwen25-14b-q4km-64k        # template present? num_ctx 65536?
   ollama run qwen25-14b-q4km-64k "ok" --verbose
   ollama ps                               # PROCESSOR must read 100% GPU
   ```

   `ollama ps` showing any CPU split means the model spilled — stop and re-budget
   rather than letting Cline run on a 3 tok/s path.

3. Nothing to open in Caddy. Cline talks to `127.0.0.1:11434` directly. That is the
   documented local path (Implementation Decision D7): local traffic is not
   tokenized, and `llm-hasher` is not involved. It is also the known loopback
   bypass of the mTLS boundary (Operator Reference §4.3) — Cline inherits that gap,
   it does not create it.

## 3. Path B — LM Studio (preferred while tuning)

LM Studio sets context at load time, so you can find Cline's real context floor
without rebuilding a Modelfile each attempt. Use it to tune; move the settled
numbers into a Modelfile for Ollama if you want it running headless.

1. Point LM Studio's models directory at `/srv/projects/models` — the
   `lmstudio-community/` layout is already what it expects.
2. Load `Qwen2.5-14B-Instruct-1M-Q4_K_M`. In the loader, set:
   - **Context length:** 65536 (start here; 32768 if VRAM is tight)
   - **GPU offload:** all layers
   - **KV cache quantization:** Q8_0 for both K and V
   - **Flash attention:** on — without it KV quantization is inert
3. Start the local server, **bound to `127.0.0.1:1234`**. LM Studio will offer
   `0.0.0.0`; that violates Invariant 3 (loopback only) and puts an untokenized
   model on two subnets, since the host is dual-homed.
4. `curl -s 127.0.0.1:1234/v1/models` must list the loaded model. The string it
   returns is what Cline needs in §4 — LM Studio's model IDs are not the filenames.

Watch `rocm-smi --showmemuse` while the model loads. LM Studio will silently
offload to CPU rather than refuse, which looks like success and runs at 2–5 tok/s.

## 4. Cline configuration

In VS Code: Cline → settings (gear) → API Provider.

**For Ollama:**

| Field | Value |
| :--- | :--- |
| API Provider | Ollama |
| Base URL | `http://127.0.0.1:11434` |
| Model ID | `qwen25-14b-q4km-64k` |
| Context window | `65536` (set it explicitly; do not let Cline guess) |

**For LM Studio:**

| Field | Value |
| :--- | :--- |
| API Provider | LM Studio |
| Base URL | `http://127.0.0.1:1234` |
| Model ID | exactly the id from `/v1/models` |
| Context window | whatever you loaded |

Then, regardless of provider:

- **Auto-approve: off** for file writes and commands, at least until you have
  watched a few task loops. A 14B model loses the plot more often than a frontier
  one, and Cline's edits are applied, not proposed.
- **Plan/Act:** keep Plan mode on for anything touching `src/`. Review the plan
  before acting.
- **Workspace:** open the specific subtree, not the whole vault. Cline reads
  aggressively and the vault is 20 % of a 931 GiB volume.
- **`.clineignore`:** exclude `.obsidian/`, `.git/`, `.trash/`, `Scaffolding/`.
  `Scaffolding/` is research with `[cite: NN]` markers — feeding it to a coding
  agent imports unverified claims as if they were specification.
- **Checkpoints:** Cline's checkpointing uses its own shadow git. `/srv/projects`
  is ntfs3; verify checkpoints actually restore before relying on them, and in the
  meantime copy what you touch into `/var/backups/pre-<change>-<date>/` (D12).

### Cloud escalation, if you want it in the same editor

Cline must **never** hold an Anthropic key directly. That is Invariant 1. The
compliant route is Cline → the gateway, using the OpenAI-compatible provider:

| Field | Value |
| :--- | :--- |
| API Provider | OpenAI Compatible |
| Base URL | `http://127.0.0.1:8080/v1` |
| Model ID | a name matching `CLOUD_MODEL_PREFIXES` — i.e. `claude-…` |
| API Key | any non-empty placeholder; the gateway holds the real credential |

This keeps `TOKENIZATION_MODE=enforce` in the path: system prompt, every message,
tool-call arguments and tool results are all tokenized before egress. Two honest
caveats:

1. It reaches the gateway on loopback, **not through Caddy**, because Cline cannot
   present a step-ca client certificate. The tokenization boundary is intact; the
   mTLS front door is skipped. If you want mTLS enforced for Cline too, that needs
   a local cert-terminating proxy — propose it as a change, do not fake it.
2. Surrogates come back to Cline **detokenized**, so what Cline writes to disk is
   real text. An expired mapping (`MAPPING_TTL`, 24 h) writes the surrogate
   instead — Risk Register §9. Long-running Cline tasks are exactly the shape that
   trips it.

Never name a local model `claude-*`. The gateway routes on that prefix: a local
model in that namespace would be tokenized and sent to Anthropic. Model naming is
a security control.

## 5. Verification

```bash
rocm-smi --showmemuse --showpower --showtemp     # before, during, after a task
ollama ps                                        # 100% GPU, no CPU split
journalctl -u ollama -f | grep -iE 'flash|kv|cache|offload'
```

Record for the benchmark log, per `run-workstation-benchmark.sh` conventions:
model, quantization, context, KV-cache type, flash attention on/off, power
profile, ROCm version, Ollama version, prompt-eval and eval rates, peak VRAM.

Then measure the two numbers this runbook estimates:

1. Cline's actual system-prompt token count — the first request's `prompt_eval_count`
   on a trivial task with no files open.
2. Peak resident VRAM for `qwen25-14b-q4km-64k` under a real Cline task, against
   the ~14.8 GiB claim.

Correct §0 with both.

## 6. Rollback

- Ollama: `ollama rm <name>` reclaims the blob copy. No service change to undo.
- LM Studio: eject the model, stop the server.
- Cline: switch the provider back, or disable the extension. Nothing persists
  outside the extension's own settings and its shadow-git checkpoints.
- No sudo, no boundary-service restart, and no fstab or unit change is required by
  anything above — except applying `10-sovereign.conf` in §1, which is a separate,
  go-ahead-gated change.

## 7. Documentation drift this creates

- `Scaffolding/Models.md` still names the 32B coder and Continue.dev. It is
  research and stays as written, but anything that cites it as specification —
  `Handbook/00_Overview_and_Architecture.md` line 32 lists
  `Qwen3-Coder-30B` and `Qwen2.5-Coder-1.5B`, neither of which is in the serving
  set — is wrong and should be reconciled against
  `src/ansible/roles/ollama/defaults/main.yml`.
- There is no agentic-coding entry in the handbook at all. If Cline becomes part
  of the daily workflow it belongs in the operating-model chapter, and its egress
  behaviour belongs in the missing §4.1 data-classification and egress policy.
