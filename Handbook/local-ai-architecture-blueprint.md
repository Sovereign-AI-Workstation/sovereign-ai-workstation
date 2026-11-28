# Local AI Architecture Blueprint: Optimizing Sovereignty, Data Verification, and Multi-Modal Workflows on AMD Hardware

To establish absolute data protection, infrastructure sovereignty, and operational independence, enterprise organizations must transition high-value cognitive workloads from commercial public clouds to secure, self-hosted environments [1, 2]. This report presents an expert-level systems architecture blueprint designed for Senior IT Architects and Specialists [3]. The target platform utilizes an existing AMD Zen 3 workstation coupled with a high-capacity consumer GPU, transforming consumer-grade components into an enterprise-grade local AI powerhouse capable of reliable document verification, high-fidelity visual generation, and sandboxed agentic automation [4, 5, 6].

---

## Hardware-Level Topology and Storage Ingestion Tuning

Transforming the consumer-grade Asus Prime X470-PRO mainboard and AMD Ryzen 9 5900X CPU into a sovereign inference platform requires a deep analysis of PCIe lane distribution, bus bottlenecks, and thermal limits [7, 8, 9].

### Physical PCIe Lane Allocation and Bus Contention Analysis

The Asus Prime X470-PRO relies on the AMD AM4 platform [7, 8]. While the Ryzen 9 5900X CPU provides 24 PCIe 4.0 lanes, the X470 chipset restricts the entire system to PCIe 3.0 signaling speeds [7, 10]. This means the maximum physical bus bandwidth of the primary graphics slot (PCIe_1) is capped at approximately $15.75 \text{ GB/s}$ in a PCIe 3.0 x16 configuration, compared to the $31.5 \text{ GB/s}$ of PCIe 4.0 x16.

This bus limitation is highly relevant during the prefill phase of large language model inference [11]. During prefill, the system processes the input prompt in parallel, which is compute-bound and requires high-speed Host-to-Device (H2D) transfers to populate the GPU's VRAM [4, 11].

Once prefill is complete, the subsequent token-generation (decoding) phase is bandwidth-bound, running directly within the GPU's internal $960 \text{ GB/s}$ GDDR6 memory bus, rendering the slower PCIe 3.0 motherboard bus irrelevant to active generation speeds [4, 11].

To maintain full PCIe 3.0 x16 bandwidth on the primary GPU slot, the system's seven physical drives must be arranged to avoid splitting the CPU lanes [10]. If the secondary physical PCIe 3.0 slot (PCIe_2) is populated, the CPU lanes automatically split into an x8/x8 configuration, dropping the GPU's H2D prefill transfer speeds to a mere $7.88 \text{ GB/s}$ [10, 12, 13].

To prevent this, the three NVMe SSDs and four SATA storage units must be routed through the motherboard's primary M.2 slot, chipset M.2 slot, and PCIe 2.0 expansion lines [7, 8, 10].

| Physical Drive Unit           | Intended Operational Role                     | Interface Standard | Physical Socket Location  | Bandwidth Origin               |
| :---------------------------- | :-------------------------------------------- | :----------------- | :------------------------ | :----------------------------- |
| **XFX RX 7900 XTX 24G GPU**   | Primary acceleration engine [11, 14]          | PCIe 3.0 x16       | PCIe_1 Slot (Primary)     | Direct CPU Lanes [10]          |
| **Samsung 970 EVO Plus 1TB**  | OS boot, active model store, vector DB [2]    | PCIe 3.0 x4        | M.2_1 Slot (Primary)      | Direct CPU Lanes [7, 8]        |
| **Samsung 970 EVO 256GB (A)** | Hot scratchpad, document ingestion cache [15] | PCIe 3.0 x2        | M.2_2 Slot (Secondary)    | Chipset Lanes [8, 10]          |
| **Samsung 970 EVO 256GB (B)** | Local workflow archives, model backup cache   | PCIe 2.0 x4        | PCIe_3 Slot (via Adapter) | Chipset Lanes (Shared) [7, 10] |
| **Samsung 860 EVO 1TB SSD**   | Warm data lake, local staging directory [16]  | SATA III (6 Gbps)  | SATA Port 1               | Chipset Controller [7, 8]      |
| **WDC WD20EARS 2TB HDD**      | High-volume raw text corpora backup           | SATA III (6 Gbps)  | SATA Port 2               | Chipset Controller [7, 8]      |
| **WDC WD5000AAKX 500GB HDD**  | Cold archive, diagnostic and logging store    | SATA III (6 Gbps)  | SATA Port 3               | Chipset Controller [7, 8]      |
| **WDC WD50002AALX 500GB HDD** | Snapshot backup, system image repository      | SATA III (6 Gbps)  | SATA Port 4               | Chipset Controller [7, 8]      |

