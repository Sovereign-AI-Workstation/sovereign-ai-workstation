---
type: note
scope: Architecture
subject: "C4 Model — decisions taken to make it buildable"
artifact: architecture-decisions
status: draft
owner: Valdemar Lemche
concepts:
  - c4-model
  - tokenization
  - zero-trust
  - mcp
  - gateway
tags: [architecture, c4, decisions, adr]
knowledge_tier: NORMATIVE
source_type: design
date: 2026-09-01
aliases: [C4 Implementation Decisions, C4 Model Decisions]
title: C4 Model - Implementation Decisions
linter-yaml-title-alias: C4 Model - Implementation Decisions
---

# C4 Model — Implementation Decisions

Companion to [C4 Model](C4%20Model.md) and [C4 Model - Validation Report](C4%20Model%20-%20Validation%20Report.md). The validation
report catalogued twenty-three defects; several were not drafting errors but
genuine open questions, and code cannot be written until they are closed. This
note records the ten decisions taken (D9 and D10 added 2026-10-15), the reasoning behind each, and where the
answer now lives in `src/`.

> [!IMPORTANT]
> **Precedence**
> Where this note and [C4 Model](C4%20Model.md) disagree, **this note is what the code does**.
> The diagrams have not yet been redrawn. The last section lists the specific
> edits they need.

---

## Summary of what was built

| C4 element | Level | Status | Location |
| :--- | :--- | :--- | :--- |
| Filesystem MCP Server | L2 / L3 / L4 | Existed | `src/sovereign-mcp-filesystem/` |
| Tokenization Middleware (`llm-hasher`) | L2 / L3 | **New** | `src/llm-hasher/` |
| Local AI Gateway | L2 / L3 | **New** | `src/sovereign-ai-gateway/` |
| Sliding-Window Detokenizer | L3 | **New** | `…/internal/stream/window.go` |
| JSON-RPC Tool Interceptor | L3 | **New** | `…/internal/mcp/client.go` |
| Local Encrypted Vault | L2 / L3 | **New** | `…/llm-hasher/internal/vault/` |
| FPE Cryptographic Tokenizer | L3 | **New** | `…/llm-hasher/internal/tokenizer/` |
| PII Analyzer Bridge | L3 | **New** | `…/llm-hasher/internal/analyzer/` |
| Caddy Proxy / mTLS Filter | L3 | Revised | `src/caddy/Caddyfile` |
| Container sandbox | L2 | **New** | `src/compose/sovereign-stack.yml` |
| Presidio · Databunker · Acra · Kroki · Structurizr · Niolesk | L2 | Wired | `src/compose/sovereign-stack.yml` |

---

## D1 — `llm-hasher` is an out-of-process service, not a linked library

*Closes validation finding #5 (L2 and L3 contradict each other), and #6 in part.*

L2 draws the tokenizer and the vault as peer containers reached over HTTP and
SQL. L3-Gateway draws the same things as components *inside* the gateway,
talking by "In-Process Go Call". Both cannot be true, and the choice decides
whose address space holds plaintext.

**Decision: separate process, reached over loopback HTTP. L2 stands; L3-Gateway
is wrong and must be redrawn.**

The deciding constraint is that *two* processes need the same mapping table. The
Filesystem MCP server tokenizes a file it reads off disk; the gateway reverts the
model's streamed answer. If the tokenizer were a library linked into the gateway,
the MCP server would need its own copy and its own vault — and a surrogate minted
on the file path could never be reverted on the chat path. One vault, one owner,
one process.

The secondary benefit is blast radius. The gateway holds an upstream API key and
parses untrusted provider output; the tokenizer holds every secret the
workstation has ever shown a model. Those two jobs do not belong in one address
space.

## D2 — Detokenization happens in exactly two places, and both are clients

*Closes finding #10, which the report correctly calls the most consequential.*

The report found detokenization placed in three different components across
three diagrams, and asked whether both mechanisms exist or one is an error.

**Decision: both exist. They are different operations and both are needed.**

| Path | Where | When | Why there |
| :--- | :--- | :--- | :--- |
| Chat | Gateway, streaming | Response arrives from the provider | The developer must read real values on screen, and a surrogate arrives split across SSE frames |
| File | MCP server, write | Immediately before `writeBlock` | The bytes committed to `/srv/projects` must be the real ones |

Neither holds the mapping. Both `POST /v1/detokenize` to `llm-hasher`, which
remains the only process that can perform the reversal. A third path was added
during implementation and is worth recording: the gateway also reverts **tool
call arguments** before dispatching them, because the model composes those from
surrogates it was shown, and a tool given a surrogate path would open the wrong
file.

The gateway therefore does hold plaintext, transiently, on the response path.
That is unavoidable — it is the process rendering the answer — and it is the
reason the gateway is loopback-only behind mTLS.

## D3 — Two vaults, with different jobs and different lifetimes

*Closes finding #15 (nothing modelled custody of the API keys) and the
[Architectural Overview](Architectural%20Overview.md) conflict noted in §E of the report.*

