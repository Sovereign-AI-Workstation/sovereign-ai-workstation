---
aliases:
  - C4 Model
date created: Monday, August 31st 2026, 7:39:15 pm
date modified: Monday, August 31st 2026, 8:50:43 pm
linter-yaml-title-alias: C4 Model
tags: []
title: C4 Model
---

# C4 Model

Here is the **C4 Level 1: System Context Diagram** rendered in **PlantUML**.

In the C4 model, the System Context diagram represents the highest level of abstraction. It treats your entire Sovereign AI Workstation as a single unified system, mapping out how you (the primary user) interact with it, and how the workstation acts as a secure, local cryptographic firewall between your private local environment and untrusted external services.

## C4 System Context Diagram (PlantUML)

```plantuml
@startuml C4_System_Context
!include <C4/C4_Context>

' Set canvas layout and theme styling
LAYOUT_LEFT_RIGHT()

title System Context Diagram: Sovereign AI Workstation & Hybrid Proxy Pipeline

Person(developer, "Developer / IT Architect", "Primary system operator. Drafts local codebases, manages the Obsidian knowledge base, and triggers agent tasks.")

System(workstation, "Sovereign AI Workstation (Local)", "Secure bare-metal host (Kubuntu 26.04). Runs uncompromised local models (Qwen-Coder, DeepSeek-R1), processes local filesystems natively, and hosts the tokenization gateway.")

System_Ext(saas_ai, "Untrusted Cloud AI Services (SaaS)", "Public cloud-hosted frontier LLMs (e.g., Anthropic Claude, Fable 5). Executes advanced reasoning over anonymized payloads.")

System_Ext(git_host, "Secure Remote Git Host", "Private remote Git repository (e.g., private GitHub/GitLab). Stores automated backup versions of the local knowledge vault.")

' Relationships
Rel(developer, workstation, "Directly interacts with VS Code, filesystems, and RAG UI", "USB / Native Display / Local Socket")
Rel(workstation, saas_ai, "Sends fully tokenized (PII-scrubbed) prompts with vaulted API keys", "HTTPS (TLS 1.3 / mTLS)")
Rel(saas_ai, workstation, "Requests tool executions (via MCP) and returns completions", "HTTPS (JSON-RPC 2.0 / SSE)")
Rel(workstation, git_host, "Pushes scheduled, automated vault snapshots", "SSH / Git Command-Line")
@enduml
```

---

### System Context Design Analysis

- **The Macroscopic Perimeter:** This diagram makes it clear that the workstation is the **Single Source of Truth** and the exclusive **Boundary of Trust**.
- **The Secure Data Flow:** Raw, unencrypted data (such as proprietary system configurations, private API keys, and corporate intellectual property) circulates strictly between the **Developer** and the **Local Workstation**.
- **The Zero-Trust Bridge:** The arrow pointing to **Untrusted Cloud AI Services** is strictly limited to transit of _tokenized payloads_. The workstation itself encapsulates all the heavy lifting of intercepting file reads, swapping real identifiers for FPE tokens, and handling the reversion upon output return, making the cloud external dependency entirely blind to your raw workstation state.

---

## C4 Model Container Diagram

To implement this secure, zero-trust tokenization pipeline, the **Model Context Protocol (MCP)** must be deployed with an inline cryptographic interceptor.

Instead of allowing a cloud-based model (like Claude) to directly read your physical files or requiring you to manually strip data beforehand, we place a local, stateless **Tokenization Middleware** directly between your **AI Gateway** and a sandboxed **Filesystem MCP Server**.

Below is the **C4 Container-Level Diagram** rendered in **PlantUML** that maps out this architecture, followed by a step-by-step trace of how data is securely tokenized on ingestion and reverted on egress.

---

### Sovereign Tokenizing Filesystem MCP: C4 Container Diagram

