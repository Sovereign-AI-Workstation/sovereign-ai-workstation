---
aliases:
  - Sovereign-mcp-filesystem-implementation
tags: []
title: Sovereign-mcp-filesystem-implementation
---

# Sovereign-mcp-filesystem — implementation notes

Traceability between the code in `src/` and [C4 Model](../../Architecture/C4%20Model.md), plus the points where
the implementation deliberately departs from the diagrams.

## C4 element → source file

| C4 element | Level | Source |
| --- | --- | --- |
| STDIO Transport Engine / `StdioTransportEngine` | L3, L4 | `src/StdioTransportEngine.ts` |
| MCP Protocol & Tool Router / `McpProtocolRouter` | L3, L4 | `src/McpProtocolRouter.ts` |
| Path Validator & Sandbox Guard / `PathValidator` | L3, L4 | `src/PathValidator.ts` |
| Tokenization Intercept Client / `TokenizationInterceptClient` | L3, L4 | `src/TokenizationInterceptClient.ts` |
| POSIX File I/O Engine / `FileIOEngine` | L3, L4 | `src/FileIOEngine.ts` |
| `ToolHandler` | L4 | `src/tools/ToolHandler.ts` and the three handlers beside it |
| `JsonRpcRequest` / `JsonRpcResponse` / `JsonRpcError` | L4 | `src/types.ts` |
| Container wiring | L2 | `src/index.ts` |
| Container image | L2 | `Dockerfile` |

`read_file`, `write_file` and `list_directory` are the three tools the L2
container breakdown specifies — no more.

## The two interception loops

Read (L3 steps 1–12):

```
stdin -> parseJsonRpcFrame -> routeRequest -> ReadFileHandler
      -> PathValidator.validateAndResolve({mustExist: true})
      -> FileIOEngine.readBlock
      -> TokenizationInterceptClient.tokenize   (POST /v1/tokenize)
      -> JSON-RPC result -> stdout
```

Write (absent from the L3 diagram — validation report #12):

```
stdin -> routeRequest -> WriteFileHandler
      -> PathValidator.validateAndResolve({mustExist: false})
      -> TokenizationInterceptClient.detokenize (POST /v1/detokenize)
      -> FileIOEngine.writeBlock (atomic temp file + rename)
      -> JSON-RPC result -> stdout
```

There is no branch around either middleware call. `TokenizationInterceptClient`
fails closed: if `llm-hasher` is unreachable, slow, or returns an unrecognised
body, the tool reports an error and no content moves in either direction.

## Deviations from the diagrams, and why

Numbers refer to [C4 Model - Validation Report](../../Architecture/C4%20Model%20-%20Validation%20Report.md).

- **#16** `ReadFileParams`, `WriteFileParams`, `ListDirParams` and
  `JsonRpcError` are declared in `src/types.ts` rather than left dangling.
- **#17** Each tool is a class implementing `ToolHandler` and registered via
  `registerTool()`, instead of private `handleReadFile`/`handleWriteFile`/
  `handleListDirectory` methods on the router. The registry is now the single
  source of truth for both `tools/list` and `tools/call`.
- **#18** The router receives its collaborators through the constructor and
  holds plain references — aggregation, not composition. This is what makes the
  disk and the tokenizer substitutable in `test/McpProtocolRouter.test.ts`.
- **#19** Resolved in the direction the report suggested: `routeRequest()`
  returns a frame and the transport sends it, so the router never calls back
  into `StdioTransportEngine` and the dependency stays one-way.
- **#20** `JsonRpcResponse` is a union of `JsonRpcSuccess` and `JsonRpcFailure`,
  so `result` and `error` cannot both be present.
- **#21** The runtime is Node.js only, so `Promise<T>` is used throughout rather
  than the ambiguous "Node.js/Go" of the diagram.
- **#22** `validateAndResolve()` **throws** `SandboxViolationError` instead of
  returning a boolean a caller can ignore. `checkDirectoryTraversal()` and
  `resolveSymlinks()` are private and also throw.
- **#10 (detokenization boundary)** The report flags that L2 prose puts
  detokenization in the *gateway* while the L4 class diagram puts it in the MCP
  server. This implementation follows L4 and the `Dockerfile`, which sets
  `HASHER_ENDPOINT` on this container. If the gateway is meant to own the
  boundary instead, set `TOKENIZATION_MODE=disabled` here and the server becomes
  a plain sandboxed filesystem server — but then plaintext crosses the STDIO
  pipe, which is the weaker arrangement.

Additions the diagrams do not cover, all defensive:

- `validateAndResolve()` also rejects NUL bytes and symlink traversal (a symlink
  *inside* the sandbox pointing at `~/.ssh` passes every lexical check).
- `FileIOEngine` enforces `MAX_FILE_BYTES` and refuses binary content, which
  cannot survive a UTF-8 round trip through the tokenizer.
- Writes go to a temp file and are `rename()`d into place, so a crash mid-write
  cannot leave a config file holding token placeholders where secrets were.
- `HASHER_ENDPOINT` is asserted to be loopback at startup. Plaintext is POSTed
  to it, so a non-loopback value would void the whole premise.
- All logging goes to **stderr**. `stdout` carries JSON-RPC frames and nothing
  else; one stray `console.log` desynchronises the gateway.

## Configuration

| Variable | Default | Purpose |
| --- | --- | --- |
| `SECURE_MOUNT_PATH` | `/srv/projects` | Sandbox root. Nothing outside is reachable. |
| `HASHER_ENDPOINT` | `http://127.0.0.1:8081/v1` | `llm-hasher` base URL. Must be loopback. |
| `TOKENIZATION_MODE` | `enforce` | `disabled` bypasses the middleware — development only. |
| `HASHER_TIMEOUT_MS` | `10000` | Per-call timeout; a timeout fails the tool, it does not fall back. |
| `MAX_FILE_BYTES` | `8388608` | Ceiling on a single read or write. |
| `ALLOW_SYMLINKS` | `false` | Permit links that resolve back inside the sandbox. |
| `LOG_LEVEL` | `info` | `debug`/`info`/`warn`/`error`, on stderr. |

## Expected `llm-hasher` contract

```
POST {HASHER_ENDPOINT}/tokenize     {"text": "...", "session_id": "..."} -> {"text": "..."}
POST {HASHER_ENDPOINT}/detokenize   {"text": "...", "session_id": "..."} -> {"text": "..."}
```

The response reader also accepts `content`, `result`, `tokenized`,
`detokenized`, `data`, or a bare JSON string, since `llm-hasher` builds differ.
Anything else is treated as a failure rather than guessed at.

## Build, test, run

```bash
npm ci && npm run build && npm test
```

```bash
podman build -t sovereign-mcp-filesystem:latest .
```

```bash
podman run -i --rm --name mcp-fs-secure --network=host \
  --security-opt=no-new-privileges \
  -v /srv/projects:/srv/projects:z \
  -e HASHER_ENDPOINT="http://127.0.0.1:8081/v1" \
  sovereign-mcp-filesystem:latest
```

`-i` without `-t`: a pseudo-TTY injects control characters that corrupt
JSON-RPC frames.
