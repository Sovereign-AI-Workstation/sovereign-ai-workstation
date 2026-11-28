---
aliases:
  - C4 Model Validation Report
tags:
  - architecture
  - review
title: C4 Model - Validation Report
---

# C4 Model — Validation Report

Validation of the five PlantUML diagrams in [C4 Model](C4%20Model.md).

**Method:** all five blocks were extracted and compiled with PlantUML 1.2026.0 + Graphviz 2.43, and the rendered output was inspected visually. Findings marked *(verified)* were reproduced against the renderer, not inferred from reading.

**Headline:** all five diagrams parse and render — there are no fatal syntax errors. But two render *visibly wrong*, one will not render at all on your own offline Kroki, and the C4 layer decomposition breaks between L2 and L3. The most consequential finding is #10: three diagrams disagree about which process performs detokenization, which is a security boundary question, not a drafting nit.

---

## A. Rendering defects

### 1. `System_Ext` is called with four arguments (L2, L3-Gateway) — *(verified)*

`System_Ext(alias, label, descr, sprite, tags, link)` takes the **description as its third** argument. The fourth is a **sprite name**. Both diagrams pass four:

```
System_Ext(claude, "Frontier SaaS LLM (Claude 3.x)", "Anthropic REST API Endpoint", "Executes multi-turn reasoning...")
```

PlantUML therefore parses the description as a sprite and renders the literal string `<$Executes multi-turn reasoning and tool/MCP calls using only tokenized data.>` inside the box, above the name. Confirmed in both rendered PNGs.

**Fix:** collapse to three arguments — `System_Ext(claude, "Frontier SaaS LLM (Claude)", "Anthropic REST API. Executes multi-turn reasoning over tokenized data.")`. Note that L1 uses the correct three-argument form, which is why L1 renders cleanly.

### 2. `[cite: N, N]` markers render literally

Roughly forty element descriptions and relationship labels carry leftover citation markers (``). These are inside quoted strings, so they render verbatim inside the boxes and along the arrows. Strip them all — a `sed 's/ \[cite: [0-9, ]*\]//g'` pass over the code blocks clears it.

### 3. L1 uses a remote `!include` — will fail on your own toolchain

L1: `!include https://raw.githubusercontent.com/plantuml-stdlib/C4-PlantUML/master/C4_Context.puml`
L2–L4: `!include <C4/C4_Container>` etc. (PlantUML stdlib, bundled in the jar)

Three problems: the styles are inconsistent across one document; `master` is unpinned, so upstream changes can silently alter your rendering; and **Kroki runs in safe mode by default and blocks remote includes**, so on the offline Kroki renderer listed in your [Architectural Overview](Architectural%20Overview.md) stack, L1 is the one diagram that will not build. Fetching a GitHub URL also contradicts the air-gapped premise of the whole document.

**Fix:** `!include <C4/C4_Context>` for consistency with the other four *(verified renders identically offline)*.

---

## B. C4 notation and level discipline

### 4. `System_Boundary` used to wrap an external system (L2)

```
System_Boundary(cloud, "Untrusted Public Cloud") { System_Ext(claude, ...) }
```

`System_Boundary` denotes the boundary of *the system under design* and renders with a `[system]` label — so the diagram currently asserts the untrusted public cloud is one of your systems. Use `Boundary(cloud, "Untrusted Public Cloud", "boundary")`, or simply drop the wrapper, since `System_Ext` already carries the external styling.

### 5. L3 contradicts L2 about what is a container — the decomposition breaks

This is the structural problem. In **L2**, the tokenizer and the vault are *peer containers* of the gateway, talking over HTTP and SQL:

- `Container(hasher, "Tokenization Middleware (llm-hasher)")` ← reached via `HTTP POST /v1/tokenize`
- `ContainerDb(db_vault, "Local Encrypted Vault")` ← reached via `Local DB Write`

In **L3-Gateway**, the same things are drawn as *components inside* the gateway boundary, communicating by `In-Process Go Call`:

- `Component(tokenizer, "FPE Cryptographic Tokenizer", "llm-hasher (Go library)")`
- `Component(vault_client, ...)` and `ComponentDb(db, "Sovereign Cache Vault")`

C4's central rule is that every component at L3 lives inside exactly one container shown at L2. Here the tokenizer and vault are simultaneously peers of the gateway and parts of it, over two different transports. Decide which is true — out-of-process REST service, or linked Go library — and make L2 and L3 agree. The choice matters: in-process means the plaintext mapping lives in the gateway's own address space.

### 6. Components with no parent container

**Caddy Proxy / mTLS Filter** and **PII Analyzer Bridge** appear at L3 but exist nowhere at L2 or L1. **step-ca**, **Presidio** and **Ollama** are named in prose and descriptions but never modelled at any level — even though your [Architectural Overview](Architectural%20Overview.md) models Caddy, step-ca and Presidio as first-class containers. Either add them to L2 or remove them from L3.

