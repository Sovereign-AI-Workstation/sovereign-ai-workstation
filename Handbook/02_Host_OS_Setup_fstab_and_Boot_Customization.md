---
title: "02 Host OS Setup fstab and Boot Customization"
type: workstation-handbook
tags: [fstab, kubuntu, windows11, plymouth, grub, dual-boot]
---

# Chapter 2: Host OS Setup, Static fstab, & Boot Customization

## 1. Physical Storage Partitioning & Mount Matrix

| Physical Hardware / Slot | Partition / Mount Point | File System | Size & Role |
| :--- | :--- | :--- | :--- |
| **WD_BLACK SN7100 2TB NVMe** *(Native M.2_1 CPU)* | `/media/windows` | **NTFS** | **2 TB** (Dedicated 100% to Windows 11 Pro). |
| **Samsung 860 EVO 1TB SSD** *(SATA Port 1)* | Partition 1: `/boot/efi`<br>Partition 2: `/`<br>Partition 3: `/srv/datalake` | **VFAT**<br>**Ext4**<br>**Ext4** | **300 MB** (Isolated GRUB EFI Boot)<br>**150 GB** (Kubuntu 26.04 Host OS Root)<br>**781 GB** (Raw staging data lake) |
| **Crucial BX500 120GB SSD** *(SATA Port 3)* | `/var/lib/containers` | **Ext4** | **120 GB** (Rootless Podman container storage). |
| **Crucial BX500 120GB SSD** *(SATA Port 5)* | `none` (Swap) | **Swap** | **120 GB** (High-priority swap `pri=10`). |
| **Samsung 970 EVO Plus 1TB NVMe** *(Native M.2_2 Chipset)* | `/srv/projects` | **Ext4** | **1 TB** (Workspaces, Git, Obsidian, and `/srv/projects/models`). |
| **Samsung 970 EVO 256GB NVMe** *(Thermaltake Riser in PCI_E3)* | `/var/lib/lancedb` | **Ext4** | **256 GB** (Dedicated LanceDB vector database). |
| **WDC 2TB HDD** *(SATA Port 4)* | `/srv/corpora` | **NTFS3** | **2 TB** (Cold corpora archive & offline text dumps). |
| **Toshiba 1TB HDD** *(SATA Port 6)* | `/var/backups` | **Ext4** | **1 TB** (Timeshift system snapshots & DB state backups). |

## 2. Production Static `/etc/fstab` File

```text
# /etc/fstab: Sovereign Workstation Static File System Information
#
# ==============================================================================
# SYSTEM CORE & HOST OS (Samsung 860 EVO 1TB SATA SSD - SATA Port 1)
# ==============================================================================
UUID=860-EVO-ROOT-UUID                      /                      ext4      noatime,errors=remount-ro                                   0      1
UUID=860-EVO-EFI-UUID                       /boot/efi              vfat      umask=0077                                                  0      1
UUID=860-EVO-DATALAKE-UUID                  /srv/datalake          ext4      defaults,noatime,commit=60,nofail                           0      2

# ==============================================================================
# CONTAINER SANDBOX & SYSTEM SWAP (Dedicated SATA SSDs)
# ==============================================================================
UUID=CRUCIAL-CONTAINERS-UUID                /var/lib/containers    ext4      defaults,noatime,nofail                                     0      2
UUID=CRUCIAL-SWAP-UUID                      none                   swap      sw,pri=10                                                   0      0

# ==============================================================================
# SOVEREIGN AI DATA & SERVICES (FHS Compliant NVMe Array)
# ==============================================================================
UUID=970-EVO-PLUS-PROJECTS-UUID             /srv/projects          ext4      defaults,noatime,nofail                                     0      2
UUID=970-EVO-LANCEDB-UUID                   /var/lib/lancedb       ext4      defaults,noatime,nofail                                     0      2

# ==============================================================================
# SYSTEM BACKUPS & ON-DEMAND WINDOWS ACCESS
# ==============================================================================
UUID=WDC-2TB-CORPORA-UUID                   /srv/corpora           ntfs3     defaults,noatime,uid=1000,gid=1000,fmask=0113,dmask=0002,nofail,x-systemd.device-timeout=15 0 2
UUID=TOSHIBA-1TB-BACKUP-UUID                /var/backups           ext4      defaults,noatime,nofail,x-systemd.device-timeout=15         0      2
UUID=SN7100-WINDOWS-UUID                    /media/windows         ntfs3     noauto,user,ro,uid=1000,gid=1000,exec,nofail                0      0
```

## 3. Boot Splash and GRUB Background

The boot theme is maintained as code in `src/plymouth/` ([sovereign-boot README](../src/workstation-init/README.md), [change record](../src/plymouth/CHANGE_RECORD.md)). It is not embedded here, so that the chapter and the scripts cannot drift apart. The inline `install_custom_plymouth-v2.sh` (`sovereign-ultrawide`) that used to be in this section is superseded.

- **What it installs:** the full-screen Nuka-Cola Quantum wallpaper (21:9 or 16:9, chosen at boot), a rotating spinner, and optionally the same art as the GRUB menu background.
- **Theme selection:** `/etc/plymouth/plymouthd.conf` `Theme=` overrides the `default.plymouth` alternative. The installer sets both.
- **Resolution:** `GRUB_GFXMODE="<native>,auto"` and `GRUB_GFXPAYLOAD_LINUX="keep"`. Plymouth's resolution comes from amdgpu KMS in the initrd, which `prepare_boot_graphics.sh` checks.
- **Esc** shows the boot log (plymouthd's details view).
- **Status:** deployed on `quantum` 24 Sep 2026 with `--grub-bg theme/background-wide.png --quiet-boot`, so the kernel command line is now `splash quiet loglevel=3 vt.global_cursor_default=0`.

---
**Navigation:** [Overview](00_Overview_and_Architecture.md) ∙ [Ch 1: Hardware Topology](01_Hardware_Topology_and_PCIe_Optimization.md) ∙ [Ch 2: Host OS & Boot]() ∙ [Ch 3: WSL2 Mounting](03_Windows_and_WSL2_Physical_Drive_Mounting.md) ∙ [Ch 4: AI Software Stack](04_Sovereign_Software_Stack_and_Cross_OS_AI.md) ∙ [Ch 5: Benchmarks & Tuning](05_Systems_Benchmarking_CPU_GPU_Tuning_and_OpenLinkHub.md) ∙ [Ch 6: Session State](06_Harness_State_Preservation_and_Backups.md) ∙ [Ch 7: Obsidian Vault](07_Obsidian_Knowledge_Management_and_Git_Sync.md) ∙ [Ch 8: Zero Trust & Biometrics](08_Cryptographic_Sovereignty_Zero_Trust_and_Biometrics.md) ∙ [Ch 9: Mobile Edge NPU](09_Mobile_Edge_Client_Intel_NPU_Integration.md)
