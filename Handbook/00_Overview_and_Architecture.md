---
title: "00 Overview and Architecture"
type: workstation-handbook
tags: [architecture, 5-plane, local-ai, zero-trust, rocm]
---

# Chapter 0: System Architecture & Design Principles

## 1. Executive Summary
The **Sovereign AI Workstation** is a high-performance, bare-metal computing environment engineered for total data sovereignty, unthrottled local LLM inference, autonomous agent workflows, and cryptographic privacy. Running on an AMD Ryzen 9 5900X CPU and an XFX Radeon RX 7900 XTX 24GB GPU, the platform provides cloud-grade local AI capabilities completely offline.

## 2. The 5-Plane Reference Architecture

```
┌─────────────────────────────────────────────────────────────────────────────┐
│                       PLANE 1: INGESTION & USER INTERFACE                   │
│   • Continue.dev (VS Code)  • AnythingLLM (RAG)  • Obsidian (Second Brain) │
└─────────────────────────────────────┬───────────────────────────────────────┘
                                      │
                                      ▼
┌─────────────────────────────────────────────────────────────────────────────┐
│                PLANE 3: AGENT GATEWAY & MCP REASONING PLANE                 │
│   • Sovereign AI Gateway (Bifrost @ 127.0.0.1:8080)                         │
│   • Sovereign MCP Filesystem Server (Podman @ 127.0.0.1:8081)               │
│   • OpenClaw Autonomous Action Gateway (User: operator)                     │
└─────────────────────────────────────┬───────────────────────────────────────┘
                                      │
                                      ▼
┌─────────────────────────────────────────────────────────────────────────────┐
│                       PLANE 2: LOCAL INFERENCE ENGINE                       │
│   • Ollama Service (127.0.0.1:11434)  • LM Studio Server (127.0.0.1:1234)   │
│   • Models: DeepSeek-R1-32B, Qwen3-Coder-30B, Qwen2.5-Coder-1.5B             │
│   • Backend: AMD ROCm 10.0  HIP Runtime on RX 7900 XTX 24GB GDDR6            │
└─────────────────────────────────────┬───────────────────────────────────────┘
                                      │
                                      ▼
┌─────────────────────────────────────────────────────────────────────────────┐
│                    PLANE 4: SECURITY & ZERO-TRUST PERIMETER                 │
│   • Caddy mTLS Reverse Proxy  • step-ca Private PKI  • AppArmor MAC         │
│   • Presidio PII Tokenization  • Biometrics (Howdy IR + YubiKey 5 NFC)       │
└─────────────────────────────────────┬───────────────────────────────────────┘
                                      │
                                      ▼
┌─────────────────────────────────────────────────────────────────────────────┐
│                   PLANE 5: PHYSICAL THERMAL & POWER CONTROL                 │
│   • OpenLinkHub Go Daemon  • TITAN 360 RX AIO  • 4x RX140 + 1x RX140 MAX   │
│   • PBO CPU Tuning  • GPU Undervolting & Power Overdrive (ai-power-control)│
└─────────────────────────────────────────────────────────────────────────────┘
```

## 3. Mobile Edge Client Integration (Lenovo ThinkPad X12 Gen 2)
The platform extends to mobile edge devices like the **Lenovo ThinkPad X12 Gen 2** (Intel Core Ultra 5 134U). The laptop's **Intel AI Boost NPU** handles low-power local Whisper audio transcription and vector embeddings (~1-3W), while routing heavy coding and reasoning queries back to the workstation's **`sovereign-ai-gateway`** over secure mTLS / WireGuard tunnels.

---
**Navigation:** [Overview]() ∙ [Ch 1: Hardware Topology](01_Hardware_Topology_and_PCIe_Optimization.md) ∙ [Ch 2: Host OS & Boot](02_Host_OS_Setup_fstab_and_Boot_Customization.md) ∙ [Ch 3: WSL2 Mounting](03_Windows_and_WSL2_Physical_Drive_Mounting.md) ∙ [Ch 4: AI Software Stack](04_Sovereign_Software_Stack_and_Cross_OS_AI.md) ∙ [Ch 5: Benchmarks & Tuning](05_Systems_Benchmarking_CPU_GPU_Tuning_and_OpenLinkHub.md) ∙ [Ch 6: Session State](06_Harness_State_Preservation_and_Backups.md) ∙ [Ch 7: Obsidian Vault](07_Obsidian_Knowledge_Management_and_Git_Sync.md) ∙ [Ch 8: Zero Trust & Biometrics](08_Cryptographic_Sovereignty_Zero_Trust_and_Biometrics.md) ∙ [Ch 9: Mobile Edge NPU](09_Mobile_Edge_Client_Intel_NPU_Integration.md)
