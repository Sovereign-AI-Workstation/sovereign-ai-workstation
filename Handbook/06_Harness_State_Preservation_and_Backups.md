---
title: "06 Harness State Preservation and Backups"
type: workstation-handbook
tags: [sqlite, backups, state-preservation, automation, cron]
---

# Chapter 6: Harness State Preservation & Backups

## 1. Automated Database Backup Daemon (`/usr/local/bin/ai-state-backup`)

```bash
#!/bin/bash
# /usr/local/bin/ai-state-backup
set -euo pipefail

BACKUP_DIR="/var/backups/ai_state_backups"
RETENTION_DAYS=7
TIMESTAMP=$(date +"%Y%m%d_%H%M%S")
ANYTHINGLLM_DB="/var/lib/containers/anythingllm/anythingllm.db"

if [ ! -d "/var/backups" ]; then
    echo "[ERROR] /var/backups partition is not mounted."
    exit 1
fi
mkdir -p "${BACKUP_DIR}"

backup_sqlite() {
    local db_path="$1"
    local label="$2"
    local dest_file="${BACKUP_DIR}/${label}_backup_${TIMESTAMP}.sqlite"
    if [ -f "${db_path}" ]; then
        sqlite3 "${db_path}" ".backup '${dest_file}'"
        gzip -f "${dest_file}"
        echo "[BACKUP SUCCESS] ${label} -> ${dest_file}.gz"
    fi
}

backup_sqlite "${ANYTHINGLLM_DB}" "anythingllm"
find "${BACKUP_DIR}" -type f -name "*.sqlite.gz" -mtime +${RETENTION_DAYS} -delete
```

## 2. Cron Schedule (`/etc/cron.d/ai-state-backups`)
```text
0 0 * * * root /usr/local/bin/ai-state-backup >> /var/log/ai-state-backup.log 2>&1
```

---
**Navigation:** [Overview](00_Overview_and_Architecture.md) ∙ [Ch 1: Hardware Topology](01_Hardware_Topology_and_PCIe_Optimization.md) ∙ [Ch 2: Host OS & Boot](02_Host_OS_Setup_fstab_and_Boot_Customization.md) ∙ [Ch 3: WSL2 Mounting](03_Windows_and_WSL2_Physical_Drive_Mounting.md) ∙ [Ch 4: AI Software Stack](04_Sovereign_Software_Stack_and_Cross_OS_AI.md) ∙ [Ch 5: Benchmarks & Tuning](05_Systems_Benchmarking_CPU_GPU_Tuning_and_OpenLinkHub.md) ∙ [Ch 6: Session State]() ∙ [Ch 7: Obsidian Vault](07_Obsidian_Knowledge_Management_and_Git_Sync.md) ∙ [Ch 8: Zero Trust & Biometrics](08_Cryptographic_Sovereignty_Zero_Trust_and_Biometrics.md) ∙ [Ch 9: Mobile Edge NPU](09_Mobile_Edge_Client_Intel_NPU_Integration.md)