Routing the third NVMe drive (Samsung 970 EVO 256GB B) into the physical PCIe_3 slot using a passive M.2-to-PCIe adapter card utilizes the X470 chipset's PCIe 2.0 x4 lanes [7, 10]. This design prevents the CPU from splitting lanes on the primary GPU slot [10].

Additionally, the Fractal Design Celsius S24 240mm liquid AIO cooler must be configured with aggressive curves via Fan Xpert 4 to ensure the Ryzen 9 5900X remains below thermal throttling limits during highly parallelized data-preparation tasks, such as raw text parsing, regex normalization, and semantic chunking [7, 15].

---

## High-Performance GPU Acceleration via ROCm 7.2.x

Running advanced, open-weights models on consumer Radeon hardware requires a robust configuration of AMD's ROCm (Radeon Open Compute) framework to maximize memory utilization and avoid execution errors [4, 14].

### The Software Evolution: ROCm Native (HIP) vs. Vulkan

With the release of ROCm 7.2.x, the Radeon RX 7900 XTX (operating on the Navi 31/gfx1100 architecture) is recognized natively by major machine learning frameworks [4, 5]. Historically, running local models on consumer Radeon hardware required setting the environment variable `HSA_OVERRIDE_GFX_VERSION=11.0.0` [5, 11].

Under ROCm 7.2.x, execution runtimes like `llama.cpp` and `vLLM` natively detect RDNA3 silicon directly [4, 11]. While Vulkan APIs offer a cross-platform alternative on Windows, they lack support for advanced batched scheduling and speculative decoding [17, 18].

For heavy IT architecture and analysis workloads, compiling execution runtimes using the native HIP (Heterogeneous-computing Interface for Portability) backend is critical, delivering a $30\%$ to $50\%$ throughput improvement over Vulkan [5, 11, 17, 19].

### VRAM Budget Mathematics and Context Window Calculations

Sustaining interactive generation rates requires keeping the active model weights, execution buffers, and Key-Value (KV) cache entirely within the GPU's physical memory [17, 20, 21]. Spilling layers over to system RAM via PCIe 3.0 causes throughput to collapse from over $30 \text{ tokens/second}$ to under $3 \text{ tokens/second}$ [12, 17, 21].

The total VRAM allocation ($V_{\text{total}}$) must be modeled using the following formulation [22]:

$$V_{\text{total}} = V_{\text{weights}} + V_{\text{kv\_cache}} + V_{\text{overhead}}$$

Where $V_{\text{overhead}}$ represents the runtime allocation for driver and system operations (modeled at a standard $1.5 \text{ GB}$ for headless Linux ROCm environments) [22]. The model weights ($V_{\text{weights}}$) and KV cache ($V_{\text{kv\_cache}}$) are defined by parameters, quantization bit-width, layer depth, and context sequence length [20, 22]:

$$V_{\text{weights}} = \frac{P \times B_{\text{weight}}}{8}$$

$$V_{\text{kv\_cache}} = \frac{2 \times N_{\text{layers}} \times N_{\text{heads\_kv}} \times D_{\text{head}} \times L_{\text{context}} \times B_{\text{element}}}{10^9}$$

Where $P$ is the parameter count in billions, $B_{\text{weight}}$ is the quantization precision in bits, $N_{\text{layers}}$ is the layer count, $N_{\text{heads\_kv}}$ is the key-value head count, $D_{\text{head}}$ is the head dimension, $L_{\text{context}}$ is the context sequence length, and $B_{\text{element}}$ is the precision representation (typically $2$ bytes for FP16 precision, or $1$ byte for FP8 quantized cache configurations) [22].

Applying this formulation to the active model architectures demonstrates the VRAM limits of the 24GB hardware buffer [22]:

