# Architectural Overview 


To help you visualize the system immediately, here is the complete systems-administration mapping of your sovereign software ecosystem, grouped strictly by where each component runs.

## As-Is SaaS Overview

![AI_Workflow_Operating_Model](../Infographics/AI_Workflow_Operating_Model.png)

## To-Be Hybrid Sovereign Overview

![Sovereign-First_Hybrid_AI_Model](../Infographics/Sovereign-First_Hybrid_AI_Model.png)

---

## The Sovereign AI Workstation: Runtime Architecture

```plain
+================================================================================================================+
|                                        SOVEREIGN LOCAL AI WORKSTATION                                          |
+================================================================================================================+
  [ WINDOWS 11 HOST OS ]                                                 [ KUBUNTU 26.04 HOST OS ]
  (Dual-Boot Storage & Client Tier)                                      (Bare-Metal Compute & Ingress Host)
  +-------------------------------------+                                +-------------------------------------+
  | * Windows Host Space:               |                                | * Bare-Metal System Daemons:        |
  |   - Windows 11 OS                   |                                |   - Ollama (Inference Engine)       |
  |   - OneDrive Offline Cache          |                                |   - LM Studio (GGUF Model Host)     |
  |                                     |                                |   - Caddy (Secure Reverse Ingress)  |
  | * Virtualization Sandbox (WSL2):    |                                |   - step-ca (Private Local CA)      |
  |   - Guest Ubuntu Kernel             |                                |   - OpenClaw (Autonomous Agent)     |
  |   - Raw ext4 SCSI Drive Mounts      |                                |   - adr-tools (ADR CLI Helper)      |
  |   - .wslconfig Performance Caps     |                                |   - ComfyUI (Flux Graphics Node)    |
  +-------------------------------------+                                |                                     |
                     │                                                   | * Hardware Acceleration Drivers:    |
                     │ SCSI Passthrough                                  |   - AMD ROCm 7.2.x HIP SDK          |
                     ▼                                                   |   - rocm-smi Kernel Driver Core     |
  +-------------------------------------+                                +-------------------------------------+
  | [ VS CODE & WORKSPACE USER SPACE ]  |                                                   │
  | (Local Development & RAG Execution) |                                                   │ Write Redirects
  |                                     |                                                   ▼
  | * IDE Copilot Plane:                |                                +-------------------------------------+
  |   - VS Code / JetBrains IDE         |                                | [ CONTAINER SANDBOX ]               |
  |   - Continue.dev Extension          |                                | (Rootless Podman Runtime Layer)     |
  |   - Graphify Repository Parser      |                                |                                     |
  |                                     |                                | * Temporary Drive Sandbox:          |
  | * Workspace Knowledge Ingestion:    |                                |   - /var/lib/containers/sandbox/    |
  |   - AnythingLLM Desktop App         |                                |                                     |
  |   - Embedded LanceDB Vector DB      |                                | * Local Security & Privacy:         |
  +-------------------------------------+                                |   - Microsoft Presidio Containers   |
                     │                                                   |   - Databunker PHI/PII Vault        |
                     │ Local Encrypted HTTPS Requests                    |   - Cossack Labs Acra DB Proxy      |
                     ▼                                                   |                                     |
  +----------------------------------------------------------------------+ * Plain-Text Modeling Stack:        |
  |                     [ SECURE NETWORK TRANSPORT INTERCONNECT ]        |   - Structurizr Lite C4 Engine      |
  |           Caddy (TLS 1.3) <===== mTLS Certificates =====> step-ca    |   - Kroki Offline SVG Renderer      |
  +----------------------------------------------------------------------+   - Niolesk Visual Playground       |
                                                                         +-------------------------------------+
```

---

### Execution Group Breakdown

#### 1. Bare-Metal Host OS Layer (Kubuntu 26.04)

This layer has direct, bare-metal access to your physical hardware. It is dedicated to running resource-heavy model engines and system-level security brokers:

- **AMD ROCm 7.2.x & `rocm-smi`:** The foundation driver layer that translates model computations directly into your RX 7900 XTX's 24 GB memory pool.
- **Ollama & LM Studio:** Running bare-metal under unprivileged users with strict systemd resource locks to maximize execution speed.
- **Caddy & `step-ca`:** Your localized perimeter defense, enforcing TLS 1.3 and machine-to-machine mutual TLS (mTLS) over local ports.
- **OpenClaw:** Your background action service running under a custom kernel AppArmor profile to restrict command scopes.
- **ComfyUI:** Running as a local service to render visual concept designs offline utilizing Flux.1-dev-GGUF weights.