### 7. Nit: `ContainerDb(filesystem, "Physical Filesystem", "ext4 / ntfs3 Mounts")` (L2)

A mounted filesystem is the MCP server's data store, not an independently deployable container. Modelling it as one inflates the container count. Defensible if you treat the volume as a deployment unit, but worth a conscious decision.

---

## C. Flow and logic errors

### 8. L3-Gateway: step 12 dead-ends — the read path is broken

`Rel(mcp_interceptor, analyzer, "12. Synchronously routes file content for tokenization")` has **no return edge**. The only tokenizer output is step 7, `tokenizer → router` ("Returns fully tokenized, safe prompt"), which sends the scrubbed *file content* to the API Route Controller rather than back to the interceptor. As drawn, tokenized file content never reaches Claude. Add `analyzer/tokenizer → mcp_interceptor` and then `mcp_interceptor → claude` to close the loop.

### 9. L3-Gateway: Claude enters at step 9 bypassing Caddy

`Rel(claude, mcp_interceptor, "9. Invokes read_file(path)")` reaches a component inside the boundary without passing the Caddy proxy — which the accompanying prose describes as the mTLS gate that "prevents unauthorized containers or local loopback processes from bypassing security rules." The diagram shows exactly the bypass Caddy is supposed to prevent. Related asymmetry: the request path is `agent → caddy → router`, but the response path is `stream_buffer → caddy → agent`, skipping the router.

### 10. **Detokenization is placed in three different components across three diagrams**

| Source | Where the write is detokenized |
|---|---|
| L2 diagram | `mcp_server → hasher`, `HTTP POST /v1/detokenize` |
| L2 prose, *The Reverted Write* | "The **gateway** intercepts the payload and passes the text to `/v1/detokenize`" |
| L3-Gateway | `stream_buffer` (Sliding-Window Detokenizer), inside the gateway |
| L3-MCP | `intercept_client`, inside the MCP server |
| L4 class diagram | `TokenizationInterceptClient.detokenize()`, inside the MCP server |

This is the most important finding, because it is not a drafting inconsistency — it determines **which process holds plaintext secrets and for how long**. Streaming detokenization at the gateway and write-time detokenization at the MCP server are also not the same mechanism, and the document never says whether both exist (chat responses reverted at the gateway, file writes reverted at the MCP server) or whether one is an error. If both exist, say so explicitly and show both; if not, delete one.

### 11. The cloud is drawn as the connection initiator (L1, L2, L3)

`Rel(saas_ai, workstation, "Requests tool executions (via MCP) and returns completions")` and `Rel(claude, gateway, "Requests tools: read_file(path)...")` draw the untrusted cloud opening connections *into* the sovereign host. With the Anthropic API this never happens — `tool_use` blocks arrive in the response to a request your gateway initiated. As drawn, a reader concludes there is an inbound listener exposed to the internet, which inverts the trust story the document is making. Relabel these as response flows (e.g. "Returns completion containing tool_use blocks") or reverse them.

### 12. L3-MCP models only the read path

Steps 1–12 cover read → tokenize → return. There is **no** `/v1/detokenize` call, no `file_io` write, and no write edge into `filesystem` — the `filesystem` node has no incoming arrow at all. The write path is described in the surrounding prose and specified in the L4 class diagram (`writeBlock`, `detokenize`), so the diagram is the piece that is missing it. Add steps 13–18 for the write, or split into two numbered diagrams.

### 13. L3-MCP step 4: a return modelled as a forward call

`Rel(path_guard, file_io, "4. Returns validated, safe host path")` makes the sandbox guard the *caller* of the I/O engine. The L4 class diagram has this right — `McpProtocolRouter` owns both `pathValidator` and `ioEngine` and sequences them. Redraw as `path_guard → protocol_router` (return) then `protocol_router → file_io` (call).

### 14. L2: duplicate parallel edges

`hasher → db_vault` appears three times, `mcp_server ↔ hasher` four times, `mcp_server → filesystem` twice. C4 convention is one relationship per pair, summarising the interaction; the step-by-step sequencing belongs in a dynamic diagram. Rendered, this produces a cluster of near-identical parallel arrows that is hard to read.

### 15. Nothing models custody of the vaulted API keys

All three levels state that the gateway "injects vaulted API credentials," but `db_vault` is defined solely as the FPE-token-to-plaintext map, and your [Architectural Overview](Architectural%20Overview.md) assigns key custody to **Databunker**. Add the credential store as an element, or fold it into `db_vault` and say so in the description.

---

## D. L4 class diagram

### 16. Dangling type references