| Model Architecture    | Parameter Count ($P$) | Quantization Level ($B_{\text{weight}}$) | Layer Count ($N_{\text{layers}}$) | KV Heads ($N_{\text{heads\_kv}}$) | Context Limit ($L_{\text{context}}$) | Weights ($V_{\text{weights}}$) | KV Cache ($V_{\text{kv\_cache}}$) | Total VRAM ($V_{\text{total}}$)   |
| :-------------------- | :-------------------- | :--------------------------------------- | :-------------------------------- | :-------------------------------- | :----------------------------------- | :----------------------------- | :-------------------------------- | :-------------------------------- |
| **Qwen 32B / R1-14B** | 32.8B                 | Q4_K_M (4.5-bit)                         | 64                                | 8                                 | 8,192 (8k)                           | 18.45 GB                       | 2.15 GB                           | **22.10 GB** (Stable) [22]        |
| **Qwen 32B / R1-14B** | 32.8B                 | Q4_K_M (4.5-bit)                         | 64                                | 8                                 | 32,768 (32k)                         | 18.45 GB                       | 8.59 GB                           | **28.54 GB** (Out of Memory) [22] |
| **Qwen 14B / R1-14B** | 14.8B                 | Q8_0 (8.5-bit)                           | 48                                | 8                                 | 16,384 (16k)                         | 15.72 GB                       | 3.22 GB                           | **20.45 GB** (Stable) [22]        |
| **Gemma 4 26B MoE**   | 25.2B                 | Q4_K_M (4.5-bit)                         | 30                                | 8                                 | 16,384 (16k)                         | 14.18 GB                       | 2.01 GB                           | **17.69 GB** (Stable) [22]        |

For 32B models, keeping the context window at 8k ensures stable local execution without spilling to system RAM [22]. If processing larger files requires context windows of 16k or higher, transitioning to 14B models at Q8_0 precision or utilizing the Gemma 4 26B MoE model provides the necessary memory headroom [22, 23].

---

## Model Selection for Architect-Grade Intelligence & Multimodality

To support senior IT specialists, local model selection must prioritize logical reasoning, technical diagram parsing, structural code generation, and concept visual generation [24, 25].

### Text Generation, Systems Engineering, and Logic Reasoning

For complex systems design, the local infrastructure uses a tiered execution strategy, matching tasks to model architectures optimized for logical precision [24]:

- **DeepSeek-R1-Distill-Qwen-32B**: This model is the primary reasoning engine for complex system analysis [26]. Trained using reinforcement learning traces from the 671B DeepSeek-R1 model on a Qwen2.5-32B base, it excels at step-by-step reasoning [29, 30]. It outputs detailed "thinking" blocks to solve complex logical problems and analyze network behavior [26, 29]. Running at Q4_K_M precision, it fits comfortably inside the RX 7900 XTX's 24GB VRAM, delivering a strong balance of reasoning quality and speed [22, 26].
- **Gemma 4 26B-A4B MoE**: Google’s sparse Mixture-of-Experts architecture is optimized for agentic operations and tool use [23, 25]. By activating only $3.8\text{B}$ parameters per forward pass, it provides high inference throughput while maintaining the logical precision of a $27\text{B}$-class model [23, 31]. It features a 256k context window and a permissive Apache 2.0 license, making it an excellent engine for local tool execution [23, 25, 32].
- **Qwen3-Coder-30B**: This model is built specifically for local software development and codebase analysis [28, 33]. It natively supports a 256k context window, allowing developers to load complete scripts or directory files to analyze class structures and perform refactoring [28, 33, 34].

### Multi-Modal Analysis and Text-to-Image Generation

For processing mixed-media files—such as system topologies, flowchart assets, and architectural diagrams—the local infrastructure integrates multi-modal models alongside visual generation pipelines [25, 35].

- **Gemma 4 12B Unified**: This model uses an encoder-free architecture that projects image patches and raw audio chunks directly into the LLM embedding space [32, 36]. It processes images and system diagrams at high speeds and can run quantized inside approximately $8\text{GB}$ of VRAM, leaving ample system memory for parallel processes [36].
- **MiniMax M3**: A highly capable multi-modal model that supports native image and video input [37]. It delivers a high GPQA reasoning score and features a 512k context window, allowing architects to parse large collections of technical diagrams and visual assets [37].
- **Flux.1-dev-GGUF (Q8_0)**: For producing visual diagrams, flowcharts, and technical layouts from conceptual descriptions, ComfyUI offers a node-based workflow [38, 39]. The Q8_0 GGUF quantization (~12.7 GB) cuts VRAM consumption in half compared to the full FP16 model while maintaining visual details and text rendering quality [39].