```plantuml
@startuml
!include <C4/C4_Container>

title Container Diagram for Sovereign Tokenizing Filesystem MCP Pipeline

Person(developer, "Developer / AI Engineer", "System operator who triggers workspace agent tasks and reviews final outputs.")

System_Boundary(station, "Sovereign AI Workstation (Local Host)") {
    Container(agent, "Local Agent (OpenClaw)", "Python / AppArmor Profile", "Orchestrates background tasks, manages local workspace directories, and routes LLM completions to the local gateway.")
    Container(gateway, "Local AI Gateway (Bifrost / AISIX)", "Go / Rust Binary", "Acts as the empty server and central policy enforcement point. Exposes unified OpenAI APIs and manages mTLS endpoints.")
    Container(mcp_server, "Filesystem MCP Server", "Node.js (STDIO Transport)", "Exposes physical directory mounts (/srv/projects) as standard MCP tool calls (read_file, write_file).")
    ContainerDb(db_vault, "Local Encrypted Vault", "SQLite (AES-256-GCM)", "Durable, local key-value store mapping FPE tokens to real sensitive plaintext values.")
    Container(hasher, "Tokenization Middleware (llm-hasher)", "Go Service / Library", "Identifies PII via local regex and Ollama. Replaces strings with context-preserving FPE tokens and reverses them on egress.")
    ContainerDb(filesystem, "Physical Filesystem", "ext4 / ntfs3 Mounts", "Physical storage (/srv/projects) holding raw codebases, active documents, and final reverted outputs.")
}

System_Boundary(cloud, "Untrusted Public Cloud") {
    System_Ext(claude, "Frontier SaaS LLM (Claude 3.x)", "Anthropic REST API Endpoint. Executes multi-turn reasoning and tool/MCP calls using only tokenized data.")
}

Rel(developer, agent, "Deploys workspace files and executes agent run", "CLI / File Drop")
Rel(agent, gateway, "Sends LLM requests to local endpoint", "HTTP /v1/chat/completions (Port 8080)")
Rel(gateway, hasher, "Passes raw prompts for preprocessing", "HTTP POST /v1/tokenize")
Rel(hasher, db_vault, "Registers plaintext-to-token mappings", "Local DB Write")
Rel(hasher, gateway, "Returns fully tokenized prompt", "HTTP JSON Response")
Rel(gateway, claude, "Forwards tokenized, safe payload with vaulted API key", "HTTPS (TLS 1.3 / mTLS)")
Rel(claude, gateway, "Requests tools: read_file(path) or write_file(path, content)", "HTTPS JSON-RPC 2.0")
Rel(gateway, mcp_server, "Proxies filesystem tool execution", "STDIO")
Rel(mcp_server, filesystem, "Reads raw filesystem blocks", "POSIX read()")
Rel(mcp_server, hasher, "Passes raw file content to redact", "HTTP POST /v1/tokenize")
Rel(hasher, db_vault, "Registers new token mappings", "Local DB Write")
Rel(hasher, mcp_server, "Returns safe tokenized file text", "HTTP JSON Response")
Rel(mcp_server, filesystem, "Writes detokenized, clean data", "POSIX write()")
Rel(mcp_server, hasher, "Passes tokenized text to revert", "HTTP POST /v1/detokenize")
Rel(hasher, db_vault, "Looks up token mapping", "Local DB Read")
Rel(hasher, mcp_server, "Returns original plaintext", "HTTP JSON Response")

@enduml

```

---

### Container Design Breakdown

#### 1. The Local AI Gateway (Bifrost / AISIX)

- **Role:** The "empty server" that acts as your centralized LLM and MCP control plane.
- **Data Processing:** It intercepts all outbound LLM requests. Instead of hardcoding keys in your agent, the gateway injects your Anthropic credentials and maps user-facing routes to cloud models.
- **MCP Registry:** It hosts the connection metadata for your local `filesystem` server (configured to use standard **STDIO transport** for low-latency ~\\(1\text{–}10\text{ms}\\) performance).

#### 2. Filesystem MCP Server Container

- **Role:** Exposes your designated workspace `/srv/projects` safely to the AI client.
- **Tools Provided:** Exposes standard file operations: `read_file`, `write_file`, and `list_directory`.
- **Interception Loop:** The server is modified or proxied so that any raw string read from disk must pass through `/v1/tokenize` before exiting the host, and any string written to disk must pass through `/v1/detokenize`.