#### 2. Isolated Container Sandbox Layer (Rootless Podman)

This layer isolates stateless utilities and architectural visualization services, writing exclusively to your dedicated **Crucial SATA SSD storage sandbox (`/var/lib/containers/sandbox/`)** to preserve your main NVMe's lifespan:

- **Microsoft Presidio (Analyzer & Anonymizer):** Stateless Docker microservices that scrub PII from files and prompt streams.
- **Databunker:** A secure localized Go-based vault that isolates master API credentials and database access keys.
- **Cossack Labs Acra:** An active cryptographic security proxy that provides field-level encryption for local storage records.
- **Structurizr Lite, Kroki, & Niolesk:** A local, fully-offline code-first software architecture model and vector diagram compiler.

#### 3. VS Code & Desktop Workspace (User Space)

This is your interactive daily environment where you develop code, research files, and manage your private second brain:

- **VS Code & Continue.dev:** Your local developer IDE copilot, routing inline completions to uncompromised local models.
- **Graphify:** An on-device AST-based repository parser that compiles file dependency structures.
- **AnythingLLM & LanceDB:** Your document-centric RAG manager, writing vector indexing tables directly onto your chipset-linked Samsung 970 EVO Plus SSD (`/var/lib/lancedb`).

#### 4. Dual-Boot & Virtualization Client Layer (Windows 11 & WSL 2)

This environment handles your primary non-development activities and shares data back to your Linux volume:

- **Windows 11:** Restricted strictly to office suites, AAA gaming, and your local offline OneDrive cache.
- **WSL 2:** Passes your physical Kubuntu boot drive directly into Windows as a raw SCSI block device to provide quick administrative access, running under strict resource limits (`memory=8GB`) and with Windows virtual swap completely disabled to protect your WD_BLACK NVMe.

---

The infographic provides a highly stylized, modular, and professional visual mapping of these blocks to serve as your ultimate reference map!

---

illustrates the logical boundaries, secure network channels (mTLS), and direct hardware acceleration paths of your Sovereign AI Workstation.

You can paste this code directly into your Obsidian notes, and the built-in Mermaid engine will render it as an interactive visual diagram!

---

### Sovereign AI Workstation: C 4 Container Diagram (Mermaid)

