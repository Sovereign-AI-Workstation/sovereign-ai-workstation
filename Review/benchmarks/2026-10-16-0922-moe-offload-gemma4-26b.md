---
type: benchmark
subject: MoE expert offload to system RAM
status: draft
date: 2026-10-16
tags: [benchmark, moe, llama.cpp, rocm]
---

# MoE offload — gemma4:26b

| Field | Value |
| :--- | :--- |
| Date | 2026-10-16T09:22:47+02:00 |
| Kernel | 7.0.0-38-generic |
| Ollama | 0.34.0 |
| Runtime | Ollama-bundled llama-server, 7.2.70201 HIP |
| Model / arch | gemma4:26b / gemma4, 30 layers, 128 experts |
| Blob sha256 (first 12) | a8bdd07a49b8 |
| Context / KV / FA | 8192 / q8_0 / on |
| Threads | 12 |
| Power profile | record by hand |
| Runs per point | 3 (median reported), n_predict 128, prompt cache off |

| --n-cpu-moe | VRAM GiB | RSS GiB | Prefill tok/s | Decode tok/s | Load s |
| ---: | ---: | ---: | ---: | ---: | ---: |
| 0 | 16.75 | 1.54 | 2773.9 | 82.2 | 4.1 |
| 7 | 13.81 | 5.03 | 1895.1 | 53.8 | 3.9 |
| 15 | 10.27 | 9.07 | 1296.1 | 38.0 | 3.0 |
| 22 | 7.11 | 12.62 | 1024.3 | 28.5 | 2.9 |
| 30 | 3.49 | 16.69 | 790.2 | 22.1 | 3.0 |

Server log: `/tmp/moe-bench.iQhbaa.log` (not kept in the vault).

## Reading

Derived from the table above; percentages are against `--n-cpu-moe 0`.

| Experts in RAM | VRAM freed | Decode | Prefill |
| :--- | ---: | ---: | ---: |
| 7/30 layers | 2.9 GiB | −35 % | −32 % |
| 15/30 | 6.5 GiB | −54 % | −53 % |
| 22/30 | 9.6 GiB | −65 % | −63 % |
| 30/30 | 13.3 GiB | −73 % | −72 % |

- The trade is roughly linear: about 0.44 GiB of VRAM per offloaded layer. The first layers cost the most decode speed per GiB freed.
- With every expert in RAM, gemma4:26b needs 3.49 GiB of VRAM and still decodes at 22 tok/s. That fits beside `qwen3.8:27b` (18.74 GiB resident, ~5.3 GiB free on 2026-10-16), so two chat models could be resident at once. Not verified with both loaded.
- Load time is not affected by storage here: the blob was warm in the page cache.
- Ollama 0.34 does not expose expert placement as a model parameter (to confirm). Serving an offloaded MoE means a separate `llama-server` unit or LM Studio, not Ollama.

## Gaps

- Power profile not recorded.
- One context size (8k) and one prompt (~2k tokens); decode under long context not measured.
- Not repeated on a second day; no ±.
- RSS at 30/30 (16.7 GiB) is the server process only; page cache for the blob is extra and reclaimable.
