---
title: "04 Sovereign Software Stack and Cross OS AI"
type: workstation-handbook
tags: [rocm, ollama, openclaw, lmstudio, gateway, mcp, steam]
---

# Chapter 4: Sovereign Software Stack & Cross-OS AI Workflows

## 1. AMD ROCm 10.0 Driver Setup (`amdgpu-install` 31.50)

> **Superseded 2026-10-15.** The commands below are the original draft: amdgpu-install 6.3.2 for Ubuntu 24.04 (noble) and the ROCm 7.2 line. quantum runs Ubuntu 26.04 (resolute) with amdgpu-install 31.50 and ROCm 10.0.0~pre4 (`amdrocm`, read with `dpkg -l amdrocm` on 2026-10-15). The install of record is `src/ansible/roles/rocm` (`rocm_driver_release: "31.50"`, pinned sha256 in host_vars). Found by the OpenClaw drift report (ADR-0001 E13).

Install ROCm drivers using AMD's official installer helper package:

```bash
# 1. Download official AMD GPU Installer package for Ubuntu
wget https://repo.radeon.com/amdgpu-install/6.3.2/ubuntu/noble/amdgpu-install_6.3.60302-1_all.deb

# 2. Install helper package
sudo apt update && sudo apt install -y ./amdgpu-install_6.3.60302-1_all.deb

# 3. Deploy ROCm and HIP usecases non-interactively
sudo amdgpu-install -y --usecase=rocm,hip

# 4. Add user to device groups
sudo usermod -aG render,video operator
```

## 2. LM Studio `.deb` Package Installation & Storage Setup

```bash
# Download and install LM Studio package from official URL
wget https://lmstudio.ai/download/linux/deb -O /tmp/lm-studio.deb
sudo apt update && sudo apt install -y /tmp/lm-studio.deb
rm -f /tmp/lm-studio.deb
```
* **Directory Configuration:** In LM Studio **Settings ➔ Local Storage Directory**, set the path to `/srv/projects/models` (Kubuntu) / `D:\models` (Windows).
* **Local Server Mode:** Set host binding to `127.0.0.1:1234` under the Developer tab.

## 3. Hardened Systemd Service Units

### A. Ollama Service (`/etc/systemd/system/ollama.service`)

> **Superseded 2026-10-10.** The unit below is the original draft and is wrong in several places (`OLLAMA_PORT` is not an Ollama variable; `DeviceAllow=/dev/dri` leaves the render nodes outside the allow-list and Ollama runs CPU-only). The unit is rendered by `src/ansible/roles/ollama` and takes its settings from `/etc/default/ollama` (`EnvironmentFile=`), validated by `ollama-env-check.service` (loopback-only `OLLAMA_HOST`). Model-at-start-up and context settings: `OLLAMA_PRELOAD_MODEL`, `OLLAMA_PRELOAD_NUM_CTX`, `OLLAMA_CONTEXT_LENGTH`. See Operator Reference §8.
```ini
[Unit]
Description=Ollama Sovereign Local AI Inference Service
After=network-online.target
Wants=network-online.target

[Service]
Type=simple
Environment="OLLAMA_HOST=127.0.0.1"
Environment="OLLAMA_PORT=11434"
Environment="OLLAMA_MODELS=/srv/projects/models"
Environment="OLLAMA_INTEL_GPU=0"
DeviceAllow=/dev/kfd rw
DeviceAllow=/dev/dri rw
ExecStart=/usr/local/bin/ollama serve
User=root
Group=render
Restart=always
RestartSec=3
OOMScoreAdjust=-1000

[Install]
WantedBy=multi-user.target
```

### B. OpenClaw Autonomous Agent (`/etc/systemd/system/openclaw.service`)

> **Superseded 2026-10-15.** The unit below runs a `main.py` that upstream OpenClaw does not ship, on LM Studio's port. OpenClaw is a Node gateway. The unit of record is `src/ansible/roles/openclaw/templates/openclaw-gateway.service.j2` (`openclaw-gateway.service`, user `openclaw`, port 1984, egress fenced). Decisions: [ADR-0001 - OpenClaw Operating Envelope](../Architecture/ADR-0001%20-%20OpenClaw%20Operating%20Envelope.md). Install with `make openclaw`, not by hand.
```ini
[Unit]
Description=OpenClaw Autonomous Action Gateway
After=ollama.service
Wants=ollama.service

[Service]
Type=simple
WorkingDirectory=/var/lib/containers/openclaw
Environment="OPENCLAW_HOST=127.0.0.1"
Environment="OPENCLAW_PORT=1234"
Environment="LLM_PROVIDER=lmstudio"
Environment="LLM_ENDPOINT=http://127.0.0.1:1234/v1"
ExecStart=/usr/bin/python3 /var/lib/containers/openclaw/main.py
User=operator
Group=operator
Restart=on-failure
RestartSec=5
PrivateTmp=true
ProtectSystem=full
NoNewPrivileges=true

[Install]
WantedBy=multi-user.target
```