```mermaid
flowchart TB
    %% Styling Classes
    classDef userStyle fill:#114B79,stroke:#0A2F4C,color:#FFFFFF,stroke-width:2px;
    classDef boundaryStyle fill:#F4F6F9,stroke:#9EADBA,stroke-width:2px,stroke-dasharray: 5 5,color:#333333;
    classDef containerStyle fill:#1F77B4,stroke:#114B79,color:#FFFFFF,stroke-width:2px;
    classDef secureContainer fill:#2CA02C,stroke:#1E6F1E,color:#FFFFFF,stroke-width:2px;
    classDef dbStyle fill:#FF7F0E,stroke:#B2590A,color:#FFFFFF,stroke-width:2px;
    classDef hwStyle fill:#D62728,stroke:#931B1B,color:#FFFFFF,stroke-width:2px;

    %% 1. User Layer
    User((Developer / AI Engineer)):::userStyle

    %% 2. User Space & Client Apps Boundary
    subgraph UserSpace ["System Boundary: User Workspace & IDE Extensions"]
        vscode["VS Code & Continue.dev<br>(Local Developer Copilot)"]:::containerStyle
        anyllm["AnythingLLM Workspace<br>(Document RAG Desktop App)"]:::containerStyle
        graphify["Graphify Parser<br>(Local AST Code Graph Generator)"]:::containerStyle
        lancedb[("LanceDB Vector DB<br>(Embedded RAG Storage)")]:::dbStyle
    end
    class UserSpace boundaryStyle;

    %% 3. Bare-Metal Daemons Boundary (Kubuntu Host)
    subgraph HostDaemons ["System Boundary: Bare-Metal Kubuntu 26.04 OS"]
        caddy["Caddy Reverse Ingress Proxy<br>(Port 443 / TLS 1.3 / mTLS Filter)"]:::secureContainer
        stepca["step-ca Certificate Authority<br>(Private Offline PKI / ACME CA)"]:::secureContainer
        ollama["Ollama Daemon<br>(Native C++ Inference Host)"]:::containerStyle
        comfyui["ComfyUI Server<br>(Flux.1 Concept Art Generator)"]:::containerStyle
        openclaw["OpenClaw Service<br>(Autonomous Directory Agent)"]:::containerStyle

        %% Physical GPU Accelerator
        gpu[("AMD Radeon RX 7900 XTX<br>(24GB GDDR6 VRAM / ROCm 7.2 HIP)")]:::hwStyle
    end
    class HostDaemons boundaryStyle;

    %% 4. Container Sandbox Boundary (Rootless Podman)
    subgraph PodmanSandbox ["System Boundary: Container Sandbox (Rootless Podman)"]
        presidio["Microsoft Presidio<br>(Stateless PII Redaction API)"]:::secureContainer
        databunker["Databunker Pro<br>(PII Storage & Key Vault)"]:::secureContainer
        acra["Cossack Labs Acra<br>(Field-Level Cryptographic Proxy)"]:::secureContainer
        structurizr["Structurizr Lite<br>(C4 Model DSL Engine)"]:::containerStyle
        kroki["Kroki Vector Engine<br>(Offline SVG Generator)"]:::containerStyle
    end
    class PodmanSandbox boundaryStyle;

    %% 5. Dual-Boot Host Boundary (Windows 11 Client)
    subgraph WindowsHost ["System Boundary: Dual-Boot Client Environment"]
        win11["Windows 11 OS<br>(Primary Gaming / AAA Workloads)"]:::containerStyle
        onedrive[("OneDrive Local Cache<br>(Offline Active Files)")]:::dbStyle
        wsl["WSL2 Engine<br>(Capped: 8GB RAM / No Swap)"]:::containerStyle
    end
    class WindowsHost boundaryStyle;

    %% --- Interaction and Networking Edges ---

    %% User Inputs
    User -->|Develops Code & Prompts| vscode
    User -->|Queries Personal Vault| anyllm
    User -->|Launches Architecture Model| structurizr
    User -->|Dual-Boots on BIOS Restart| win11

    %% Local Ingress and Workspace Routing
    vscode -->|1. IDE Autocompletes| caddy
    vscode -->|Analyzes Code Base| graphify
    anyllm -->|2. RAG Prompt Queries| caddy
    anyllm -->|Indexes / Retrieves Vectors| lancedb
    openclaw -->|3. Autonomous Actions| caddy
    openclaw -->|Monitors & Writes| vscode

    %% Zero-Trust Perimeter (mTLS validation)
    caddy <-->|Mutual TLS Handshake| stepca

    %% Reverse Proxy Backend Routing
    caddy -->|Proxy to Native Socket| ollama
    caddy -->|Proxy to Web UI| comfyui
    caddy -->|Proxy to Sandboxed Port| presidio
    caddy -->|Proxy to Storage Port| databunker

    %% Containerized Cryptography & Diagramming
    presidio -->|Scrub & Log PII| databunker
    databunker <-->|Encrypt/Decrypt Fields| acra
    structurizr -->|Compiles PlantUML/Mermaid| kroki

    %% Bare-Metal GPU Compute
    ollama <-->|Direct ROCm Driver Kernels| gpu
    comfyui <-->|VRAM Allocation & Prefill| gpu

    %% Windows/WSL2 File Integration
    win11 -->|Virtualizes Guest VM| wsl
    wsl -->|mountpoint: /srv/projects| anyllm
    onedrive -->|Provides Local Data Source| anyllm
```

---

### Key Architectural Features Represented in This C 4 Model:

1. **The mTLS Perimeter (Green Components):**
   - Your local **Caddy** instance intercepts all incoming HTTPS traffic. It performs a mutual TLS handshake, verifying and trusting certificates issued on boot by your private, offline **`step-ca`** authority. Unauthenticated local processes cannot bypass this block to exploit Ollama or Presidio.
2. **The Compute-vs-State Segregation:**
   - **Inference engines (Ollama/ComfyUI)** and **hardware drivers (ROCm/GPU)** are run directly on the host's bare metal to minimize PCIe latency overhead.
   - **Stateless microservices (Presidio/Kroki)** and **data protection tools (Databunker/Acra)** are jailed inside rootless containers to limit lateral security escalations.
3. **Physical Drive Protection:**
   - The container storage graphroot is redirected entirely to your dedicated SATA SSD sandbox, shielding your high-speed operating system and database NVMe drives from aggressive container write cycles.

---
