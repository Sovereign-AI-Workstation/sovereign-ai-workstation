---
aliases: [llm-hasher, Tokenization Middleware]
tags: [tokenization, security, go, container]
title: llm-hasher — Tokenization Middleware
linter-yaml-title-alias: llm-hasher — Tokenization Middleware
---

# `llm-hasher` — Tokenization Middleware

The cryptographic interceptor of [C4 Model](../../Architecture/C4%20Model.md) (L2 container *Tokenization
Middleware*, L3 components *PII Analyzer Bridge*, *FPE Cryptographic Tokenizer*
and *Sovereign Cache Vault*).

This is the only process on the workstation that can turn a surrogate back into
the secret it replaced. Everything else — the gateway on the chat path, the
Filesystem MCP server on the file path — calls it over loopback and holds no
mapping of its own.

```
POST /v1/tokenize     real text   ->  surrogates, mapping stored
POST /v1/detokenize   surrogates  ->  real text, mapping looked up
                      "partial": true -> revert the safe prefix, return the
                      tail that may still be a surrogate in "pending" (streams)
GET  /v1/tokens       live surrogate set (no plaintext) + longest token
GET  /v1/stats        counts by entity type
GET  /healthz         liveness
GET  /readyz          readiness: 503 while a configured Presidio is down
```

## The round trip

```
config.env on disk
   │  MCP server reads it
   ▼
AWS_ACCESS_KEY_ID=AKIAIOSFODNN7EXAMPLE
   │  POST /v1/tokenize
   ▼
AWS_ACCESS_KEY_ID=QXFTGKPWEJDD8LZVDGYK     ← this is what the cloud model sees
   │  model edits the file around it
   ▼
AWS_ACCESS_KEY_ID=QXFTGKPWEJDD8LZVDGYK
   │  POST /v1/detokenize, immediately before the write
   ▼
AWS_ACCESS_KEY_ID=AKIAIOSFODNN7EXAMPLE     ← this is what lands on disk
```

Structure survives, content does not. The model still sees a key-shaped key in a
`KEY=value` line and keeps its syntactic footing.

## Design notes

**Reversal is by lookup, not decryption.** The C4 model calls this FPE; it is
more precisely keyed deterministic format-preserving *pseudonymization*. The
surrogate carries no recoverable copy of the plaintext, so the transcript the
provider holds cannot be inverted with any key. See [[C4 Model - Implementation
Decisions#D6]].

**Determinism is a deliberate leak.** The same value always yields the same
surrogate, so the model can reason about relationships between things it cannot
see — that these two lines name the same host. The cost is that equality is
observable within the vault's lifetime.

**It fails closed, everywhere.** An analyzer that errors fails the whole sweep
rather than returning a partial span set, because a partial sweep looks exactly
like a clean document to every caller downstream. No error message and no log
line ever quotes the text being scanned.

**Aho-Corasick, not a replace loop.** Detokenization is one pass over the
document regardless of vault size. A `strings.Replace` per token would be
`O(tokens × document)` on the write path of every tool call.

## Detection

Two analyzers run in a chain:

- **Regex** (always on, no dependencies): private key blocks (PEM, OpenSSH,
  PGP, and truncated blocks with no footer), AWS access keys and secrets,
  Anthropic / OpenAI / GitHub (classic and fine-grained) / Slack / Google keys,
  JWTs, `Authorization:` and `Bearer` credentials, a generic catch-all for any
  credential-named key (`POSTGRES_PASSWORD=`, `"password":`, `db.password:`),
  emails, IPv4 (octet-validated), MACs, card numbers (Luhn-gated), IBANs,
  multi-label internal hostnames, home directories.
- **Presidio** (optional, via `PRESIDIO_URL`): the semantic entities a regex
  cannot see — people, organisations, locations.

Without Presidio the sweep is regex-only and **will not redact names**. The
service warns about this on every startup that leaves `PRESIDIO_URL` empty, and
`PRESIDIO_REQUIRED=true` makes that a startup error instead.

With Presidio configured, there is no regex-only fallback: while Presidio is
unreachable `/v1/tokenize` returns 502 and `/readyz` returns 503.

Overlaps are constant — the generic rule and the specific rule fire on the same
line — and are resolved longest-span-wins, deterministically, so identical input
always produces an identical surrogate set.

## Configuration

| Variable | Default | Notes |
| :--- | :--- | :--- |
| `LISTEN_ADDR` | `127.0.0.1:8081` | Non-loopback is refused; plaintext is POSTed here |
| `ALLOW_NON_LOOPBACK` | `false` | Only behind mTLS, and think hard first |
| `VAULT_PATH` | `/var/lib/llm-hasher/vault.db` | Put it on the SATA sandbox SSD |
| `VAULT_KEY` / `VAULT_KEY_FILE` | generated at 0600 | 32 bytes, hex. A new key orphans every stored mapping |
| `TOKEN_SECRET` / `TOKEN_SECRET_FILE` | generated at 0600 | Defines the surrogate namespace |
| `MAPPING_TTL` | `24h` | From last use (tokenize or detokenize), not from creation |
| `PURGE_INTERVAL` | `10m` | When the TTL actually deletes rows |
| `PRESIDIO_URL` | *(empty)* | Empty means regex-only detection |
| `PRESIDIO_REQUIRED` | `false` | `true` refuses to start without `PRESIDIO_URL` |
| `MIN_SCORE` | `0.4` | Detection confidence floor |
| `TOKEN_STYLE` | `preserving` | Or `marked`, which emits an obvious `<TYPE_hash>` |
| `ENABLED_ENTITIES` | *(all)* | Comma-separated allow list |
| `DISABLED_ENTITIES` | *(none)* | Subtracted after the allow list |
| `MAX_BODY_BYTES` | `16777216` | |
| `LOG_LEVEL` | `info` | |

Boolean variables accept `true/false`, `1/0`, `yes/no`, `on/off`; anything else
is a startup error rather than a silent `false`.

## Build and run

```bash
podman build -t localhost/llm-hasher:1.0.0 --build-arg VERSION=1.0.0 .
```

The build runs `go vet` and the full test suite, so a regression fails the image
rather than the deployment.

```bash
podman run --rm --network=host \
  --read-only --cap-drop=ALL --security-opt no-new-privileges \
  -v llm-hasher-vault:/var/lib/llm-hasher \
  -e PRESIDIO_URL=http://127.0.0.1:5001 \
  localhost/llm-hasher:1.0.0
```

Normally started from `src/compose/sovereign-stack.yml` rather than by hand.

## Tests

```bash
go test ./...
```

The load-bearing ones: `internal/pipeline` asserts a config file goes out
scrubbed and comes back byte-identical; `internal/detok` covers the
leftmost-longest matching that keeps one surrogate from being cut in half by a
shorter one; `internal/vault` covers the collision retry, TTL expiry, concurrent
resolution, and that a vault opened with the wrong key decrypts nothing.

## Related

- [C4 Model - Implementation Decisions](../../Architecture/C4%20Model%20-%20Implementation%20Decisions.md) — why this is a service and not a library
- [C4 Model](../../Architecture/C4%20Model.md) — the architecture it implements
- `../sovereign-mcp-filesystem/` — the file-path client
- `../sovereign-ai-gateway/` — the chat-path client