### C. Sovereign AI Gateway (`/etc/systemd/system/sovereign-ai-gateway.service`)
```ini
[Unit]
Description=Sovereign AI Model Gateway & MCP Tool Firewall
After=network-online.target ollama.service
Wants=ollama.service

[Service]
Type=simple
ExecStart=/usr/local/bin/bifrost --config /etc/sovereign-ai-gateway/config.json
User=operator
Group=operator
Restart=always
RestartSec=3
ProtectSystem=strict
ProtectHome=read-only
ReadWritePaths=/var/log/sovereign-ai-gateway

[Install]
WantedBy=multi-user.target
```

### D. Sovereign MCP Filesystem (`/etc/systemd/system/sovereign-mcp-filesystem.service`)
```ini
[Unit]
Description=Sovereign MCP Filesystem Server (Sandboxed MCP Tool Provider)
After=network.target

[Service]
Type=simple
ExecStart=/usr/bin/podman run --rm --name sovereign-mcp-filesystem   --security-opt apparmor=usr.bin.python3.openclaw   -v /srv/projects:/projects:rw   -v /srv/datalake:/datalake:ro   -p 127.0.0.1:8081:8080   mcp/filesystem /projects /datalake
User=operator
Group=operator
Restart=always
RestartSec=5

[Install]
WantedBy=multi-user.target
```

## 4. Automatic GGUF Model Registration (`auto_register_ollama.sh`)

```bash
#!/bin/bash
# /usr/local/bin/auto_register_ollama.sh
set -euo pipefail

MODELS_DIR="/srv/projects/models"
TMP_DIR="/tmp/ollama_modelfiles"
mkdir -p "$TMP_DIR"

find "$MODELS_DIR" -type f -name "*.gguf" | while read -r gguf_path; do
    filename=$(basename "$gguf_path")
    model_name=$(echo "$filename" | sed -e 's/\.gguf$//I' -e 's/[^a-zA-Z0-9_.-]/-/g' | tr '[:upper:]' '[:lower:]')
    
    modelfile="$TMP_DIR/${model_name}.Modelfile"
    echo "FROM "$gguf_path"" > "$modelfile"
    
    echo "[REGISTER] Registering $model_name -> $gguf_path"
    ollama create "$model_name" -f "$modelfile" || true
done
rm -rf "$TMP_DIR"
```

## 5. Linux Gaming on Windows NTFS Drives (Proton Symlink Fix)

```bash
mkdir -p ~/.steam/steam/steamapps/compatdata
mkdir -p "/media/windows/Program Files (x86)/Steam/steamapps"
rm -rf "/media/windows/Program Files (x86)/Steam/steamapps/compatdata"
ln -s ~/.steam/steam/steamapps/compatdata "/media/windows/Program Files (x86)/Steam/steamapps/compatdata"
```

---
**Navigation:** [Overview](00_Overview_and_Architecture.md) ∙ [Ch 1: Hardware Topology](01_Hardware_Topology_and_PCIe_Optimization.md) ∙ [Ch 2: Host OS & Boot](02_Host_OS_Setup_fstab_and_Boot_Customization.md) ∙ [Ch 3: WSL2 Mounting](03_Windows_and_WSL2_Physical_Drive_Mounting.md) ∙ [Ch 4: AI Software Stack]() ∙ [Ch 5: Benchmarks & Tuning](05_Systems_Benchmarking_CPU_GPU_Tuning_and_OpenLinkHub.md) ∙ [Ch 6: Session State](06_Harness_State_Preservation_and_Backups.md) ∙ [Ch 7: Obsidian Vault](07_Obsidian_Knowledge_Management_and_Git_Sync.md) ∙ [Ch 8: Zero Trust & Biometrics](08_Cryptographic_Sovereignty_Zero_Trust_and_Biometrics.md) ∙ [Ch 9: Mobile Edge NPU](09_Mobile_Edge_Client_Intel_NPU_Integration.md)

## 6. Lemonade Server, image generation (added 2026-10-15)

Lemonade (AMD `lemonade-sdk`) runs here for **image generation only**, through its stable-diffusion.cpp backend. Ollama stays the only LLM runtime and ComfyUI the workflow tool. The code of record is `src/ansible/roles/lemonade` (`make plan-lemonade`, then `make lemonade`). It is not part of plain `make`. **Untested on quantum.**

