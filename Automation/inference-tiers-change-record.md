---
type: runbook
scope: Operations
subject: "Change record — inference tiers: keep-alive fix, CPU Ollama, speech no-GPU check, page-cache warm set, MoE experts in RAM"
artifact: inference-tiers-change-record
status: ready
owner: Valdemar Lemche
concepts: [ollama, llama-cpp, moe, vram, page-cache, apparmor, systemd]
tags: [runbook, change-record, automation, inference, ollama]
knowledge_tier: OPERATIONAL
source_type: synthesis
sources:
  - "Live host 2026-10-16: free -g, nproc, ollama --version, rocm-smi, findmnt, dpkg -l, /proc/<runner>/environ (filtered), ollama-preload journal, load_duration cold/warm"
  - "Review/benchmarks/2026-10-16-0922-moe-offload-gemma4-26b.md"
  - "Operator Reference §3, §6, §8 · [Risk Register](../Architecture/Risk%20Register.md) §29–31 · Handbook Ch 4 §7"
date: 2026-10-16
title: Inference tiers change record
---

# Change: inference tiers (GPU, CPU, RAM)

- **Intent:** the GPU holds the chat model alone and keeps it; small models run on the CPU; RAM speeds up model switches and carries MoE experts so a second chat model can stay resident. **Done** means `make inference apps speech` and `make llama-moe` all pass their verify steps, and `ollama ps` shows `qwen3.8:27b` at `100% GPU`, `Forever`, with llama-moe running beside it.
- **Class:** **Guarded.** New AppArmor profiles, new systemd units, an Ollama restart, and pod restarts for three apps. No boundary service, fstab, key material or data deletion.
- **Status: Phases 0b, 1, 2 (live checks) and 3 applied and verified on quantum, 16 Oct 10:11; Phase 5 applied and verified 13:21 after T9 (text-only default model). The `rocm-smi` profile is still not applied (scoped `--tags rocm-apparmor` run pending).** Before that, static checks only, in the Cowork VM with ansible-core 2.17.14: `--syntax-check` passes for `inference.yml`, `llama-moe.yml`, `speech.yml`, `apps.yml`, `rocm.yml`, `site.yml`; every new or changed template renders against `host_vars`; the three AppArmor profiles parse (`apparmor_parser` 3.0.4, abi 4.0 substituted by 3.0); `ansible-lint` is clean on the two new roles; `ollama-warm`'s manifest resolver ran against a fabricated store.

## Measured before the change (2026-10-16, live)

