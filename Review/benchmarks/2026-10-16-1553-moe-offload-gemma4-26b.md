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
| Date | 2026-10-16T15:53:20+02:00 |
| Kernel | 7.0.0-38-generic |
| Ollama | 0.34.0 |
| Runtime | Ollama-bundled llama-server, 7.2.70201 HIP |
| Model / arch | gemma4:26b / gemma4, 30 layers, 128 experts |
| Blob sha256 (first 12) | a8bdd07a49b8 |
| Context / KV / FA | 8192 / q8_0 / on |
| Threads | 12 |
| GPU_MAX_HW_QUEUES | 1 |
| Power profile | record by hand |
| Runs per point | 3 (median reported), n_predict 128, prompt cache off |

| --n-cpu-moe | VRAM GiB | RSS GiB | Prefill tok/s | Decode tok/s | Load s |
| ---: | ---: | ---: | ---: | ---: | ---: |
| 30 | 3.40 | 16.61 | 782.3 | 22.0 | 3.1 |

Server log: `/tmp/moe-bench.otRaVy.log` (not kept in the vault).
