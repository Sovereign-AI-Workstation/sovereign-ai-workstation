---
title: "07 Obsidian Knowledge Management and Git Sync"
type: workstation-handbook
tags: [obsidian, git, second-brain, knowledge-management]
---

# Chapter 7: Obsidian Knowledge Management & Git Sync

## 1. Vault Location & Directory Structure
The Obsidian Second Brain vault resides on the shared NVMe volume at `/srv/projects/second-brain` (`D:\second-brain` on Windows) and is symlinked into user-space (`~/second-brain`).

```text
/srv/projects/second-brain/
├── 00-Meta/              # System templates and Obsidian plugin configs
├── 10-Inbox/             # Raw ingestion dumps from OpenClaw and Web search
├── 20-Projects/          # Active software projects and architecture decision records
├── 30-Areas/             # Long-term knowledge domains (AI, ROCm, Networking)
└── 40-Archive/           # Completed projects and historical benchmarks
```

## 2. Automated Git Sync Daemon Script (`/usr/local/bin/ai-obsidian-sync`)

```bash
#!/bin/bash
# /usr/local/bin/ai-obsidian-sync
set -euo pipefail

VAULT_DIR="/srv/projects/second-brain"
TIMESTAMP=$(date +"%Y-%m-%d %H:%M:%S")

if [ ! -d "${VAULT_DIR}" ]; then exit 1; fi
cd "${VAULT_DIR}"

if [ ! -d ".git" ]; then
    git init
    git branch -M main
    echo -e ".obsidian/workspace*
.obsidian/plugins/
.trash/" > .gitignore
    git add .gitignore
    git commit -m "System Init: Establishing baseline knowledge vault"
fi

if [ -n "$(git status --porcelain)" ]; then
    git add -A
    git commit -m "Automated Sync: Knowledge update at ${TIMESTAMP}"
    if git remote | grep -q "origin"; then
        git push -q origin main
    fi
fi
```

---
**Navigation:** [Overview](00_Overview_and_Architecture.md) ∙ [Ch 1: Hardware Topology](01_Hardware_Topology_and_PCIe_Optimization.md) ∙ [Ch 2: Host OS & Boot](02_Host_OS_Setup_fstab_and_Boot_Customization.md) ∙ [Ch 3: WSL2 Mounting](03_Windows_and_WSL2_Physical_Drive_Mounting.md) ∙ [Ch 4: AI Software Stack](04_Sovereign_Software_Stack_and_Cross_OS_AI.md) ∙ [Ch 5: Benchmarks & Tuning](05_Systems_Benchmarking_CPU_GPU_Tuning_and_OpenLinkHub.md) ∙ [Ch 6: Session State](06_Harness_State_Preservation_and_Backups.md) ∙ [Ch 7: Obsidian Vault]() ∙ [Ch 8: Zero Trust & Biometrics](08_Cryptographic_Sovereignty_Zero_Trust_and_Biometrics.md) ∙ [Ch 9: Mobile Edge NPU](09_Mobile_Edge_Client_Intel_NPU_Integration.md)