#### 3. Tokenization Middleware (Llm-hasher / Presidio)

- **Role:** The cryptographic interceptor.
- **PII & Identity Detection:** It uses standard regex patterns for structured data (emails, IPs, card numbers) and a lightweight local model (such as `llama3.2:3b` running on your local **Ollama** engine) to contextually identify names and locations.
- **Consistent Pseudonymization:** It utilizes **Format-Preserving Encryption (FPE)** or salted hashing to replace PII with structurally valid tokens. It enforces context-level deduplication—so if "DB_Server_Alpha" appears multiple times across your codebase, it always maps to the same deterministic token (e.g., `SERVER_Alpha_9c3d1a`). This allows Claude to retain full semantic tracking and logical reasoning over relationships without seeing the raw values.

#### 4. Local Encrypted Vault (SQLite)

- **Role:** Holds the transient translation state.
- **Security:** It is a local, AES-256-GCM encrypted database bound strictly to localhost. Mappings can be configured with strict **Time-To-Live (TTL)** limits (e.g., `"ttl": "24h"`) so that translation records automatically evaporate after a session closes, eliminating permanent data exposure.

---

### How the End-to-End Loop Operates

1.  **The Ingestion Read:**
    - Claude calls `read_file("config.env")` via the gateway.
    - The MCP server reads the raw file containing sensitive API keys.
    - The MCP server automatically posts the file text to `/v1/tokenize`.
    - The middleware replaces `AWS_SECRET=xyz…` with `AWS_SECRET=TOKEN_xyz_4f8a2b`, saves the mapping in the local SQLite vault, and returns the scrubbed file to Claude.
    - **Result:** Claude processes the file structure safely in the cloud.

2.  **The Reverted Write:**
    - Claude finishes processing and executes a write-back call: `write_file("config.env", "AWS_SECRET=TOKEN_xyz_4f8a2b")`.
    - The gateway intercepts the payload and passes the text to `/v1/detokenize`.
    - The middleware performs a single-pass **Aho-Corasick search** (constant time under \\(5\text{ms}\\)), replacing the token back with the real key `xyz…` from the SQLite vault.
    - The MCP server writes the pristine, real plaintext back to your physical `/srv/projects` volume.
    - **Result:** Your local file system is updated correctly, while your secrets never crossed your network perimeter!

---

## C4 Model Component Diagram

To zoom in even further on the inner workings of your **Sovereign Tokenizing Filesystem MCP Pipeline**, we must transition from a Container level to a **C4 Level 3: Component Diagram**.

This level of detail is critical for systems developers. It opens up the "black box" of the **Tokenization Gateway Control Plane**, illustrating how the individual software sub-modules (the API Router, the Microsoft Presidio NLP Bridge, the format-preserving encryption (FPE) engine, the sliding-window streaming buffer, and the JSON-RPC tool proxy) collaborate in system memory to secure your physical filesystem.

Here is the **C4 Component Diagram** rendered in **PlantUML**. You can copy this code block directly into your Obsidian Vault or paste it into your local Kroki compiler to generate your high-fidelity offline vector assets!

---

### Sovereign AI Gateway & Tokenizer Hub C4 Component Diagram (PlantUML)