The C4 model specifies a bespoke SQLite AES-256-GCM store; the overview specifies
Databunker and Acra and never mentions SQLite. They were treated as competing
answers to one question. They are answers to two.

- **`llm-hasher`'s vault** — the surrogate-to-plaintext map. SQLite, AES-256-GCM
  on the plaintext column, TTL'd to 24h from last use, purged on a ticker.
  Short-lived, high-churn, and written on every newly-seen secret.
- **Databunker** — custody of long-lived upstream API keys. The gateway resolves
  its credential per request; the key is never in an environment variable, a
  compose file, or a client.
- **Acra** — field-level cryptography for durable records. Not on the
  tokenization hot path, and left on a compose profile because it cannot start
  without generated keys.

The gateway's credential reference is a scheme, so the custody decision is a
configuration change rather than a code change: `file:/run/credentials/…`
(systemd `LoadCredential`), `env:…` (development, warns on startup), or an
`http://127.0.0.1:3000/…` secret-store URL.

## D4 — The cloud never initiates a connection

*Closes finding #11.*

Three diagrams draw an arrow from the SaaS provider *into* the workstation,
labelled as the model requesting a tool execution. That never happens: a
`tool_use` block arrives inside the response to a request the gateway made. As
drawn, a reader concludes there is an inbound listener on the sovereign host,
which inverts the entire trust story.

**Decision: the gateway owns the agentic loop.** It sends a request, receives a
response that may contain tool calls, executes them locally against MCP servers
it spawned itself, and sends a *new* outbound request carrying the results. The
loop is bounded by `MAX_TOOL_ITERATIONS` (default 8) so a model that keeps asking
cannot spin until the request deadline.

There is no inbound path. `src/sovereign-ai-gateway/internal/mcp/client.go`
carries this as its package comment, because it is the property most likely to be
eroded by a later change.

## D5 — Port map, and the 8080 collision

The C4 model puts the gateway on 8080. The original Caddyfile put Structurizr
Lite there too. One of them would have failed to bind.

**Decision: Structurizr moves to 8090.** The full map now lives in one place —
the header of `src/compose/sovereign-stack.yml` — and the Caddyfile matches it.

The Filesystem MCP server's Dockerfile also defaulted `HASHER_ENDPOINT` to
`:8080/v1`, which would have posted file contents to the gateway's OpenAI
endpoint rather than to the tokenizer. Corrected to `:8081/v1`.

**`llm-hasher` is deliberately absent from the Caddyfile.** It gets no hostname
and no site block. It is reached only over the host's loopback by the two
processes that need it.

## D6 — "FPE" is keyed deterministic format-preserving pseudonymization

The C4 model calls the tokenizer an FPE engine. The implementation preserves
format and is deterministic, but reversal is by **vault lookup, not decryption**,
and the naming should say so.

The practical consequence is a security improvement over true FPE: the surrogate
carries no recoverable copy of the plaintext, so an attacker holding a transcript
of tokenized prompts — including the copy the provider holds — cannot invert it
with any key. Compromising the vault file *and* its AES key is the only path
back, and that file never leaves the host.

What is preserved is structure: `Server-DB-Prod-01` becomes `Kfjxpq-WN-Zbxr-73`,
character class by character class, separators untouched. IP addresses get
surrogates inside RFC 5737 TEST-NET-3 so a leaked one cannot route; card numbers
get a Luhn-valid surrogate of the same length so downstream validation does not
reject the document before the model sees it.

Determinism is a deliberate, documented leak: the same value always yields the
same surrogate, which is what lets the model reason about relationships between
things it cannot see. Equality is observable across a session. That is the point
of consistent pseudonymization, not an oversight.

## D7 — The local path is not tokenized, and that is the hybrid thesis

Requests routed to the bare-metal Ollama daemon are **not** scrubbed. Nothing
leaves the host, the daemon runs unprivileged under an AppArmor profile, and
redacting here would cost the local model exactly the context that makes it
useful for private work.

`upstream.Router.Route` returns whether a request leaves the host, and that
single boolean is what the tokenization decision hangs on. It is the enforcement
point for the two-thesis split in the vault README: *local serves privacy and
throughput, cloud serves altitude.*

This makes the routing rule a security control, not a convenience.
`CLOUD_MODEL_PREFIXES` defaults to `claude-`; anything unmatched is treated as
local. A model name that matches nothing therefore goes to Ollama and fails
there — which is the safe direction to fail.

## D8 — Every failure on the boundary is a refusal

There is no path anywhere in either service that degrades to sending raw text.

- Tokenizer unreachable → the cloud request is refused, 502, nothing sent.
- Detokenizer unreachable → the response is refused rather than rendered with
  surrogates the developer would mistake for real values.
- An analyzer in the chain errors → the whole sweep fails, because a partial
  sweep is indistinguishable from a clean document to everything downstream.
- Tool arguments that will not re-parse as JSON after reversal → the tool is not
  called.
- An MCP server that fails to start → the gateway refuses to boot, rather than
  coming up healthy with a silently missing tool set.

`/readyz` on both services reports **not ready** rather than degraded when a
required dependency is down, for the same reason: silently narrower redaction is
the failure mode worth shouting about.