`JsonRpcError`, `ReadFileParams`, `WriteFileParams` and `ListDirParams` appear in method signatures but are never declared. `JsonRpcRequest` and `JsonRpcResponse` are declared — add the other four for consistency, or drop them to `object`.

### 17. The `ToolHandler` registry is never populated

`registeredTools: Map<string, ToolHandler>` and `registerTool()` describe a handler-registry pattern, but the actual operations are private methods on the router (`handleReadFile`, `handleWriteFile`, `handleListDirectory`), and **no class realizes `ToolHandler`**. As modelled, the map stays empty forever. Either give each tool its own class with `ReadFileHandler ..|> ToolHandler`, or drop the registry and keep the private methods.

### 18. Composition (`*--`) is the wrong relationship for injected collaborators

`PathValidator`, `TokenizationInterceptClient` and `FileIOEngine` are dependencies held by the router; composition asserts the router creates and destroys them and that they cannot be shared or mocked — which contradicts your own stated goal of "mocking the physical disk interface during development." Use aggregation `o--` or a plain association. `McpProtocolRouter "1" *-- "many" ToolHandler` is doubly wrong: composition pointing at an *interface* has no meaning — use a dependency `..>` from the router and realization `..|>` from the implementers.

### 19. Missing back-reference

`StdioTransportEngine *-- McpProtocolRouter` is one-directional, but the router must call `sendResponse()` back on the transport (step 11 in L3-MCP). Add the reverse association, or introduce a `ResponseSink` interface the transport implements so the dependency stays one-way.

### 20. `JsonRpcResponse` declares both `result` and `error`

JSON-RPC 2.0 requires **exactly one** of them. Either model two subtypes (`JsonRpcSuccess` / `JsonRpcFailure`) or add an explicit `{xor}` constraint note.

### 21. `Promise<T>` in a package labelled "Node.js/Go Runtime"

Go has no `Promise`. Pick one runtime for the class model, or use a neutral notation like `readBlock(path): string throws IOError`.

### 22. `checkDirectoryTraversal(): boolean` vs prose

The narrative says the validator "raises an exception before any filesystem blocks are actually queried," but the signature returns a boolean, which callers can ignore. Fail-closed security checks should throw; align the signature with the intent.

### 23. Cardinality `"many"`

UML notation is `*` or `0..*`. Renders fine, but non-standard.

---

## E. Prose and cross-document consistency

- **"Acts as the empty server"** (L2 gateway description) — almost certainly meant *entry point* or *envoy*. Renders as-is inside the box.
- **Model naming drift:** L1 names "Anthropic Claude, Fable 5"; L2 and L3 say "Claude 3.x". Use a version-neutral label like "Frontier SaaS LLM" so the diagrams don't age out.
- **`llm-hasher` technology drift:** "Go Service / Library" (L2) vs "Go Service / REST API" (L3-MCP) vs "llm-hasher (Go library)" (L3-Gateway). Same root cause as #5.
- **Vault technology conflicts with [Architectural Overview](Architectural%20Overview.md):** the overview specifies **Databunker** (PII/key vault) plus **Cossack Labs Acra** (field-level crypto proxy) inside the rootless Podman sandbox. The C4 model instead specifies a bespoke **SQLite AES-256-GCM** store and never mentions either. One of the two documents is out of date.
- **LaTeX won't render in Obsidian:** `\\(1\text{–}10\text{ms}\\)` and `\\(5\text{ms}\\)` need `$1\text{–}10\text{ms}$` with MathJax delimiters.
- **`LAYOUT_WITH_LEGEND()`** is superseded by `SHOW_LEGEND()` in current C4-PlantUML. Both still work *(verified)*; worth updating when you touch these.

---

## What's right

Worth recording, since the list above is long: all five diagrams compile without a single parse error. L1 is clean, correctly scoped, and uses the right macro arity. L4 renders cleanly and its skinparam theming works. The numbered-step convention across L3 diagrams is good practice and made the dead-end at #8 easy to find — the numbering is doing its job. Element descriptions are unusually rich for C4, and the technology annotations are specific rather than generic.

---

## Suggested order of work

1. Strip `[cite:]` markers and fix the `System_Ext` arity — mechanical, fixes the visible garbage (#1, #2).
2. Switch L1 to the stdlib include so the whole set builds offline on Kroki (#3).
3. Decide the detokenization boundary, then reconcile L2/L3/L4 to it (#10) — this drives #5.
4. Settle whether `llm-hasher` and the vault are separate containers or in-process libraries, then redraw L2 and L3-Gateway to match (#5, #6).
5. Close the read loop in L3-Gateway and add the write path to L3-MCP (#8, #12).
6. Reverse the cloud-initiated arrows (#11).
7. Reconcile the vault technology against [Architectural Overview](Architectural%20Overview.md) (#15, §E).
8. L4 cleanup (#16–#23) — cosmetic by comparison, safe to defer.
