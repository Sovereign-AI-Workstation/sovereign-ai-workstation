---
aliases: [sovereign-ai-gateway, Local AI Gateway]
tags: [gateway, security, go, container, mcp]
title: sovereign-ai-gateway — Local AI Gateway
linter-yaml-title-alias: sovereign-ai-gateway — Local AI Gateway
---

# `sovereign-ai-gateway` — Local AI Gateway

The Local AI Gateway of [C4 Model](../../Architecture/C4%20Model.md) (L2 container; L3 components *API Route
Controller*, *JSON-RPC Tool Interceptor* and *Sliding-Window Detokenizer*).

Every client on the workstation points here instead of at a provider —
Continue.dev, AnythingLLM, OpenClaw, anything with an OpenAI base-URL override.
The gateway decides what leaves the machine, and in what form.

```
                      ┌─────────────── sovereign-ai-gateway ───────────────┐
 VS Code / OpenClaw   │                                                    │
 AnythingLLM      ───►│  route ──► tokenize ──► inject key ──► provider    │──► api.anthropic.com
        ▲             │    │                                      │        │
        │             │    └── local model? skip both ────────────┘        │
        │             │                                                    │
        └─────────────│◄── sliding window ◄── detokenize ◄── SSE deltas    │
                      │                                                    │
                      │  tool_use in the response                          │
                      │       └──► MCP server (STDIO subprocess) ──► disk  │
                      └────────────────────────────────────────────────────┘
```

## What it enforces

**Routing is a security control.** A model matching `CLOUD_MODEL_PREFIXES`
(default `claude-`) leaves the host; everything else goes to the on-host Ollama
daemon. `Route` returns that boolean, and the tokenization decision hangs on it.
An unrecognised model name is treated as local — the safe direction to fail.

**The cloud path is tokenized or it does not go.** System prompt, every
message — including tool results the client sends back — and the arguments of
tool calls in the history are scrubbed by `llm-hasher` first. If the tokenizer
is unreachable the request is refused with a 502 and nothing is sent. There is
no fallback branch.