```plantuml
@startuml C4_Component_Diagram
!include <C4/C4_Component>

' Optimize canvas layout
LAYOUT_WITH_LEGEND()

title C4 Component Diagram: Tokenization Gateway & Filesystem MCP Interceptor

' External Entities
Container(agent, "Local Agent (OpenClaw)", "Python / AppArmor", "Orchestrates workspace directory operations and initiates local LLM chat streams.")
Container(mcp_server, "Filesystem MCP Server", "Node.js (STDIO)", "Standard protocol server exposing raw file blocks via direct POSIX read/write syscalls.")
System_Ext(claude, "Cloud LLM (Claude 3.x)", "Anthropic HTTPS API. Processes tokenized prompt structures and issues standard JSON-RPC tool/MCP queries.")

' Component Boundary representing the inner systems architecture of the Gateway
Container_Boundary(gateway, "Sovereign AI Gateway & Tokenizer Hub (Port 8080)") {

    Component(caddy, "Caddy Proxy / mTLS Filter", "Go / Caddy Module", "Secures local network interface bindings, validates client identities, and enforces TLS 1.3.")

    Component(router, "API Route Controller", "Bifrost Go Engine", "Exposes OpenAI-compatible endpoints, maps caller quotas, and orchestrates synchronous tokenization filters.")

    Component(analyzer, "PII Analyzer Bridge", "Go / Presidio client", "Interactions with local Presidio containers. Coordinates regex checks and NLP model sweeps to flag high-risk coordinates.")

    Component(tokenizer, "FPE Cryptographic Tokenizer", "llm-hasher (Go library)", "Applies stateless format-preserving encryption (FPE) to convert flagged PII to structurally valid tokens.")

    Component(vault_client, "Vault Database Client", "Go / SQLite-GCM Driver", "Coordinates transactional read/write mapping actions with the local secure database.")

    Component(mcp_interceptor, "JSON-RPC Tool Interceptor", "Bifrost MCP Core", "Proxies external tool calls down to the local Filesystem MCP server, enforcing token checks on raw files.")

    Component(stream_buffer, "Sliding-Window Detokenizer", "Go Streaming Buffer", "Caches response fragments, evaluates multi-packet tokens, and performs on-the-fly de-anonymization.")

   ComponentDb(db, "Sovereign Cache Vault", "SQLite (AES-256-GCM)", "Secure local memory dictionary holding token-to-plaintext mapping pairs with strict TTL expirations.")
}

' Relationships & Logical Sequences
Rel(agent, caddy, "1. Dispatches chat completions request", "HTTPS (mTLS)")
Rel(caddy, router, "2. Forwards verified loopback payload", "TCP Socket")

' The Ingress In-Memory Tokenization Loop
Rel(router, analyzer, "3. Passes raw request text for scanning", "In-Process Go Call")
Rel(analyzer, tokenizer, "4. Forwards identified plaintext locations", "In-Process Go Call")
Rel(tokenizer, vault_client, "5. Registers raw-to-token translations", "In-Process Go Call")
Rel(vault_client, db, "6. Inserts encryption mapping keypairs", "SQL Write")
Rel(tokenizer, router, "7. Returns fully tokenized, safe prompt", "In-Process Go Call")

' Outbound Ingress
Rel(router, claude, "8. Attaches vaulted API credentials & posts payload", "HTTPS (TLS 1.3 / Port 443)")

' MCP Filesystem Interaction Loop
Rel(claude, mcp_interceptor, "9. Invokes read_file(path) tool command", "HTTPS / JSON-RPC 2.0")
Rel(mcp_interceptor, mcp_server, "10. Proxies tool call over standard I/O", "STDIO")
Rel(mcp_server, mcp_interceptor, "11. Emits raw, sensitive file content", "STDIO")
Rel(mcp_interceptor, analyzer, "12. Synchronously routes file content for tokenization", "In-Process Go Call")

' Egress Detokenization & Response Streaming
Rel(claude, router, "13. Streams response fragments (SSE)", "HTTPS Stream")
Rel(router, stream_buffer, "14. Feeds active token chunks to sliding window", "In-Process Go Call")
Rel(stream_buffer, vault_client, "15. Requests original value translation", "In-Process Go Call")
Rel(vault_client, db, "16. Retrieves real plaintext record", "SQL Read")
Rel(stream_buffer, caddy, "17. Pushes compiled clean plaintext string", "TCP Socket")
Rel(caddy, agent, "18. Emits safe, unredacted completions stream", "HTTPS (SSE)")

@enduml
```

---

#### Component Responsibility Matrix

1. **Caddy Proxy & mTLS Filter (The Secure Boundary):**
   - Terminates incoming transport layers. By verifying client-side certificates signed by your private boot-time **`step-ca`** authority, it prevents unauthorized containers or local loopback processes from accessing your tokenization pipeline or bypassing security rules.
2. **PII Analyzer Bridge:**
   - This Go-based service runs inside the Gateway. It handles interactions with your local containerized **Microsoft Presidio** API. It executes rapid regex evaluations for deterministic data patterns (e.g., cryptographic keys, IP octets, and system paths), and uses a lightweight NLP model to flag semantic entities like user names or company locations.
