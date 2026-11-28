---
title: "03 Windows and WSL2 Physical Drive Mounting"
type: workstation-handbook
tags: [windows11, wsl2, physical-mount, scsi, storage]
---

# Chapter 3: Windows 11 & WSL2 Physical Drive Mounting

> [!WARNING]
> **Superseded 20 October 2026**
> The Windows 11 dual boot was removed in the reinstall (18 Oct, quantum-reinstall-dr-runbook). Every data volume is now LUKS2, so nothing below can work, and `Mount-Kubuntu.ps1` addresses disks by index, which this host does not keep stable (Operator Reference H3). Kept as history only.
>
> Windows now runs as a **libvirt/KVM guest** on Kubuntu: `make libvirt` (`src/ansible/roles/libvirt`), images on q_vm (`/srv/vm/images`), install media in `/srv/vm/iso`, OVMF Secure Boot + swtpm TPM 2.0, passt networking. See [libvirt-change-record](../Automation/libvirt-change-record.md), Operator Reference §3 and §8, and Risk Register §35–36.

## 1. WSL2 System Resource Capping (`.wslconfig`)

To prevent WSL2 from consuming excessive host RAM and to protect the WD_BLACK SN7100 NVMe lifespan from virtual swap thrashing, create `%USERPROFILE%\.wslconfig` in Windows 11:

```ini
[wsl2]
memory=16GB
processors=12
swap=0
localhostForwarding=true
nestedVirtualization=true

[experimental]
autoMemoryReclaim=dropcache
sparseVhd=true
```

## 2. Guest Linux Configuration (`/etc/wsl.conf`)

Inside the WSL2 Kubuntu instance, enforce systemd initialization and disk mount options:

```ini
[boot]
systemd=true

[automount]
enabled=true
options="metadata,uid=1000,gid=1000,umask=022,fmask=111"
mountFsTab=true

[interop]
enabled=true
appendWindowsPath=false
```

## 3. Physical Disk Passthrough Script (`Mount-Kubuntu.ps1`)

Mount the physical Linux Ext4 storage volumes directly into WSL2 using Windows PowerShell (Admin):

```powershell
# Mount-Kubuntu.ps1
# Elevate to Administrator
if (-not ([Security.Principal.WindowsPrincipal][Security.Principal.WindowsIdentity]::GetCurrent()).IsInRole([Security.Principal.WindowsBuiltInRole]::Administrator)) {
    Start-Process powershell -Verb RunAs -ArgumentList "-File `"$PSCommandPath`""
    exit
}

# Identify Physical Disk Numbers via GET-CimInstance
# Disk 1: Samsung 860 EVO 1TB SATA SSD
# Disk 2: Samsung 970 EVO Plus 1TB NVMe
wsl --mount \\.\PHYSICALDRIVE1 --bare
wsl --mount \\.\PHYSICALDRIVE2 --bare

Write-Host "[SUCCESS] Bare physical disks attached to WSL2. Accessing via /dev/sdb and /dev/sdc." -ForegroundColor Green
```

---
**Navigation:** [Overview](00_Overview_and_Architecture.md) ∙ [Ch 1: Hardware Topology](01_Hardware_Topology_and_PCIe_Optimization.md) ∙ [Ch 2: Host OS & Boot](02_Host_OS_Setup_fstab_and_Boot_Customization.md) ∙ [Ch 3: WSL2 Mounting]() ∙ [Ch 4: AI Software Stack](04_Sovereign_Software_Stack_and_Cross_OS_AI.md) ∙ [Ch 5: Benchmarks & Tuning](05_Systems_Benchmarking_CPU_GPU_Tuning_and_OpenLinkHub.md) ∙ [Ch 6: Session State](06_Harness_State_Preservation_and_Backups.md) ∙ [Ch 7: Obsidian Vault](07_Obsidian_Knowledge_Management_and_Git_Sync.md) ∙ [Ch 8: Zero Trust & Biometrics](08_Cryptographic_Sovereignty_Zero_Trust_and_Biometrics.md) ∙ [Ch 9: Mobile Edge NPU](09_Mobile_Edge_Client_Intel_NPU_Integration.md)