Running ComfyUI stably on ROCm 7.2.x with consumer RDNA3 hardware requires specific memory configurations to prevent VAE allocation failures and NaN generation errors [38, 40]:

The `--reserve-vram 3` flag instructs the execution engine to reserve $3 \text{ GB}$ of VRAM for driver operations, ensuring the model stays within physical boundaries [38]. The `--fp32-vae` flag processes the final Variational Autoencoder pass at full 32-bit floating-point precision, preventing numerical overflows that cause black frames or noisy outputs [38, 40].

---

## Production-Grade RAG Pipeline and Document Verification

Senior IT Specialists demand retrieval systems that prevent hallucinations [3, 15, 16]. A production-grade Retrieval-Augmented Generation (RAG) pipeline must be designed to strictly verify facts and cite its sources clearly [2, 3, 15].

### User Interface and Platform Selection: AnythingLLM vs. Open WebUI

Sovereign document indexing requires choosing a robust platform interface [41, 42]. AnythingLLM and Open WebUI represent two distinct approaches to document management [41].

AnythingLLM is built from the ground up as a document-first workspace engine [41, 42]. It segregates document collections into physically isolated vector databases (using an integrated LanceDB instance), making it an optimal selection for sovereign data processing [41, 43]. Furthermore, AnythingLLM supports native cross-encoder reranking, swappable vector backends, and precise file-to-coordinate citation pipelines [42, 43, 44]. The comparison table below highlights the operational differences between AnythingLLM and Open WebUI [43, 45]:

| Feature Metric                     | AnythingLLM (Document-Centric)                            | Open WebUI (Chat-First Platform)                               |
| :--------------------------------- | :-------------------------------------------------------- | :------------------------------------------------------------- |
| **Primary Design**                 | Segmented, sovereign workspace-first RAG [41, 42]         | Centralized, multi-user chat server with attached RAG [41, 42] |
| **Sovereignty & Licensing**        | MIT License, permissive white-label options [42, 45]      | Modified BSD-3-Clause, branding enforced for >50 users [45]    |
| **Average Query-to-Embed Latency** | ~40 ms [43]                                               | ~90 ms [43]                                                    |
| **RAG Pipeline Architecture**      | Built-in LanceDB with hybrid indexing and re-ranking [43] | ChromaDB with dense vector search [43]                         |
| **Citation System**                | Clickable inline footnoted markers to exact page [43]     | Document reference tags with generic snippet access [43]       |
| **Average Hallucination Rate**     | ~6% under structured evaluation [43]                      | ~14% under structured evaluation [43]                          |

### Multi-Layer Safety Architecture for Factual Verification

To guarantee factual verification, the retrieval pipeline uses a multi-layer safety framework [15]:

#### Layer 1: Ingestion and Hybrid Vector Indexing

First, source files (PDFs, system architecture blueprints, and code directories) are parsed to standardize formatting, remove structural spacing, and eliminate duplicate entries [15]. The text is then chunked and embedded using the **BGE-M3** model, which supports multi-lingual datasets and does not require manual query prefixes [2, 46].

To handle exact technical keywords—such as server hostnames, product IDs, and function parameters—the pipeline executes a dual-path hybrid search: a dense vector similarity query and a sparse **BM25** exact keyword lookup [15, 16, 46].

The resulting outputs are merged using **Reciprocal Rank Fusion (RRF)** and re-scored through a secondary **BGE-Reranker-v2** model [2, 15, 46]. This reranker limits context noise and passes only the top 5 highly relevant text chunks to the prompt generator [15, 43, 46].

#### Layer 2: Prompt Constraints and Structured Formatting

The system constructs a bounded system prompt that wraps the retrieved context chunks, forcing the generation model to answer strictly using the provided facts [15, 16]. The model is instructed to output exact citations in a structured format, preventing it from relying on its pre-trained weights if the information is missing from the provided documents [15, 16, 48].