**The local path is not tokenized, on purpose.** Nothing leaves the host, and
scrubbing would cost the local model the context that makes it useful for private
work. See [C4 Model - Implementation Decisions](../../Architecture/C4%20Model%20-%20Implementation%20Decisions.md#d7). Because that path carries raw
text, `LOCAL_BASE_URL` must be a loopback address; anything else is a startup
error.

**No client holds an API key.** The gateway resolves it per request from
`CLOUD_CREDENTIAL_REF` — a systemd credential file, a 0600 file, or a local
secret store such as Databunker. An `env:` reference works and warns loudly:
an environment variable is visible in `/proc`, in `podman inspect`, and in any
core dump.

**The cloud never connects inward.** A `tool_use` block arrives inside a response
to a request this process made. The gateway executes it against an MCP server it
spawned itself and sends the result on the *next* outbound request. There is no
listener the provider can reach. See [C4 Model - Implementation Decisions](../../Architecture/C4%20Model%20-%20Implementation%20Decisions.md#d4).

## The sliding window

The component the C4 model is most specific about, and the one most easily got
wrong. A provider streams its answer a few characters at a time, and a surrogate
like `Kfjxpq-WN-Zbxr-73` routinely straddles two or three frames. Detokenizing
each frame on arrival matches neither half, so the surrogate is never reverted
and the developer reads it on screen believing it is their own data.

Holding back a fixed window (the longest token's length) is not enough: a
surrogate can start before the cut and end after it, and then neither half ever
matches. Placing the cut correctly needs the live token set, which only
`llm-hasher` holds. So the writer buffers at least 80 bytes (the C4 floor,
widened from `GET /v1/tokens`) and POSTs the buffer to `/v1/detokenize` with
`"partial": true`. `llm-hasher` reverts the longest prefix no surrogate straddles
and returns the rest untouched as `pending`; the writer prepends that to the next
frame. At the end of the response, whatever is pending goes through a normal
detokenization.

Reverting stays on whenever the request went out tokenized, even if the vault was
empty when the stream began: a tool call inside the response can mint the first
surrogates.

The gateway does not cache the mapping table — `llm-hasher` remains the only
holder — and never sends half a UTF-8 rune, which JSON encoding would turn into a
replacement character.

## The tool loop

Tools from every configured MCP server are offered to the model, namespaced as
`<server>__<tool>` (double underscore, because Anthropic restricts tool names to
`[a-zA-Z0-9_-]`).

When the model asks for one:

1. Arguments are **reverted** first. The model composed them from surrogates it
   was shown; a tool handed a surrogate path opens the wrong file. If the result
   does not re-parse as JSON, the call is refused rather than made against an
   unreverted target.
2. The call goes to the MCP server over its STDIO pipe, or over Streamable HTTP
   for a server that runs as its own service (see below).
3. The result is tokenized — again, for file contents the MCP server already
   scrubbed — and appended as a tool message. Error messages and write
   confirmations echo the reverted paths, so nothing the tool returns is sent
   raw. If tokenization fails the request fails.

A tool the gateway does not host is returned to the client to execute, with
`finish_reason: tool_calls` and its arguments reverted, since the client runs it
against real data. The loop is bounded by `MAX_TOOL_ITERATIONS`.

`llm-hasher` leaves a span that is already a live surrogate alone and unwinds
nested surrogates on the way back, so re-tokenizing scrubbed text is safe.

### HTTP tool servers (2026-10-21)

A manifest entry with `url` instead of `command` is driven over MCP Streamable
HTTP (`internal/mcp/http.go`), for servers that cannot be spawned over STDIO.
The first is the Structurizr MCP server (`structurizr`, `http://127.0.0.1:8091/mcp`,
deployed by `roles/boundary`): DSL validate / parse / inspect and Mermaid /
PlantUML export.

The endpoint receives **reverted plaintext**, exactly as a STDIO child does, so
it is held to the `LOCAL_BASE_URL` rule: config accepts only `http://` on
loopback with no credentials in the URL, the dialer refuses any non-loopback
address at connect time, redirects are not followed, and proxy variables are
ignored. There is no override. A refused connection is retried within the
30 s start deadline, because the server's JVM listens seconds after its unit
starts; after that, or on any other error, the gateway refuses to start.
`/readyz` does not probe HTTP servers: a failed call is returned to the model
as a tool error. The server's own network has no egress (Structurizr's DSL
parser follows `!include` and icon URLs).

## Configuration

| Variable | Default | Notes |
| :--- | :--- | :--- |
| `LISTEN_ADDR` | `127.0.0.1:8080` | Non-loopback refused; Caddy terminates mTLS in front |
| `HASHER_ENDPOINT` | `http://127.0.0.1:8081/v1` | Must be loopback |
| `TOKENIZATION_MODE` | `enforce` | `disabled` sends raw prompts to the cloud; warns on startup |
| `CLOUD_MODEL_PREFIXES` | `claude-` | Comma-separated. Decides what leaves the host |
| `CLOUD_BASE_URL` | *(public API)* | |
| `CLOUD_CREDENTIAL_REF` | `file:/run/credentials/anthropic.key` | `file:`, `env:` or an `http://127.0.0.1/…` store |
| `LOCAL_BASE_URL` | `http://127.0.0.1:11434/v1` | Ollama's OpenAI-compatible endpoint. Must be loopback |
| `LIST_LOCAL_MODELS` | `false` | `true` makes `GET /v1/models` return the models `LOCAL_BASE_URL` reports. Cloud-prefixed names are never listed and no cloud catalogue is ever queried; if the daemon is unreachable the list is empty |
| `LOCAL_MODELS_HIDE` | `embed,-base` | Comma-separated, case-insensitive substrings. A local model whose name contains one is left out of the listing (embedding and base models). Does not change routing. `quantum` sets `embed,-base,bge-,qwen2.5:32b` (host_vars `gateway_local_models_hide`) |
| `MCP_CONFIG` / `MCP_SERVERS` | *(none)* | Path to, or inline, the server manifest. Each entry has `name` and either `command`/`args`/`env` (STDIO) or `url` (Streamable HTTP, loopback only) |
| `MAX_TOOL_ITERATIONS` | `8` | Bounds the agentic loop |
| `UPSTREAM_TIMEOUT` | `10m` | |
| `REQUEST_TIMEOUT` | `15m` | |
| `CREDENTIAL_JSON_FIELD` | `token` | Field to read from an HTTP secret store |
| `CREDENTIAL_AUTH_HEADER` | *(none)* | e.g. `X-Bunker-Token` for Databunker |
| `CREDENTIAL_AUTH_VALUE_FILE` | *(none)* | File holding the store's auth value. `CREDENTIAL_AUTH_VALUE` also works and warns |
| `LOG_LEVEL` | `info` | |

## API

`POST /v1/chat/completions` — OpenAI shape, streaming and non-streaming. Accepts
one extension field, `session_id`, which scopes the surrogate vault; omit it and
the default bucket is used, which is right for interactive work.

Multi-modal content depends on the route (Implementation Decision D9, 2026-10-15):

- **Cloud route** (`CLOUD_MODEL_PREFIXES`): **refused**, 400, whatever
  `TOKENIZATION_MODE` says. An image part cannot be scanned for secrets, and
  forwarding it unscanned would be a hole in the boundary. The Anthropic
  provider also refuses a request carrying media, as a second layer.
- **Local route**: inline images are forwarded to the daemon as an OpenAI
  content-part array, in the client's order. Only `text` parts and `image_url`
  parts whose URL is `data:image/{png,jpeg,gif,webp};base64,…` are accepted, in
  `user` turns only. A remote image URL is refused (the daemon would fetch it:
  egress from the inference process), and so are audio and file parts. Parts are
  re-encoded, so fields the gateway did not validate are not forwarded. Nothing
  is silently dropped: one bad part refuses the request.

Image payloads count against `MAX_BODY_BYTES` (32 MiB).

Hosted MCP tools are offered only to models that can take them (D10,
2026-10-15). For the local provider the gateway asks Ollama's `POST /api/show`
(next to the `/v1` base) for the model's capabilities, caches the answer for
five minutes, and leaves the hosted tools out when `tools` is missing — Ollama
otherwise rejects the whole request ("… does not support tools"). When it
cannot tell (not Ollama, lookup failed, older daemon) the tools are offered as
before. Tools the client declared itself are always forwarded.

`GET /v1/tools` lists the namespaced tools actually registered — the quickest way
to confirm an MCP subprocess came up. `GET /readyz` reports not-ready when
`llm-hasher` is down, because in enforcing mode every cloud request would fail
anyway, and when an MCP subprocess has exited, because nothing restarts it.

## Build and run

```bash
podman build -t localhost/sovereign-ai-gateway:1.0.0 --build-arg VERSION=1.0.0 .
```

The gateway has **no third-party dependencies** — standard library only. For a
process that handles credentials and plaintext, the supply chain being Go itself
is a deliberate property, not an accident.

Normally started from `src/compose/sovereign-stack.yml`.

## Tests

```bash
go test ./...
```

`internal/api` is the one to read: it asserts that a cloud request is scrubbed
before the provider sees it, that a local request is not, that a tokenizer
failure blocks the request entirely, that the tool loop reverts arguments before
execution and feeds results back, and that a surrogate deliberately split across
frames still arrives whole. `internal/mcp` runs a real subprocess by
re-executing the test binary as a stub MCP server, and drives the HTTP
transport against an `httptest` server shaped like Spring AI's stateless MCP
server (JSON and event-stream answers, 202 for notifications, late start,
redirect and non-loopback refusal). Not yet run against the real Structurizr
image.

## Related

- [C4 Model - Implementation Decisions](../../Architecture/C4%20Model%20-%20Implementation%20Decisions.md) — the decisions this code commits to
- `../llm-hasher/` — the tokenization middleware
- `../sovereign-mcp-filesystem/` — the MCP server it spawns
- `examples/mcp.json` — the server manifest, with the rootless-Podman flags