- Rootless Quadlet for `operator`, image `ghcr.io/lemonade-sdk/lemonade-server`, pinned by digest.
- Published on `127.0.0.1:13305` only. No Caddy site, no hostname, no auth: Invariant 5 applies, as for ComfyUI. The websocket port (9000 by default, step-ca's port on the host) is never published.
- `Internal=true` Podman network: no egress after a one-time warm-up (Risk Register §20, §21).
- Models, backends and config live in `/srv/datalake/lemonade` (ext4). The unit carries `RequiresMountsFor`.
- GPU via `/dev/kfd`, `/dev/dri` and `GroupAdd=keep-groups`. The sd-cpp backend defaults to `rocm`; set `lemonade_sdcpp_backend: vulkan` if gfx1100 is refused.
- VRAM: Ollama's pinned preload (~17 GiB) and SDXL-Turbo do not fit together in 20.6 GiB. Run `ollama stop <model>` before image work. The play refuses to start otherwise.
- API: `POST http://127.0.0.1:13305/api/v1/images/generations` (OpenAI-style, `response_format: b64_json`).

## 7. Inference tiers: GPU, CPU and RAM (added 2026-10-16)

One GPU, 24 GiB, one heavy tenant. Everything that does not need the GPU is moved off it, and system RAM (125 GiB, measured 16 Oct) is used where it helps. Code of record: `src/ansible/roles/ollama`, `roles/ollama_cpu`, `roles/llama_moe`, `roles/speech`. Change record: [inference-tiers-change-record](../Automation/inference-tiers-change-record.md). Measurements: `Review/benchmarks/`. **All tiers applied and verified 16 Oct.**

| Tier | What runs there | Where | VRAM |
| :--- | :--- | :--- | ---: |
| GPU | The default chat model, text-only (`qwen38-27b-text-32k`: `qwen3.8:27b` without its vision projector), pinned | Ollama `127.0.0.1:11434` | ~17.6 GiB |
| GPU + RAM | `gemma4:26b` as `gemma4-26b-moe-ram` (8k): attention and KV on the GPU, every MoE expert in RAM | llama-server `127.0.0.1:11436` (`make llama-moe`, opt-in) | ~3.5–4 GiB |
| GPU, on demand | Vision (`qwen3-vl:8b`), the 32B: evict the chat model while used | Ollama `:11434` | — |
| CPU | Embeddings (`nomic-embed-text`) and autocomplete (`qwen2.5-coder:1.5b-base`) | second Ollama `127.0.0.1:11435` | 0 |
| CPU | Speech: faster-whisper STT, Kokoro TTS | Speaches `127.0.0.1:8030` | 0 |
| RAM (page cache) | GGUF blobs of the warm set, read once after boot | `ollama-warm.service` | 0 |

- **Keep-alive.** `OLLAMA_KEEP_ALIVE=-1` server-wide. Ollama resets a model's expiry on every request that omits `keep_alive`, so the preload's own `-1` lasted only until the first app call (found 16 Oct).
- **CPU instance.** `PrivateDevices=yes` hides `/dev/kfd` and `/dev/dri`: the GPU does not exist for it. It reads the GPU instance's store read-only (`OLLAMA_NOPRUNE=1`, `DynamicUser`, AppArmor `ollama-cpu` denies writes) and never pulls; pulls go through `:11434`. It is pinned to cores 6–11 (`AllowedCPUs=6-11,18-23`): Ollama sizes its threads by physical cores and ignores a CPU quota. Apps reach it through `apps_embedding_url` / `apps_autocomplete_url`; `ollama_cpu_enabled: false` puts everything back on `:11434`.
- **Experts in RAM.** Measured on `gemma4:26b` (8k, q8_0 KV): all experts in RAM costs 73 % of decode speed (82 → 22 tok/s) and frees 13.3 GiB of VRAM; partial offload loses speed fastest per GiB freed. Ollama 0.34 cannot place experts, so this tier runs **Ollama's bundled** `llama-server` with its ROCm 7.2.1 runtime (`GGML_BACKEND_PATH=…/rocm_v7_2/libggml-hip.so`). Re-run `make llama-moe` after every Ollama upgrade. Not behind the gateway; clients call it directly.
- **Page cache.** Cold load of the 27B from the ntfs3 store: 11.8 s; warm: 4.1 s (16 Oct). The warm set is read at idle I/O priority, never pinned, bounded by `ollama_warm_budget_gib`.
- **Context in RAM is not a tier.** Every decoded token reads the whole KV cache, so paging it over PCIe costs more than it saves; reduce KV with quantization and per-model `num_ctx` instead ([inference-tiers-change-record](../Automation/inference-tiers-change-record.md), decision T6).
- **Two ROCm versions.** Ollama and llama-moe run Ollama's bundled ROCm **7.2.1**; host tools (`rocm-smi`, ComfyUI) use the host's ROCm **10.0.0~pre4**. Record both in every benchmark.