| Item | Value |
| :--- | :--- |
| RAM | 125 GiB total, 105 GiB available, 111 GiB swap (the Operator Reference's 32 GiB is stale) |
| CPU | 12 cores / 24 threads |
| Ollama | 0.34.0; runner `/usr/local/lib/ollama/llama-server`, ROCm **7.2.1 bundled** (`libamdhip64.so.7.2.70201`); host ROCm **10.0.0~pre4** |
| Chat model resident | `qwen3.8:27b` 32k: 18.74 GiB VRAM (KFD sysfs), ~5.3 GiB free |
| Load time | cold 11.79 s (caches dropped), warm 4.11 s (median of 3) |
| Preload | logged `keep_alive=-1` at boot, yet `ollama ps` was empty later |
| MoE offload | gemma4:26b, all experts in RAM: 3.49 GiB VRAM, 22.1 tok/s decode |

## Decisions (2026-10-16)

| # | Decision | Consequence |
| :- | :--- | :--- |
| T1 | `OLLAMA_KEEP_ALIVE=-1` server-wide, managed by the role | Ollama resets a model's expiry on every request without `keep_alive`; the preload's `-1` did not survive the first app call. Every model stays until evicted for space |
| T2 | Embeddings and autocomplete on a **second, CPU-only Ollama** (`:11435`), not `num_gpu 0` | The GPU instance's scheduler no longer counts them; `PrivateDevices=yes` makes the GPU unreachable. GPU instance `MAX_LOADED_MODELS` 3 → 2 |
| T3 | The CPU instance is a **read-only reader** of the shared store, as a `DynamicUser` | No D2 coupling (the store is world-readable). Pulls stay on `:11434` |
| T4 | Threads: speech 8 (unpinned), `ollama-cpu` pinned to cores 6–11 (`AllowedCPUs=6-11,18-23`, revised 16 Oct: Ollama ignores `cpu.max` and ran 12 threads under a 600 % quota), llama-moe 12 with `CPUWeight=50` | `ollama-cpu` gets 12 hardware threads with no throttling; cores 0–5 stay free of it |
| T5 | Warm set: `qwen25-32b-q4km-8k`, `qwen3-vl:8b`; idle I/O priority, no pinning, 40 GiB budget | First switch after boot ~4 s instead of ~12 s; the kernel can still reclaim |
| T6 | No KV-cache paging to RAM | Each decoded token reads the whole KV cache; over PCIe that costs more than it saves. KV quantization and per-model `num_ctx` instead |
| T7 | `gemma4:26b` served with all experts in RAM as `gemma4-26b-moe-ram` on `:11436`, opt-in `make llama-moe` | Second resident chat model at ~22 tok/s. Uses Ollama's bundled llama-server (Risk Register §30). Not behind the gateway |
| T9 | **Default chat model text-only** (16 Oct, after `make plan-llama-moe` refused at 2.9 GiB free): `qwen38-27b-text-32k:latest` = `qwen3.8:27b` minus its vision projector (888 MiB weights, 1,161 MiB worst-case buffer), same renderer/parser/parameters, capabilities asserted equal minus `vision`. Images go to `qwen3-vl:8b`; `qwen3.8:27b` stays pulled as `source`, hidden from pickers | Free VRAM beside the chat model 2,974 → 4,847 MiB. Context cuts were rejected: the model is hybrid (16 of 65 layers keep KV, ~34 KiB/token at q8_0), so 32k → 16k would free only 0.53 GiB |
| T8 | llama-moe AppArmor profile starts in **complain** | Nothing observed yet; the verify step counts events; switch to enforce after a clean day |

## Code of record

| Phase | Files |
| :--- | :--- |
| 0b | `roles/ollama/defaults/main.yml` (`OLLAMA_KEEP_ALIVE`, `MAX_LOADED_MODELS`), `tasks/service.yml` (both keys follow host_vars), `templates/ollama.default.j2`; `roles/rocm/templates/rocm-device-tool.apparmor.j2` (`rocm-smi --showpids`: sh, ps, /proc) |
| 1 | new `roles/ollama_cpu`; `playbooks/inference.yml`; Makefile `inference` deps; `host_vars`: `ports.ollama_cpu`, `ollama_cpu_enabled`, `apps_embedding_url`, `apps_autocomplete_url`, `ollama_coresident_models`; clients: `anythingllm` (container env, pod), `open_notebook` (container env, pod), `open_webui` (`RAG_OLLAMA_BASE_URL`, pod), `continue_dev` |
| 2 | `roles/speech/tasks/nogpu.yml`, included after the round trip |
| 3 | `roles/ollama/files/ollama-warm`, `templates/ollama-warm.service.j2`, `tasks/service.yml`; `host_vars` `ollama_warm_models` |
| 5 | new `roles/llama_moe`, `playbooks/llama-moe.yml`, Makefile `llama-moe`, `plan-llama-moe`, `redo-llama-moe`; `host_vars` `ports.llama_moe` |

Also fixed on the way: the pod templates ended a line with `{% endif %}`, which Ansible's `trim_blocks` joins to the next line (`Network=…PublishPort=…`). The speech forward added earlier on 16 Oct had the same defect in `open-notebook.pod.j2`; all three pods now use an inline expression. Found by rendering, before it reached the host.

Every edited file has a `.2026-10-16-07xx.bak` copy beside it (the vault has no git history, H16).

## Pre-checks (read-only)

```bash
ss -tlnH 'sport = :11435' ; ss -tlnH 'sport = :11436'     # expect: nothing
free -g; nproc                                             # 125 / 24
ollama ps                                                  # qwen3.8:27b 100% GPU
grep -E 'KEEP_ALIVE|MAX_LOADED' /etc/default/ollama        # before: commented / 3
ls /usr/local/lib/ollama/rocm_v7_2/libggml-hip.so          # llama-moe's backend
stat -c '%A' /srv/projects/models/blobs/sha256-a8bdd07a49b8*   # world-readable (-rw-rw-r--)
```

## Steps

```bash
cd "/srv/projects/second-brain/Sovereign AI Workstation/src/ansible"
make plan-ollama            # read the diff: /etc/default/ollama keys, ollama-warm, ollama-cpu unit + profile
make inference              # restarts Ollama (unloads the 27B; the preload reloads it), starts ollama-cpu, verifies
make apps                   # re-renders three pods and Continue; pods restart
make speech                 # guarded; adds the no-GPU assertion
make plan-llama-moe && make llama-moe   # guarded, opt-in
sudo apparmor_parser -r /etc/apparmor.d/rocm-rocm-smi   # or: make rocm (guarded) to re-render the profile
```

`make inference` and `make apps` are ordinary steps; `make speech`, `make llama-moe` and the ROCm profile are guarded.

## Verification

| Check | Expected |
| :--- | :--- |
| `grep -E 'KEEP_ALIVE|MAX_LOADED' /etc/default/ollama` | `OLLAMA_KEEP_ALIVE=-1`, `OLLAMA_MAX_LOADED_MODELS=2` |
| `ollama ps` after an hour of app use | `qwen3.8:27b … 100% GPU … Forever` |
| `OLLAMA_HOST=127.0.0.1:11435 ollama ps` | `nomic-embed-text`, `qwen2.5-coder:1.5b-base`, `100% CPU` |
| `journalctl -u ollama-cpu -b \| grep 'inference compute'` | `library=cpu` |
| KFD processes (`/sys/class/kfd/kfd/proc/*`) | only Ollama's runner and llama-moe |
| `systemctl status ollama-warm` | `N blob(s), … GiB read`; `Cached` rose |
| `curl -s 127.0.0.1:11436/v1/models \| jq -r '.data[].id'` | `gemma4-26b-moe-ram` |
| `rocm-smi --showpids` | a table, no `PermissionError` |
| An AnythingLLM document upload, a Continue completion | work; `ollama ps` on :11434 unchanged |

## Applied and verified (2026-10-16)

`make inference` six times between 09:47 and 10:11 and `make apps` once; each failure was in the new code or profiles, none in the host. Final state, read live at 10:11:

| Check | Result |
| :--- | :--- |
| `/etc/default/ollama` | `OLLAMA_KEEP_ALIVE=-1`, `OLLAMA_MAX_LOADED_MODELS=2` |
| GPU instance | `qwen3.8:27b … 100% GPU … Forever`; one KFD process (`llama-server`, 19.3 GiB) |
| `ollama-cpu` | `library=cpu`, `PrivateDevices=yes`, label `ollama-cpu//&unconfined (enforce)`, no KFD context; `nomic-embed-text` and `qwen2.5-coder:1.5b-base` resident `100% CPU`, `Forever` (reached by the apps after `make apps`); affinity `6-11,18-23` |
| Warm set | `2 blob(s), 24 GiB read in 8 s` |
| Speech | no `/dev/kfd` or `/dev/dri` in the container |
| AppArmor | **0** DENIED for `ollama` and `ollama-cpu` after the last run, including a `qwen3-vl:8b` load (100 % GPU) |

Found and fixed on the way (all in `src/`, all applied):

1. **Dry runs and new units.** The restart handlers of the two new roles failed in `--check` because the unit file does not exist yet; now `ignore_errors` in check mode only, as `roles/ollama` already did.
2. **Stacked label.** With `NoNewPrivileges=yes` the kernel stacks the unit's profile on `unconfined`: the label reads `ollama-cpu//&unconfined (enforce)`. The verify assertion and the signal peer rule (`peer=<profile>{,//&unconfined}`) accept the stack; it is the profile's rules that apply.
3. **Warm unit quoting.** `Environment=` with a space-separated list must be quoted; unquoted, systemd dropped every model after the first.
4. **Threads.** Ollama sizes its pool from physical cores, not `cpu.max` (`n_threads = 12` under a 600 % quota). Replaced the quota by `AllowedCPUs=6-11,18-23` (CPU *n* and *n*+12 are siblings, `lscpu -e`).
5. **Tetragon's cgroup mount.** Ollama's cgroup lookup can resolve to `/run/tetragon/cgroup2/…`; read access added for `cpu.max`/`memory.*` in all three profiles.
6. **comgr temp file.** `llama-server` on the GPU writes `/tmp/CompileSource-*.cli.tmp` before renaming it to `.cli`; only `.cli` was allowed, so runtime kernel compiles (vision encoder) were refused. Fixed in `ollama` and `llama-moe`.
7. **Start-up probes denied quietly** (explicit `deny`, not logged): `/` (cwd scan), Vulkan layer directories, KFD topology in `ollama-cpu`, resolver files in `ollama-cpu`, and **`capability sys_admin`**, which `ollama` and `llama-server` request at start and never get. Allowed: `somaxconn`, NUMA topology, `/sys/bus/pci/drivers/amdgpu/`, own `cmdline`.

### Phase 5 (13:21)

| Check | Result |
| :--- | :--- |
| `ollama ps` | `qwen38-27b-text-32k:latest … 100% GPU … Forever` |
| `:11436/v1/models` | `gemma4-26b-moe-ram` |
| llama-moe verify | passed: answers without template tokens, ≤ 3.9 GiB VRAM, every Ollama model still fully on the GPU; **0 AppArmor events** in complain mode |
| Free VRAM after | **721 MiB** |

Fixed on the way: `--check` skipped `uri`/`command` reads the role resolves from (`check_mode: false` on three read-only tasks); `ollama create` needed `capability fowner` in the `ollama` profile (chtimes on a uid-1000 blob in the ntfs3 store); llama-moe now `PartOf=ollama.service` so the chat model always reloads first; 8k context, start threshold 3.8 GiB, ceiling 3.9 GiB.

**Operating rule (721 MiB left):** switching Ollama to another GPU model (a vision model, the 32B) evicts the chat model; when it comes back, llama-moe's ~4 GiB is already taken and the 27B can land partly on the CPU. After any model switch run `ollama ps`; anything but `100% GPU` → `sudo systemctl restart ollama` (llama-moe restarts after it, `PartOf`). For the 32B or image work, `sudo systemctl stop llama-moe` first.

### Idle power: two ROCm processes (16 Oct, afternoon)

With llama-moe running beside Ollama's runner, the GPU sat at **100 % busy and ~190 W while both were idle** (90 W without llama-moe). Isolated with `src/benchmarks/llama-moe-idle-test.sh`, three rounds:

| Variant (both models resident unless stated) | GPU busy | Power |
| :--- | ---: | ---: |
| llama-moe stopped | 6–10 % | 90 W |
| as deployed | 100 % | 188–196 W |
| `--no-warmup`, `--poll 0`, `--load-mode none`, blocking-sync env, `GGML_CUDA_NO_PINNED=1` | 100 % | 188 W |
| a small dense model fully on the GPU instead of gemma | 100 % | 188 W |
| llama-moe **alone** on the GPU | 14 % | 93 W |
| **`GPU_MAX_HW_QUEUES=1`** | **10 %** | **92 W** |

Cause: two processes holding ROCm hardware queues at once keep the scheduler switching and the GPU out of idle; not the expert offload. Fix: `llama_moe_hw_queues: 1` → `Environment=GPU_MAX_HW_QUEUES=1` in the unit. Applied 15:50; idle 0–19 % at 93 W with both models resident. Cost: none measurable: decode 22.0 tok/s, prefill 782 tok/s (`Review/benchmarks/2026-10-16-1553-…`, vs 22.1 / 790 at the default). Any future second ROCm process (LM Studio, ComfyUI, Lemonade) beside Ollama should get the same setting.

The benchmark's clean-up re-pinned the hard-coded `qwen3.8:27b` (the vision original) instead of the default model; fixed to read `OLLAMA_PRELOAD_MODEL` from `/etc/default/ollama`.

## Rollback

| Phase | Trigger | Steps |
| :--- | :--- | :--- |
| 1 | embeddings or autocomplete fail, or ollama-cpu verify fails | `ollama_cpu_enabled: false` in host_vars → `make redo-inference inference redo-apps apps` (removes the unit and profile, re-points the apps, MAX_LOADED back to 3) |
| 3 | I/O contention at boot | `ollama_warm_models: []` → `make redo-inference inference` (the unit then reads nothing) |
| 5 | any verify failure, or the 32B is needed | `sudo systemctl disable --now llama-moe`; to remove: `ansible-playbook -K playbooks/llama-moe.yml -e llama_moe_state=absent` |
| 0b | — | restore `roles/ollama/*.bak`, re-run; on the host `sudo sed -i 's/^OLLAMA_KEEP_ALIVE=/#&/' /etc/default/ollama && sudo systemctl restart ollama` |

## Sync

- Handbook Ch 4 §7 (new). Risk Register §29–31 (new). Operator Reference §1, §3, §5, §6, §8 (this change; both copies).
- **Not done:** blackbox probes for `:11435` and `:11436` in `roles/monitoring_stack`; MOD-2 (reranker) could reuse the llama-moe pattern; `project-instructions.md` and the project's own instructions still say ROCm 7.2.x for the host — the operator edits those.

## Open points

1. ~~`ollama-cpu` AppArmor rules~~ — closed 16 Oct: enforce, zero denials (see Applied).
2. `llama-moe`'s chat template: Ollama keeps templates outside the GGUF. If the verify step reports template tokens in the reply, set `llama_moe_chat_template` (e.g. `gemma`) and re-run.
3. 16k context for llama-moe is unmeasured (8k was benchmarked); the VRAM assert (≤ 5.0 GiB) decides.
4. Autocomplete latency on the CPU is unmeasured (the verify step's 8-token completion took 0.5 s warm). If Continue feels slow, move only autocomplete back: set `apps_autocomplete_url: "{{ apps_ollama_url }}"`.
5. llama-moe AppArmor to enforce after a day with zero events (first run: 0).
6. ~~`make boundary` / `make agents` for the text-only default~~ — done 16 Oct 10:33–10:34, inside the `make apps` chain (host_vars had changed, so every later step re-ran): agents `changed=5`, boundary `changed=2` (gateway re-rendered and restarted), all `failed=0`. The explicit `make agents boundary` at 16:00 found nothing left to do.
7. Measure gemma4-26b-moe-ram decode under the real load (speech + embeddings on the CPU at the same time).