#### Layer 3: Entailment Checking and Source Mapping

Once the response is generated, it is passed through a verification pass [15]. The output is broken down into discrete factual claims and analyzed sentence-by-sentence against the retrieved source texts [15]. Using tools like **Denser Retriever**, the pipeline maps generated claims back to exact document coordinates (such as page numbers and line offsets) to verify that all cited quotes are verbatim matches [47].

#### Layer 4: Abstention and Fallback Controls

If a factual claim is not supported by the retrieved context, the system attempts a second generation pass [15]. If the verification still fails, the pipeline activates its abstention protocol, returning a standardized response: _"Sovereign document verification failed: context does not contain sufficient facts to verify this response"_ [15].

---

## Local Orchestration and Autonomous Agents via OpenClaw

To automate local administrative tasks—such as code reviews, system log analysis, and database checks—the platform integrates **OpenClaw** [49, 50]. OpenClaw is an MIT-licensed autonomous agent platform that acts as a secure, local orchestration interface [49, 51].

### Gateway Integration with Local Backends

The OpenClaw gateway coordinates local model runtimes, routing agent requests to secure messaging channels [6, 51]. The backend configuration points to the loopback interface of a highly capable inference server, such as an LM Studio instance hosting the DeepSeek-R1-Distill-32B model [52].

By routing tool-based workflows through LM Studio's Responses API, OpenClaw isolates the reasoning trace from the final tool execution parameters [52]. This prevents model formatting errors and ensures stable operation [52].

### Designing an Automated GitHub Workflow Skill

OpenClaw uses a modular skills registry to interact with external services [49, 53]. To automate operations on GitHub—such as analyzing pull requests, summarizing modifications, and triaging issues—the system uses the `gh` command-line interface [53].

To authorize access while maintaining data sovereignty, fine-grained Personal Access Tokens (PATs) must be utilized over classic PATs [53]. Fine-grained tokens restrict the agent to specific repositories and enforce write limits, reducing risk if a model experiences prompt injection [53].

The GitHub skill is installed via the package manager and configured through a standard file structure [53]. The installed skill parses the environment variables and registers the capability with the OpenClaw gateway [53]. For complex automation tasks, OpenClaw features a built-in `llm-task` tool [54]. This tool allows workflow engines to trigger isolated, single-turn inference calls that return JSON schemas, bypassing the main chat history to speed up execution [54].

### Sandbox Hardening and Command Execution Isolation

OpenClaw agents can execute terminal commands, parse local files, and run shell scripts [50, 51]. Granting shell execution access directly on the host machine presents security risks, such as path traversal, unintended system modifications, or data exposure [6, 50, 52].

To run OpenClaw securely, administrators must enforce strict security baselines [6, 50]:

Enabling the containerized sandbox isolates execution inside an ephemeral Docker container, blocking access to the host's primary filesystem [6, 50]. For Windows environments, running OpenClaw inside Microsoft Execution Containers provides equivalent kernel-level isolation, protecting the workstation's primary storage pools [55].

---

## Actionable Transition and Sovereign-First Hybrid AI Roadmap

To systematically transition from commercial SaaS models to a secure, sovereign infrastructure, the implementation must be divided into structured phases [1].

### Phase 1: Motherboard Storage and Bandwidth Optimization

Re-organize the workstation's physical drive layout to maximize host-to-device transfer speeds without causing lane bottlenecks [7, 10]:

1. **OS and Model Repository Workspace**: Install the Samsung 970 EVO Plus 1TB into the motherboard's primary M.2 slot (M.2_1), which is wired directly to the CPU's PCIe 3.0 x4 lines [7, 8, 10]. This drive should host the primary operating system and active model cache.
2. **Chipset and Secondary NVMe Routing**: Install the first Samsung 970 EVO 256GB drive in the chipset's M.2 slot (M.2_2) [8, 10]. Buy a passive M.2-to-PCIe adapter card and install the second Samsung 970 EVO 256GB drive into the bottom physical PCIe_3 slot [7, 10]. This preserves the primary PCIe_1 slot for the graphics card at full PCIe 3.0 x16 bandwidth [10].
3. **Warm Storage Layout**: Use the Samsung 860 EVO 1TB SATA SSD as the local staging directory for active document ingestion [7, 16]. Route the three spinning hard disks (WDC 2TB, WDC 500GB Blue, WDC 500GB Black) to secondary SATA ports for automated backups and cold-storage archiving [7].