## D9 — Images ride the local path only (2026-10-15)

The gateway used to refuse every non-text content part, on every route. That
was right for the cloud path and needlessly broad for the local one: nothing on
the local path is tokenized anyway (D7), so refusing an image there protected
nothing and made the vision models (`qwen2.5vl:7b`, `qwen3-vl:8b`, and the
multimodal 27Bs) text-only.

The rule is now route-dependent, decided by the same `leavesHost` boolean as D7:

- **Cloud route:** any non-text part is refused with 400 before tokenization,
  credentials or egress, **whatever `TOKENIZATION_MODE` says** — with
  tokenization disabled there would otherwise be no scrubbing at all. Two more
  layers sit behind it: `tokenizeRequest` refuses a request still carrying
  parts, and the Anthropic provider refuses one itself (`ErrMediaOffHost`).
- **Local route:** `text` and `image_url` parts are forwarded to Ollama as an
  OpenAI content-part array, in the client's order, **re-encoded** so fields the
  gateway did not validate are dropped. Only `data:image/{png,jpeg,gif,webp};base64`
  URLs are accepted, and only in `user` turns. A remote URL is refused: the
  daemon would fetch it, which is egress from the inference process. Audio and
  file parts are refused. One bad part refuses the request; nothing is silently
  stripped (D8).

Code: `internal/api/openai.go` (`toUpstream(leavesHost)`, `localParts`),
`internal/upstream/provider.go` (`Message.Parts`, `HasMedia`, `ErrMediaOffHost`),
`internal/upstream/openai.go` (`openAIRequestMessage`). Tests:
`internal/api/media_test.go`, `internal/upstream/media_test.go`. A change to the
gateway rebuilds `llm-hasher` with it (`roles/boundary`, coupled images).

## D10 — Hosted tools go only to models that can take them (2026-10-15)

The gateway appended its MCP tools to every request. Ollama rejects a request
carrying tools for a model without the `tools` capability, so every such model
failed through the gateway with a 502 — `qwen2.5vl:7b` and the R1 distills
among them. Found by `make verify-models`, not by a user.

The local provider now asks the daemon (`POST /api/show`, beside the `/v1`
base) whether a model reports `tools`, caches a known answer for five minutes,
and the server leaves its hosted tools out when the answer is a definite no.
"Cannot tell" keeps the old behaviour. Tools the client declared itself are
never stripped: the client asked, so the daemon's refusal is the honest answer.

This is not a boundary decision: withholding a tool narrows what the model can
do and moves no data. The cloud provider does not implement the lookup and is
unaffected. Code: `upstream.OpenAICompatible.SupportsTools`,
`api.Server.hostedToolsFor`; tests `internal/api/tools_capability_test.go`,
`internal/upstream/capabilities_test.go`.

---

## Findings closed by construction

Beyond the decisions above, writing the code settled several report items:

- **#12** (L3-MCP models only the read path) — the write path exists in code and
  is tested end to end.
- **#17** (`ToolHandler` registry never populated) — the MCP server does have
  concrete handler classes; the diagram, not the code, was wrong.
- **#22** (`checkDirectoryTraversal` returns a boolean the caller can ignore) —
  the implementation throws.

Two problems the report did not raise surfaced during implementation:

- **Nested tokenization.** A surrogate is often shaped like the thing it
  replaced — an email surrogate is still email-shaped — so a second pass detects
  and re-tokenizes it. One detokenization pass then peels off only the outer
  layer. The vault now answers `IsToken`, and the pipeline skips spans that are
  already live surrogates.
- **Presidio reports code-point offsets, not byte offsets.** Python string
  indices are not Go byte indices. Without translation, any document containing
  a non-ASCII character before a detection is silently corrupted.

---

## What the diagrams still need

Nothing below is done. This is the work list for redrawing [C4 Model](C4%20Model.md) against
what now exists.

1. **L3-Gateway** — remove `tokenizer`, `vault_client` and `db` from inside the
   gateway boundary; they are containers, not components (D1). Replace with a
   `hasher_client` component calling out over HTTP.
2. **L3-Gateway** — close the read loop that dead-ends at step 12 (finding #8),
   and route Claude's entry through Caddy rather than into the interceptor
   (finding #9).
3. **L1 / L2 / L3** — reverse every cloud-initiated arrow (D4).
4. **L2** — add `caddy`, `step-ca`, `presidio`, `databunker` and `ollama` as
   containers; they exist at L3 or in prose with no parent (finding #6).
5. **L2** — collapse the duplicate parallel edges into one relationship per pair
   (finding #14); the sequencing belongs in a dynamic diagram.
6. **L2** — `Boundary(cloud, …)` rather than `System_Boundary` (finding #4).
7. **All** — strip the `[cite: N]` markers and fix the four-argument
   `System_Ext` calls (findings #1, #2); switch L1 to the stdlib include so the
   set builds on the offline Kroki (#3).
8. **L4** — the cosmetic cleanup in findings #16–#23, now that the code it
   describes exists and can be read off directly.
