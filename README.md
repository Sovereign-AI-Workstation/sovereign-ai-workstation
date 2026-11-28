# Sovereign AI Workstation

The design, build manual, code, and critical review for a bare-metal AI workstation that keeps private work local and uses frontier cloud models on purpose.

This is a personal lab, published as a reference. It is one person's machine, not a product. Parts of it are tested, parts are not, and the [architecture review](Review/Sovereign%20Local%20AI%20Workstation%20-%20Architecture%20Review.md) says which.

## Two theses

**1. Sovereignty is a storage and boundary problem before it is a model problem.**
Most of the work here is systems administration, not prompt craft: PCIe lane allocation on an X470 board, mapping workloads to disks, a dual boot where Windows never touches the Linux disks, and a private CA with mTLS that turns "localhost" into an actual perimeter.

**2. The target is hybrid, not decoupled.**
This started as a programme to replace SaaS AI. That was the wrong goal. A 32B model at Q4 with an 8k context window is good for private, bulk, and repetitive work. It is not a substitute for frontier reasoning. So the local stack serves privacy and throughput, the cloud models serve altitude, and the gateway, tokenizer, and mTLS mesh exist to make that split enforceable.

## How it works

```mermaid
flowchart LR
  U[Editor, agents, apps] -->|mTLS| C[Caddy<br/>client certificates from step-ca]
  C --> G[Local AI gateway]
  G -->|private and bulk work| L[Ollama / LM Studio<br/>RX 7900 XTX, ROCm]
  G -->|work that needs altitude| H[llm-hasher<br/>Presidio + tokenization]
  H -->|tokens, not data| F[Frontier cloud model]
  F --> H
  H -->|detokenize before write| G
```

Four execution layers:

1. **Bare-metal Kubuntu.** ROCm, Ollama, LM Studio, Caddy, `step-ca`. Direct GPU access, no virtualization tax.
2. **Rootless Podman sandbox.** Presidio, Databunker, Structurizr Lite, Kroki. Container storage on its own SSD to spare the NVMe write budget.
3. **User space.** VS Code with Continue.dev, AnythingLLM with LanceDB.
4. **Windows 11 and WSL2.** Gaming and Office. WSL is memory-capped. Which Linux disks WSL may attach is an open decision: the original design attached whole disks, and the [replacement script](src/wsl-mount/) attaches nothing until that policy is recorded.

The boundary: Caddy terminates TLS 1.3 and requires client certificates for sensitive endpoints. Presidio finds PII and secrets, and `llm-hasher` replaces them with format-preserving tokens before anything reaches a cloud model. AppArmor confines the agents at the kernel.

## Where to start

| If you want | Read |
| :-- | :-- |
| The system in ten minutes | [Architectural Overview](Architecture/Architectural%20Overview.md), then [Software Architecture](Specification/Sovereign%20Local%20AI%20Workstation%20Software%20Architecture.md) |
| To judge it before trusting it | [Architecture Review](Review/Sovereign%20Local%20AI%20Workstation%20-%20Architecture%20Review.md) and the [Risk Register](Architecture/Risk%20Register.md) |
| To build something similar | The [Handbook](Handbook/00_Overview_and_Architecture.md), chapters 00 to 09 |
| The formal models | [C4 Model](Architecture/C4%20Model.md), [Use Cases](Architecture/Use%20Case.md), [ADRs](Architecture/) |
| The code | [`src/`](src/) |
| The hardware | [Platform Specification](Specification/Platform%20Specification.md) |

## What is in `src/`

| Component | What it does | Language |
| :-- | :-- | :-- |
| [`llm-hasher`](src/llm-hasher/) | Tokenization middleware: detects PII and secrets, swaps them for reversible tokens, restores them on the way back | Go |
| [`sovereign-ai-gateway`](src/sovereign-ai-gateway/) | Local AI gateway: routes between local and cloud models, applies the tokenization boundary | Go |
| [`sovereign-mcp-filesystem`](src/sovereign-mcp-filesystem/) | Sandboxed filesystem MCP server that detokenizes immediately before a write | TypeScript |
| [`ansible`](src/ansible/) | The machine as code: storage, PKI, Caddy, inference, the boundary stack, agents | Ansible |
| [`caddy`](src/caddy/), [`verify-caddy-mtls`](src/verify-caddy-mtls/) | The perimeter, and a script that checks it | Caddyfile, Bash |
| [`openclaw-apparmor-profile`](src/openclaw-apparmor-profile/) | Kernel confinement for an autonomous agent | AppArmor |
| [`compose`](src/compose/) | The rootless Podman stack | Compose |
| [`wsl-mount`](src/wsl-mount/), [`bluetooth-hid`](src/bluetooth-hid/), [`fstab`](src/fstab/) | Dual-boot and hardware plumbing | Bash, PowerShell |

## Known limits

Read the review before running anything. The main open points:

- **Loopback bypass.** Local model servers listening on `127.0.0.1` can be reached around the mTLS boundary. Not yet solved.
- **No written egress policy.** The rule for which data may go to which model is enforced in code but not yet written down as a classification policy.
- **Diagrams lag the code.** [C4 Model - Implementation Decisions](Architecture/C4%20Model%20-%20Implementation%20Decisions.md) records what the code does where the diagrams have not caught up.
- **Hardware-specific.** Storage layout, PCIe topology, and tuning are for one AMD board and one GPU. Treat them as a worked example, not a recipe.

## How this was made

I used AI tools to research and draft parts of this corpus: NotebookLM for early research and the infographics, Claude for code and review. Everything published here has been edited, and the review grades the corpus, including where the AI-drafted material was wrong. Citation markers from the research tool did not resolve to sources and have been removed; the [source register](Specification/Local%20AI%20Workstation%20Sources.md) lists what was read.

Machine-specific identifiers (disk serials, device addresses, volume UUIDs, local network ranges, user names) are replaced with placeholders. Links to private operator documents appear as plain text.

## Licence

- **Code** (everything in `src/`): [MIT](LICENSE).
- **Documentation, diagrams, and images** (everything else): [CC BY 4.0](LICENSE-docs).

Third-party names and products mentioned here belong to their owners.

---

Valdemar Lemche · [lemche.net](https://lemche.net) · [products.lemche.net](https://products.lemche.net)
