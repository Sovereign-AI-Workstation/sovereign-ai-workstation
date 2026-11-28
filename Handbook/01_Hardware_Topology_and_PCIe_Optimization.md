---
title: "01 Hardware Topology and PCIe Optimization"
type: workstation-handbook
tags: [pcie, topology, hardware, rx7900xtx, riser-cable, cooling]
---

# Chapter 1: Hardware Topology & PCIe Optimization

## 1. Physical Component Inventory

* **Motherboard:** MSI MAG X570 Tomahawk WiFi (AM4, PCIe 4.0).
* **CPU:** AMD Ryzen 9 5900X (12 Cores / 24 Threads).
* **GPU:** XFX Mercury AMD Radeon RX 7900 XTX 24GB GDDR6 (3.5-slot triple-fan).
* **RAM:** 64GB DDR4-3200 CL16 (2 x 32GB Dual-Channel).
* **Power Supply:** CORSAIR HX1200i (1200W 80+ Platinum, PCIe dedicated rails).
* **Case:** Fractal Design Define R6 (Open Layout Conversion).
* **PCIe Riser Cable:** **Thermaltake AC-071-CO1OTN-C1** (PCIe 4.0 x16 Flexible Riser Cable, 200mm, EMI Shielded).

## 2. Physical PCIe Lane Allocation & Bus Contention Matrix

| Motherboard Slot / Socket | Installed Component | PCIe Link Speed / Width | Bandwidth Source | Performance Impact & Architecture Notes |
| :--- | :--- | :--- | :--- | :--- |
| **`PCI_E1`** | **XFX RX 7900 XTX 24G** | **PCIe 4.0 x16** (Full) | **Native CPU** | **Unthrottled 31.5 GB/s.** Dedicated GPU slot running at full x16 speed for maximum prompt prefill and VRAM throughput. |
| **`PCI_E2`** | **`[EMPTY]`** | Unused | Native CPU | **Completely empty.** Leaving `PCI_E2` unpopulated prevents motherboard bifurcation from splitting `PCI_E1` into x8/x8. |
| **`PCI_E3`** | **Thermaltake AC-071-CO1OTN-C1 Riser** ➔ M.2 NVMe Adapter Card | **PCIe 4.0 x4** | **X570 Chipset** | **Chipset-linked 8.0 GB/s.** The flexible 200mm x16 riser connects to `PCI_E3` (wired x4) and relocates the NVMe adapter card away from the 3.5-slot GPU, eliminating thermal interference without splitting GPU lanes. |
| **Native `M.2_1`** | **WD_BLACK SN7100 2TB NVMe** | **PCIe 4.0 x4** | **Native CPU** | Direct-to-CPU 7,000 MB/s link. Dedicated 100% to Windows 11 Pro host OS. |
| **Native `M.2_2`** | **Samsung 970 EVO Plus 1TB NVMe** | **PCIe 3.0 x4** | **X570 Chipset** | Chipset-linked 3,500 MB/s link. Single Ext4 volume `/srv/projects` for workspaces, Git, Obsidian, and `/srv/projects/models`. |

## 3. Thermal Architecture & Airflow Dynamics

```
                            TOP EXHAUST
                      [ 3x CORSAIR RX140 Fans ]
                                 ▲
                                 │
   FRONT INTAKE                  │                REAR EXHAUST
[ Corsair TITAN 360 RX ] ──► [ RX 7900 XTX ] ──► [ 1x RX140 Fan ]
[ 360mm Rad + 3x Fans  ]         ▲
                                 │
                          BOTTOM INTAKE
                     [ 1x RX140 MAX Thick Fan ]
```

* **Front Intake:** Corsair TITAN 360 RX AIO radiator with 3x 120mm RX fans supplying cool air over CPU and M.2_1.
* **Bottom Intake:** 1x CORSAIR RX140 MAX (30mm thick) supplying direct positive pressure air to GPU.
* **Top Exhaust:** 3x CORSAIR RX140 fans expelling ambient heat.
* **Rear Exhaust:** 1x CORSAIR RX140 fan exhausting VRM heat.

---
**Navigation:** [Overview](00_Overview_and_Architecture.md) ∙ [Ch 1: Hardware Topology]() ∙ [Ch 2: Host OS & Boot](02_Host_OS_Setup_fstab_and_Boot_Customization.md) ∙ [Ch 3: WSL2 Mounting](03_Windows_and_WSL2_Physical_Drive_Mounting.md) ∙ [Ch 4: AI Software Stack](04_Sovereign_Software_Stack_and_Cross_OS_AI.md) ∙ [Ch 5: Benchmarks & Tuning](05_Systems_Benchmarking_CPU_GPU_Tuning_and_OpenLinkHub.md) ∙ [Ch 6: Session State](06_Harness_State_Preservation_and_Backups.md) ∙ [Ch 7: Obsidian Vault](07_Obsidian_Knowledge_Management_and_Git_Sync.md) ∙ [Ch 8: Zero Trust & Biometrics](08_Cryptographic_Sovereignty_Zero_Trust_and_Biometrics.md) ∙ [Ch 9: Mobile Edge NPU](09_Mobile_Edge_Client_Intel_NPU_Integration.md)