### Phase 2: Native Linux Host Installation

Install a clean dual-boot instance of Ubuntu 24.04 LTS on the primary 1TB NVMe drive to establish a stable environment for ROCm driver optimization [17, 38]:

1. **ROCm Drivers & HIP Runtime**: Install the updated ROCm 7.2.x stack to enable direct hardware recognition for the Radeon RX 7900 XTX [5, 38].
2. **Verify Device Connectivity**: Run the diagnostic suite to confirm PyTorch detects the active compute layers [52, 56].

### Phase 3: Sovereign-First Hybrid AI Operational Integration

Once the local execution containers are running, SaaS services can be replaced with equivalent local alternatives [1]:

- **Local Developer IDE Autocompletions (Continue.dev)**: Install the **Continue.dev** extension inside the IDE. Configure the configuration settings to point autocomplete tasks to a local Ollama server running the **Qwen2.5-Coder-1.5B** model, and route structural chat prompts to **Qwen3-Coder-30B**. This provides low-latency inline code completions completely offline, keeping your internal codebases secure on your physical NVMe drive.
- **Sovereign-First Hybrid Cognitive Routing**: For private workspace tasks, deploy **AnythingLLM** locally with **BGE-M3** as the default embedding model, routing sensitive internal documents and vector searches to **DeepSeek-R1-Distill-Qwen-32B** or **Gemma 4 31B Dense** on your GPU. For high-intellectual-value logical synthesis, the workstation acts as a cryptographic gatekeeper: it routes prompts to frontier SaaS APIs (such as **Claude 3 Opus** or **Gemini Pro**), but forces all egress through your local **Bifrost API Gateway** and **Microsoft Presidio** tokenization middleware. This ensures that any Personally Identifiable Information (PII), proprietary source code, or internal IP addresses are dynamically redacted and replaced with format-preserving tokens in memory _before_ ever leaving your physical network boundary.

By using this phased roadmap, Senior IT Architects can transition their workflows to a secure, high-performance hybrid command center. This blueprint ensures absolute data protection, protects proprietary codebases from public model training logs, and maintains high-integrity processing on independent, sovereign hardware, while strategically leveraging public APIs only for secure, anonymized reasoning tasks.

---

## Bibliography