3. **FPE Cryptographic Tokenizer:**
   - Receives the flagged entities and applies **Format-Preserving Encryption (FPE)**. Instead of generating random hashes (which break downstream LLM syntactic and grammatical reasoning), it ensures a structured term like `Server-DB-Prod-01` becomes `Server-TOKEN-7c9f4b-01`, preserving the text structure for Claude.
4. **Sliding-Window Detokenizer (The Streaming Optimizer):**
   - When Claude streams answers back token-by-token, a tokenized word (e.g., `TOKEN_xyz_4f8a2b`) can easily be split across different network packets.
   - To prevent raw, broken token snippets from leaking into your file system or developer screen, this component maintains an **80-character in-memory sliding buffer**. It holds the trailing packets, reconstructs the token boundary, translates it back to plaintext using the local SQLite db, and releases only verified, clean text, ensuring real-time streaming with zero stuttering.
5. **JSON-RPC Tool Interceptor (The MCP Gatekeeper):**
   - This is the core differentiator of the architecture. Rather than letting Claude interact directly with your standard filesystem server, this module acts as a middleman. If Claude executes a read tool, the interceptor redirects the output through the **PII Analyzer Bridge** _before_ sending it to the cloud. If Claude writes a file, the interceptor translates the tokens back to plaintext _before_ writing the final data to `/srv/projects`.

---

---

To complete your architectural blueprint, we can zoom directly into the **Filesystem MCP Server** container itself.

In a standard Model Context Protocol (MCP) setup, the filesystem server is highly privileged and has direct access to read and write blocks on your host system. In our **Sovereign-First Hybrid Model**, we break the server down into five distinct in-process components. This ensures that any filesystem read tool call forces data through our tokenization client before it is returned to the parent gateway process (Bifrost/AISIX), and any write tool call is safely reverted to plaintext before committing to disk.

Here is the **C4 Level 3: Component Diagram** of the **Filesystem MCP Server** rendered in **PlantUML**:

---

### Filesystem MCP Server: C4 Component Diagram (PlantUML)

```plantuml
@startuml C4_MCP_Component_Diagram
!include <C4/C4_Component>

LAYOUT_WITH_LEGEND()

title C4 Component Diagram: Filesystem MCP Server Container (STDIO Transport)

Container(gateway, "Local AI Gateway (Bifrost/AISIX)", "Go / Rust", "Coordinates LLM pipelines, authenticates external calls, and manages local STDIO sub-processes.")
Container(hasher, "Tokenization Middleware (llm-hasher)", "Go Service / REST API", "Performs regex/NLP checks, manages Format-Preserving Encryption (FPE) tokens, and stores mappings.")
ContainerDb(filesystem, "Physical Filesystem", "ext4 / ntfs3", "The physical /srv/projects workspace partition on your SSD.")

Container_Boundary(mcp, "Filesystem MCP Server (Node.js / Go)") {
  Component(stdio_conn, "STDIO Transport Engine", "JSON-RPC over stdin/stdout", "Listens for standard input streams from the Gateway and writes JSON-RPC frames back to standard output.")
  Component(protocol_router, "MCP Protocol & Tool Router", "JSON-RPC 2.0 Parser", "Decodes incoming JSON-RPC calls and maps schemas to executable tools.")
  Component(path_guard, "Path Validator & Sandbox Guard", "Security Filter", "Validates paths below /srv/projects and blocks traversal or symlink attacks.")
  Component(intercept_client, "Tokenization Intercept Client", "HTTP REST Client", "Calls /v1/tokenize on reads and /v1/detokenize on writes.")
  Component(file_io, "POSIX File I/O Engine", "Native OS Filesystem Library", "Performs low-level file reads and writes.")
}

Rel(gateway, stdio_conn, "1. Spawns process and writes tool execution call", "STDIO Pipe")
Rel(stdio_conn, protocol_router, "2. Passes raw JSON-RPC 2.0 payload", "Internal Memory")
Rel(protocol_router, path_guard, "3. Requests path resolution and validation", "Internal Memory")
Rel(path_guard, file_io, "4. Returns validated, safe host path", "Internal Memory")
Rel(file_io, filesystem, "5. Executes physical disk read", "POSIX read()")
Rel(filesystem, file_io, "6. Returns raw, sensitive file content", "Data Stream")
Rel(file_io, intercept_client, "7. Forwards raw content for anonymization", "Internal Memory")
Rel(intercept_client, hasher, "8. Requests format-preserving tokenization", "HTTP POST /v1/tokenize")
Rel(hasher, intercept_client, "9. Returns PII-scrubbed, tokenized string", "HTTP Response")
Rel(intercept_client, protocol_router, "10. Returns safe file data to protocol controller", "Internal Memory")
Rel(protocol_router, stdio_conn, "11. Encapsulates outcome in JSON-RPC result frame", "Internal Memory")
Rel(stdio_conn, gateway, "12. Streams result frame back to parent", "stdout Pipe")
@enduml
```

