---
aliases:
  - Sovereign Local AI Workstation Software Architecture
date created: Sunday, August 30th 2026, 10:07:35 am
date modified: Sunday, August 30th 2026, 10:09:41 am
linter-yaml-title-alias: Sovereign Local AI Workstation Software Architecture
tags: []
title: Sovereign Local AI Workstation Software Architecture
---

# Sovereign Local AI Workstation Software Architecture

## 1. Core System & Driver Layer

This foundation manages your hardware resources and acts as the bare-metal bridge to your GPU.

- **Kubuntu 26.04 (Linux Host OS):** Your primary development host, chosen for stability, modern Linux kernels, and native system-level support for container engines and GPU acceleration.
- **Windows 11 (Dual-Boot Host OS):** Your secondary OS, dedicated entirely to AAA gaming, office applications, and your primary OneDrive local offline cache.
- **AMD ROCm 7.2.x (HIP, `rocm-smi`, `rocminfo`):** The open-source GPU compute platform that provides bare-metal drivers, compiler tools, and runtime libraries to execute model calculations directly on your **XFX Mercury RX 7900 XTX**.
- **WSL 2 (Windows Subsystem for Linux 2):** Passes your physical Kubuntu SSD (`ext4` partition) directly into Windows as a raw SCSI block device when you need to access Linux files or run scripts without rebooting.

---

## 2. Security, Privacy & Transport Encryption

These utilities build a cryptographic "Zero-Trust" perimeter around your workstation's local ports and files.

- **Microsoft Presidio (Analyzer & Anonymizer):** A stateless context-aware SDK running in sandboxed containers. It intercepts raw files or prompts, uses local NLP models to detect PII (names, API keys, credentials), and redacts them with generic placeholders before they are written to vector databases.
- **Databunker:** A secure, Go-based local user-data vault. It separates highly sensitive master credentials, access keys, and session tokens from standard logging databases, returning anonymous UUID tokens for standard file-system logs.
- **Cossack Labs Acra (AcraServer / AcraTranslator):** A security database proxy that executes field-level encryption, tokenization, honeypot intrusion detection, and SQL injection defense transparently.
- ** `step-ca` (Smallstep Certificate Authority):** Your private, local certificate authority and ACME server. It automates your TLS and Mutual TLS (mTLS) certificate renewals offline using local **DNS-01 challenges**, ensuring machine-to-machine APIs remain fully encrypted without public exposure.
- **Caddy (Reverse Proxy):** Routes incoming internal requests to your local model backends (like Ollama) under validated HTTPS, automatically requesting and renewing certs via your local `step-ca`.

---

## 3. Unified Inference Backends

These engines load and compile your LLMs, exposing local APIs to compile code and generate text.

- **Ollama:** Runs as a native systemd service, serving models like **Qwen 3-Coder-30 B** and **Gemma 4 Sparse MoE** over local port `11434` with native ROCm acceleration.
- **LM Studio:** Provides a highly optimized unified interface and local REST server, primarily used to run massive reasoning models like **DeepSeek-R 1-Distill-32 B** at precise Q 4 \_K_M GGUF quantization.
- **vLLM:** A high-concurrency inference engine powered by PagedAttention. It hosts high-speed subword tokenization and detokenization APIs and returns raw subword **Token IDs** directly (`"return_token_ids": true`) to eliminate **retokenization drift** in local multi-agent loops.

---

## 4. Agentic Workspaces & Developer IDE Integration

These tools parse your directories, index files, and host your local developer companion workflows.

- **AnythingLLM:** Your primary document-first workspace manager. It segments your different projects into isolated workspaces, chunks imported text, and connects directly to local models to execute private RAG searches.
- **LanceDB:** A high-performance, lightweight vector database embedded within AnythingLLM. It stores your processed document embeddings on your chipset-linked SSD (`/var/lib/lancedb`) for semantic lookups.
- **OpenClaw:** A local, autonomous action gateway and assistant. It acts as a background system service that can run terminal commands inside docker sandboxes, execute GitHub automated pull request reviews, and link your system to secure, private mobile channels (like Telegram).
- **Continue.dev:** An open-source VS Code and JetBrains extension that acts as your local "Copilot", routing inline code completions to Qwen-1.5 B and directory-wide chats to Qwen-30 B.
- **Graphify:** An on-device code parser that builds a dependency relationship tree (`graph.json`) of your local folders. This allows local LLMs to traverse your files and find precise code connections without flooding your limited GPU context window, cutting token consumption by **up to 70 x**.

---

## 5. Containerization & Compiler Sandbox

These utilities isolate your testing environments and shield your expensive hardware from repetitive write cycles.

- **Podman / Podman Desktop / Podman Compose:** A secure, rootless, and daemon-less container engine that replaces Docker on your Kubuntu host. It runs all auxiliary services (Structurizr, Microsoft Presidio, Databunker), routing container caches and temporary logs directly to your **Crucial BX 500 SATA SSD**.
- **DevPod:** An open-source tool that launches local development environments inside rootless Podman containers. When compiling heavy **Rust** or **Golang** code, DevPod sandboxes your compilers and writes all temporary build objects to your SATA SSD, shielding your primary NVMe SSDs from write exhaustion.

---

## 6. Code-First Architecture Modeling

These utilities allow you to express, edit, and compile complex system architecture diagrams purely as version-controlled text.

- **Structurizr Lite:** A self-hosted C 4 software architecture visualization engine. It mounts your plaintext `workspace.dsl` files and hosts interactive visual model views on port `8080`.
- **Kroki Service & CLI:** A completely offline diagram-rendering microservice on port `8000`. It instantly compiles plaintext D 2, PlantUML, or C 4 DSL definitions into crisp, vector SVGs without calling external cloud APIs.
- **Niolesk:** A lightweight web UI on port `8017` that provides a visual playground to edit, render, and preview your Kroki-based diagram drafts.
- **adr-tools:** A command-line script engine to initialize, index, and generate Architecture Decision Records (ADRs) as chronological, templated Markdown files directly inside your Git directories.

---

## 7. Offline Graphical Concept Renderers

- **ComfyUI:** A node-based generative AI workflow engine running natively under ROCm. By driving **Flux.1-dev-GGUF (Q 8_0)** directly inside your GPU's 24 GB VRAM buffer, you can generate custom illustrations, flowcharts, and technical visuals entirely offline.

---

## Summary of System Co-dependency

Your workstation operates as a closed loop: **Podman** keeps your compilers, servers, and visual renderers (**Kroki, Structurizr, ComfyUI, Presidio**) isolated, **Ollama & LM Studio** handle accelerated compute on your GPU, **vLLM & Presidio** protect your privacy and pipeline speed, and the **OpenClaw, AnythingLLM, and Continue.dev** interfaces tie this processing power directly into your **Obsidian Second Brain** on `/srv/projects/`!