1. Own Your AI Stack: The Definitive Guide to Open-Source Models, Local LLMs, Hardware, and AI Sovereignty, https://kingy.ai/news/open-source-ai-models-local-llms-hardware-ai-sovereignty/
2. Self-Hosted RAG in 2026: The Complete Guide to Running Retrieval-Augmented Generation On Your Own Infrastructure - Onyx AI, https://onyx.app/insights/self-hosted-rag
3. RAG Architecture: 4 Key Components & Example Implementation [2026] - Cloudian, https://cloudian.com/guides/ai-infrastructure/rag-architecture-4-key-components-example-implementation-2026/
4. RX 7900 XTX vs RTX 3090: Which 24GB Card for Local AI, https://localaimaster.com/blog/rx-7900-xtx-vs-rtx-3090
5. AMD ROCm Local LLM Setup (2026): 96 tok/s on RX 7900 XTX, https://localaimaster.com/blog/amd-rocm-local-llm-setup
6. OpenClaw — Your assistant, on your devices, in your chats - GitHub, https://github.com/openclaw/openclaw
7. ASUS Prime X470-Pro AM4 ATX Motherboard - B&H, https://www.bhphotovideo.com/c/product/1403986-REG/asus_prime_x470_pro_amd_am4.html
8. Asus Prime X470-Pro - Motherboard Specifications On MotherboardDB, https://motherboarddb.com/motherboards/1178/Prime%20X470-Pro/
9. Custom Water Cooled Quad 7900 XTX Build 96 GB VRAM : r/LocalLLM - Reddit, https://www.reddit.com/r/LocalLLM/comments/1vh7bfa/custom_water_cooled_quad_7900_xtx_build_96_gb_vram/
10. PSA: Asus X470 Prime Pro Supports 3 NVME drives without compromising PCIE x16 lane, https://www.reddit.com/r/Amd/comments/cljxb5/psa_asus_x470_prime_pro_supports_3_nvme_drives/
11. Best AMD GPU for Local LLM Inference 2026 — Buyer Guide | Compute Market, https://www.compute-market.com/blog/best-amd-gpu-local-llm-inference-2026
12. Help me pick a local AI setup, max budget 1900 euro : r/LocalLLM - Reddit, https://www.reddit.com/r/LocalLLM/comments/1usi5md/help_me_pick_a_local_ai_setup_max_budget_1900_euro/
13. Radeon 9070XT vs 7900XTX for LLM Inference (paired with a 7800XT) - Reddit, https://www.reddit.com/r/LocalLLaMA/comments/1qpp8ud/radeon_9070xt_vs_7900xtx_for_llm_inference_paired/
14. Best AMD GPU for Local LLMs 2026: RX 7900 XTX vs RTX - PromptQuorum, https://www.promptquorum.com/local-llms/best-amd-gpus-local-llm
15. Building a RAG Pipeline for Millions of Documents with Minimal Hallucination - Medium, https://medium.com/@dewasheesh.rana/building-a-rag-pipeline-for-millions-of-documents-with-minimal-hallucination-722fd34712a8
16. End-to-End RAG Workflow: How Retrieval Augmented Generation Works | Databricks Blog, https://www.databricks.com/blog/rag-workflow
17. Running Local AI on AMD: ROCm, Ollama, and LM Studio Performance in 2026, https://www.mindstudio.ai/blog/running-local-ai-amd-rocm-ollama-lm-studio
18. Misc. bug: Vulkan backend with 7900XTX has severe performance dropoff at some batch sizes · Issue #10966 · ggml-org/llama.cpp - GitHub, https://github.com/ggml-org/llama.cpp/issues/10966
19. Dual RX 7900 XTX : r/LocalLLaMA - Reddit, https://www.reddit.com/r/LocalLLaMA/comments/1h2lrh2/dual_rx_7900_xtx/
20. VRAM Requirements for Local LLMs: The Complete Guide (2026) - LLM Configurator, https://llmconfigurator.com/en/guides/vram-requirements-guide
21. Best GPUs for Running LLMs Locally in 2026: Ranked & Compared - MillionMiner, https://millionminer.com/news/best-gpu-for-running-llms-locally
22. Qwen 3 & 3.5 GPU Requirements (2026) — VRAM by Variant + Qwen 3.6 Links, https://willitrunai.com/blog/qwen-3-gpu-requirements
23. Gemma 4 Complete Guide 2026, Architecture, Benchmarks, Deployment and more, https://dev.to/aniruddhaadak/gemma-4-complete-guide-2026-architecture-benchmarks-deployment-3en9
24. Qwen 3 & 3.5 GPU Requirements (2026) — VRAM by Variant + Qwen 3.6 Links | Will It Run AI Blog - willitrun·ai, https://willitrunai.com/blog/qwen-3-gpu-requirements
25. Gemma 4 model card | Google AI for Developers, https://ai.google.dev/gemma/docs/core/model_card_4
26. Best Local Reasoning Model 2026: DeepSeek-R1 Ranked - PromptQuorum, https://www.promptquorum.com/local-llms/best-local-reasoning-model-deepseek-r1-2026
27. Gemma 4 - How to Run Locally | Unsloth Documentation, https://unsloth.ai/docs/models/gemma-4
28. Qwen 3 Coder (30B) local AI: RAM + LM Studio | LocalClaw, https://localclaw.io/models/qwen3-coder-30b
29. DeepSeek-R1 Model Sizes and RAM Requirements - Hivenet, https://www.hivenet.com/post/deepseek-r1-model-sizes-ram-vram-requirements
30. DeepSeek-R1 - GitHub, https://github.com/deepseek-ai/deepseek-r1
31. Google Gemma 4: Best Open AI Model in 2026? - BuildFastWithAI, https://www.buildfastwithai.com/blogs/google-gemma-4-open-model
32. Gemma 4 Technical Report - arXiv, https://arxiv.org/html/2607.02770v1
33. Qwen3-Coder-Next: Local Coding AI, 70% SWE-Bench (2026), https://localaimaster.com/models/qwen-3-coder-next
34. Qwen3-Coder - Review & Setup Guide - Developers Digest, https://www.developersdigest.tech/tools/qwen3-coder
35. The Best Large Language Models (LLMs) in 2026 - Zapier, https://zapier.com/blog/best-llm/
36. Gemma 4 by Google: Specs, Benchmarks, and How to Run It Locally (2026 Guide), https://aurigait.com/blog/gemma-4-features-benchmarks-guide/
37. Best Open Source LLMs in 2026: We Reviewed 7 Models - Fireworks AI, https://fireworks.ai/blog/best-open-source-llms
38. Getting Started with ComfyUI on AMD Radeon™ RX 9000 Series GPUs - ROCm™ Blogs, https://rocm.blogs.amd.com/artificial-intelligence/comfyui-radeon-9000/README.html
39. BF16 vs FP16 vs FP8 vs GGUF: Which One to Download - InstaSD, https://www.instasd.com/post/picking-the-right-size-brain-fp16-bf16-fp8-gguf-and-what-they-actually-mean
40. ComfyUI on AMD: ROCm Noise, Black Image and Crash Fixes - Local AI Master, https://localaimaster.com/blog/comfyui-amd-rocm-image-generation
41. AnythingLLM vs Open WebUI (2026): Best Local RAG App?, https://localaimaster.com/blog/anythingllm-vs-open-webui
42. Open WebUI vs AnythingLLM / Open WebUI, https://docs.openwebui.com/alternatives/anythingllm/
43. AnythingLLM vs PrivateGPT vs Open WebUI: Best Local RAG in 2026 - PromptQuorum, https://www.promptquorum.com/power-local-llm/anythingllm-vs-privategpt-vs-openwebui-rag
44. AnythingLLM Review (2025): Local AI, RAG, and Agents Without the Headaches - Skywork, https://skywork.ai/blog/evaluation/anythingllm-review-2025-local-ai-rag-agents-setup
45. AnythingLLM vs Open WebUI: Honest Comparison + Licence Facts (2026) - Areebi, https://www.areebi.com/compare/anythingllm-vs-open-webui
46. Private RAG, Done Right: Build a Local AI That Never Sends Your Data to the Cloud | by Shreetej Ghodekar - Medium, https://medium.com/@shreetejghodekar/private-rag-done-right-build-a-local-ai-that-never-sends-your-data-to-the-cloud-887a1a7374d7
47. How are you handling exact verifiable citations in your RAG pipelines? (Built a solution for this) - Reddit, https://www.reddit.com/r/Rag/comments/1rqidoc/how_are_you_handling_exact_verifiable_citations/
48. Local LLM on M5 Pro, open webUI issue (cont'd) - Beginners - Hugging Face Forums, https://discuss.huggingface.co/t/local-llm-on-m5-pro-open-webui-issue-cont-d/177586
49. OpenClaw - Wikipedia, https://en.wikipedia.org/wiki/OpenClaw
50. OpenClaw GitHub Guide: Installation, Setup and Troubleshooting - Bluehost, https://www.bluehost.com/blog/openclaw-github-guide/
51. openclaw/docs/index.md at main - GitHub, https://github.com/clawdbot/clawdbot/blob/main/docs/index.md
52. Local models - OpenClaw Docs, https://docs.openclaw.ai/gateway/local-models
53. How to Connect GitHub to OpenClaw: AI Code Review Assistant | SFAI Labs, https://sfailabs.com/guides/connect-github-to-openclaw
54. LLM task - OpenClaw Docs, https://docs.openclaw.ai/tools/llm-task
55. OpenClaw — Personal AI Assistant, https://openclaw.ai/
56. Text-to-video generation with ComfyUI and an AMD Radeon GPU - ROCm Documentation, https://rocm.docs.amd.com/projects/ai-developer-hub/en/latest/notebooks/inference/t2v_comfyui_radeon.html
57. Using Ollama with Continue: A Developer's Guide, https://docs.continue.dev/guides/ollama-guide
58. Can I Run This Locally? A Practical Guide to Self-Hosted AI Coding Models in 2026, https://www.deployhq.com/blog/local-ai-coding-models-hardware-guide
59. Build Your Local Coding Copilot with AMD Radeon GPU Platform, https://www.amd.com/en/blogs/2024/build-your-local-coding-copilot-with-amd-radeon-gp.html