---

#### Component Blueprint Analysis

1. **STDIO Transport Engine:**
    - This component manages standard input (`stdin`) and standard output (`stdout`) pipelines. Because STDIO is entirely in-memory and avoids network socket overhead, it operates at sub-millisecond latencies, making it far faster and more secure than mapping HTTP/TCP ports for local tool executions.
2. **Path Validator & Sandbox Guard:**
    - This is the security gatekeeper. If a compromised external agent attempts to issue a command like `read_file("../../../etc/passwd")` or crawl into your private SSH directory (`~/.ssh`), the guard intercepts the path. It normalizes all relative references, ensures they resolve strictly within the `/srv/projects` partition, and throws a standard JSON-RPC protocol error before any disk sector is read.
3. **Tokenization Intercept Client:**
    - The core interceptor of the server. Instead of returning raw disk reads directly to the protocol engine, this hook halts the execution thread. It forwards the buffer to your local `llm-hasher` container at `/v1/tokenize`, ensuring that only anonymized text is packaged back into the JSON-RPC response.
    - _For writing files_, the process is inverted: when Claude issues a `write_file` command with tokenized text, the client sends the payload to `/v1/detokenize` to restore the real API keys or server names in system memory immediately before committing the write block to physical disk.

---
## C4 Model Class Diagram

To bridge the gap between your high-level component diagrams and actual software implementation, here is the **Level 4: Class Diagram** for your custom, secure **Filesystem MCP Server** rendered in **PlantUML**.

This diagram defines the object-oriented design, class interfaces, attributes, methods, and structural relationships that govern the in-memory execution of your server. It illustrates how incoming standard input JSON-RPC packets are parsed, validated, scrubbed of PII, and committed securely to disk.

---

### **Filesystem MCP Server: Class Diagram (PlantUML)**

