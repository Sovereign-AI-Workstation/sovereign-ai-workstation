```mermaid
graph TB
    subgraph HW["HARDWARE & BUS PLATFORM (MSI MAG X570 Tomahawk WiFi + AMD Ryzen 9 5900X)"]
        CPU["AMD Ryzen 9 5900X CPU<br/>(24 PCIe 4.0 Lanes)"]
        GPU["XFX Mercury RX 7900 XTX GPU<br/>(24GB VRAM)"]
        CHIPSET["AMD X570 Chipset"]

        %% Hardware Buses
        CPU -- "PCIe 4.0 x16 (31.5 GB/s)" --> GPU
        CPU -- "PCIe 4.0 x4 Direct" --> M2_1_DRIVE["WD_BLACK SN7100 2TB NVMe<br/>(M2_1 Socket)"]
        CPU -- "PCIe 4.0 x4 Interconnect" --> CHIPSET

        CHIPSET -- "PCIe 3.0 x4" --> M2_2_DRIVE["Samsung 970 EVO Plus 1TB NVMe<br/>(M2_2 Socket)"]
        CHIPSET -- "PCIe 3.0 x4" --> PCIE3_DRIVE["Samsung 970 EVO 256GB NVMe<br/>(PCI_E3 GRAUGEAR Adapter)"]
        CHIPSET -- "SATA III 6Gbps (Port 1)" --> SATA1_DRIVE["Samsung 860 EVO 1TB SATA SSD"]
        CHIPSET -- "SATA III 6Gbps (Port 3)" --> SATA3_DRIVE["Crucial BX500 120GB SATA SSD (A)"]
        CHIPSET -- "SATA III 6Gbps (Port 4)" --> SATA4_DRIVE["WDC 2TB HDD (Cold Corpora)"]
        CHIPSET -- "SATA III 6Gbps (Port 5)" --> SATA5_DRIVE["Crucial BX500 120GB SATA SSD (B - Swap)"]
        CHIPSET -- "SATA III 6Gbps (Port 6)" --> SATA6_DRIVE["Toshiba 1TB HDD (System Backups)"]
    end

    subgraph L1["LAYER 1: HOST OS BARE-METAL (Kubuntu 26.04 LTS / Linux Kernel 6.x)"]
        ROCM["ROCm 7.2.x HIP Runtime Engine"]
        OLLAMA["Ollama Engine<br/>(ollama.service - 127.0.0.1:11434)"]
        LMSTUDIO["LM Studio Engine<br/>(lmstudio.service - 127.0.0.1:1234)"]
        COMFY["ComfyUI Server<br/>(comfyui.service - 127.0.0.1:8188)"]
        CADDY["Caddy Reverse Proxy<br/>(caddy.service - Ports 8443 / 443)"]
        STEPCA["step-ca ACME PKI Server<br/>(step-ca.service)"]

        ROCM -- "Kernel Driver (/dev/kfd, /dev/dri)" --> GPU
        OLLAMA -- "HIP API / VRAM Allocation" --> ROCM
        LMSTUDIO -- "ROCm Acceleration" --> ROCM
        COMFY -- "PyTorch ROCm Backend" --> ROCM

        OLLAMA -- "Ext4 Model Storage (/var/lib/ollama)" --> SATA1_DRIVE
        CADDY -- "ACME Cert Auto-Renewal" --> STEPCA
        CADDY -- "mTLS Reverse Proxy" --> OLLAMA
        CADDY -- "mTLS Reverse Proxy" --> LMSTUDIO
    end

    subgraph L2["LAYER 2: CONTAINER SANDBOX (Rootless Podman / Hardened)"]
        PODMAN["Podman Container Engine<br/>(Graphroot: /var/lib/containers)"]
        OPENCLAW["OpenClaw Action Gateway<br/>(openclaw.service - Port 1234)"]
        PRESIDIO["MS Presidio & Databunker<br/>(PII Anonymization Service)"]
        DIAGRAMS["Structurizr Lite & Kroki<br/>(C4 & Graph Rendering)"]

        PODMAN -- "Physical Storage" --> SATA3_DRIVE
        OPENCLAW -- "Runs inside Podman Sandbox" --> PODMAN
        PRESIDIO -- "Runs inside Podman Sandbox" --> PODMAN
        DIAGRAMS -- "Runs inside Podman Sandbox" --> PODMAN

        OPENCLAW -- "REST API (127.0.0.1:11434)" --> OLLAMA
        OPENCLAW -- "REST API (127.0.0.1:1234)" --> LMSTUDIO
    end

    subgraph SEC["SECURITY & GOVERNANCE ENFORCEMENT PERIMETER"]
        TETRAGON["eBPF Tetragon<br/>(Kernel Runtime Tracing)"]
        APPARMOR["AppArmor Profile<br/>(openclaw-apparmor-profile)"]
        OPA["OPA Gatekeeper / Rego<br/>(Policy Enforcement)"]

        TETRAGON -- "eBPF Syscall Tracing" --> ROCM
        TETRAGON -- "eBPF Socket Tracing" --> PODMAN
        APPARMOR -- "Restricts Capabilities & Exec" --> OPENCLAW
        OPA -- "Validates Container Specs" --> PODMAN
    end

    subgraph L3["LAYER 3: DUAL-BOOT WINDOWS 11 & WSL2 INTEGRATION"]
        WIN11["Windows 11 Pro Host OS<br/>(Primary Drive C:\)"]
        WSL2["WSL2 Virtual Machine<br/>(Image: C:\Users\operator\WSL)"]
        SCSI["Raw SCSI Block Passthrough<br/>(wsl --mount \\.\PHYSICALDRIVE1)"]

        WIN11 -- "Host OS Boot" --> M2_1_DRIVE
        WSL2 -- "Virtual Disk (.vhdx)" --> M2_1_DRIVE
        SCSI -- "Passes Raw Ext4 (/mnt/physical_kubuntu)" --> SATA1_DRIVE
        WSL2 -- "Accesses Bare-Metal Files" --> SCSI
    end

    subgraph L4["LAYER 4: USER-SPACE IDE & KNOWLEDGE LAYER"]
        VSCODE["VS Code + Continue.dev"]
        ANYTHING["AnythingLLM Workspace"]
        LANCEDB["LanceDB Vector Engine<br/>(/var/lib/lancedb)"]
        OBSIDIAN["Obsidian Vaults (second-brain)<br/>(/srv/projects/second-brain)"]
        GITSYNC["ai-obsidian-sync<br/>(Automated Git Loop)"]

        VSCODE -- "HTTP REST (127.0.0.1:11434)" --> OLLAMA
        ANYTHING -- "Embedded RAG Queries" --> LANCEDB
        ANYTHING -- "HTTP REST (127.0.0.1:1234)" --> LMSTUDIO

        LANCEDB -- "Physical Ext4 Reads/Writes" --> PCIE3_DRIVE
        OBSIDIAN -- "NTFS Shared Cross-OS Storage" --> M2_2_DRIVE
        GITSYNC -- "Git Commits / Backups" --> OBSIDIAN
        PRESIDIO -- "Tokenizes Prompts before Outbound SaaS" --> ANYTHING
    end
```