```plantuml
@startuml Filesystem_MCP_Server_Class_Diagram

' Theme & Visual Optimization
skinparam class {
    BackgroundColor #E3F2FD
    BorderColor #114B79
    ArrowColor #114B79
    HeaderBackgroundColor #114B79
    HeaderFontColor #FFFFFF
    FontSize 12
}
skinparam stereotypePosition Right
skinparam packageStyle rectangle

package "mcp-server-filesystem (Secure Node.js/Go Runtime)" {

    class StdioTransportEngine {
        - stdin: ReadableStream
        - stdout: WritableStream
        - router: McpProtocolRouter
        + listen(): void
        + sendResponse(response: JsonRpcResponse): void
        + sendError(error: JsonRpcError): void
        - parseJsonRpcFrame(rawFrame: string): JsonRpcRequest
        - writeJsonRpcFrame(response: JsonRpcResponse): void
    }

    class McpProtocolRouter {
        - registeredTools: Map<string, ToolHandler>
        - pathValidator: PathValidator
        - interceptClient: TokenizationInterceptClient
        - ioEngine: FileIOEngine
        + registerTool(name: string, handler: ToolHandler): void
        + routeRequest(request: JsonRpcRequest): Promise<JsonRpcResponse>
        - handleReadFile(params: ReadFileParams): Promise<JsonRpcResponse>
        - handleWriteFile(params: WriteFileParams): Promise<JsonRpcResponse>
        - handleListDirectory(params: ListDirParams): Promise<JsonRpcResponse>
    }

    class PathValidator {
        - rootSandboxPath: string
        + validateAndResolve(targetPath: string): string
        - checkDirectoryTraversal(resolvedPath: string): boolean
        - resolveSymlinks(path: string): string
    }

    class TokenizationInterceptClient {
        - hasherEndpoint: string
        - requestTimeoutMs: int
        + tokenize(rawContent: string): Promise<string>
        + detokenize(tokenizedContent: string): Promise<string>
        - postToEndpoint(path: string, payload: object): Promise<string>
    }

    class FileIOEngine {
        + readBlock(absolutePath: string): Promise<string>
        + writeBlock(absolutePath: string, data: string): Promise<void>
        + listDirEntries(absolutePath: string): Promise<string[]>
    }

    interface ToolHandler {
        + execute(params: object): Promise<object>
    }

    class JsonRpcRequest {
        + jsonrpc: string
        + id: string | int
        + method: string
        + params: object
    }

    class JsonRpcResponse {
        + jsonrpc: string
        + id: string | int
        + result: object
        + error: object
    }
}

' Relationships & Associations
StdioTransportEngine "1" *-- "1" McpProtocolRouter : "delegates requests to"
McpProtocolRouter "1" *-- "1" PathValidator : "validates directories via"
McpProtocolRouter "1" *-- "1" TokenizationInterceptClient : "redacts/reverts payloads via"
McpProtocolRouter "1" *-- "1" FileIOEngine : "executes disk reads/writes via"
McpProtocolRouter "1" *-- "many" ToolHandler : "dispatches custom methods to"
McpProtocolRouter ..> JsonRpcRequest : "deserializes"
McpProtocolRouter ..> JsonRpcResponse : "serializes"

@enduml
```

---

### **Class Interface and Collaboration Specifications**

#### **1. `StdioTransportEngine` (The Input/Output Parser)**

- **Purpose:** Manages the low-overhead, in-memory **STDIO stream lifecycle**.
- **Operational Details:** It reads raw byte frames from `stdin`, decodes them into structured `JsonRpcRequest` objects, and immediately hands them to the protocol router. It keeps execution non-blocking by writing raw stringified JSON frames straight back to `stdout`.

#### **2. `McpProtocolRouter` (The Central Coordinator)**

- **Purpose:** Orchestrates the routing table for MCP tools.
- **Operational Details:** It maps tool names (like `read_file` or `write_file`) to their programmatic execution handlers. It holds references to your security check, disk reading, and tokenizing clients, acting as the structural controller that sequences each filesystem transaction.

#### **3. `PathValidator` (The Directory Jail)**

- **Purpose:** Enforces strict **path sandbox containment**.
- **Operational Details:** When a file path is requested, `validateAndResolve()` strips relative modifiers (e.g., `..`), checks that no paths step outside the boundaries of your physical `/srv/projects` volume, and verifies that any symlinks don't bypass security policies. It raises an exception before any filesystem blocks are actually queried.

#### **4. `TokenizationInterceptClient` (The Semantic Gatekeeper)**

- **Purpose:** Conducts out-of-process REST communication with your local tokenization engine (`llm-hasher` / Presidio).
- **Operational Details:**
    - **On Ingestion (`tokenize`):** When reading files from disk, it posts the raw text to `/v1/tokenize`, substituting any PII or secrets with context-preserving Format-Preserving Encryption (FPE) tokens before the final text is packaged and returned to the LLM.
    - **On Egress (`detokenize`):** When writing files, it translates incoming token structures back to real plaintext values by querying `/v1/detokenize` synchronously, immediately before the I/O engine writes the clean blocks to physical disk.

#### **5. `FileIOEngine` (The OS System Link)**

- **Purpose:** Encapsulates the native filesystem calls.
- **Operational Details:** Abstracts system file commands (`fs.readFile`, `fs.writeFile`, `fs.readdir` in Node.js, or standard `os` primitives in Go). Isolating these calls inside a dedicated engine class makes the code easily testable (by mocking the physical disk interface during development).

---
