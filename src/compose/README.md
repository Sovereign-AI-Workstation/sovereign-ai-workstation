---
aliases: [Sovereign Stack, Container Sandbox Stack]
tags: [podman, compose, container, deployment]
title: Container Sandbox Stack
linter-yaml-title-alias: Container Sandbox Stack
---

# Container Sandbox Stack

`sovereign-stack.yml` provisions the rootless Podman layer of [[Architectural
Overview]]: the tokenization middleware, the gateway, Presidio, Databunker,
Acra, and the offline diagramming trio.

Bare metal stays bare metal. Ollama, LM Studio and ComfyUI need direct ROCm
access with no virtualization tax on the PCIe path; Caddy and `step-ca` are the
perimeter and must come up before anything they front.

## Before the first `up`

**1 — Redirect the Podman graphroot to the SATA sandbox SSD**, so container
writes stay off the OS NVMe:

```bash
mkdir -p /var/lib/containers/sandbox
```

Then in `~/.config/containers/storage.conf`:

```toml
[storage]
driver = "overlay"
graphroot = "/var/lib/containers/sandbox"
```

**2 — Provision the upstream API key and the env file** outside the vault. The
vault is git-synced, and `/srv/projects` is an NTFS mount whose `fmask` makes
every file readable by every local user regardless of `chmod`, so neither the
key nor the `.env` (which holds `DATABUNKER_MASTERKEY`) belongs in it:

```bash
# The directories, the env file and its CREDENTIALS_DIR line are created by
# roles/containers (make boundary). The only manual step is the key itself,
# written without it reaching shell history:
read -rs KEY && printf '%s' "$KEY" > ~/.config/sovereign-stack/credentials/anthropic.key && unset KEY
chmod 600 ~/.config/sovereign-stack/credentials/anthropic.key
```

`CREDENTIALS_DIR` has no default; compose refuses to start without it. The
gateway runs with `userns_mode: keep-id` as `SOVEREIGN_UID` so it can read that
0600 file and reach the Podman socket.

**3 — Enable the rootless Podman socket**, which the gateway uses to start the
Filesystem MCP server as a sibling container:

```bash
systemctl --user enable --now podman.socket
```

**4 — Build the Filesystem MCP server image**, since the gateway's manifest
refers to it by tag:

```bash
podman build -t localhost/sovereign-mcp-filesystem:1.0.0 ../sovereign-mcp-filesystem
```

## Running

```bash
podman-compose --env-file ~/.config/sovereign-stack/env -f sovereign-stack.yml up -d
```

`llm-hasher` waits for Presidio to report healthy (up to about a minute while
the spaCy model loads), and the gateway waits for `llm-hasher`.

Acra sits behind a `crypto` profile because it cannot start without generated
keys; run `acra-keymaker` into `./acra/acra-keys` first, then:

```bash
podman-compose --env-file ~/.config/sovereign-stack/env -f sovereign-stack.yml --profile crypto up -d
```

## Checking it came up

```bash
curl -s http://127.0.0.1:8081/readyz | jq        # llm-hasher; 503 while Presidio is down
curl -s http://127.0.0.1:8080/readyz | jq        # gateway
curl -s http://127.0.0.1:8080/v1/tools | jq      # did the MCP subprocess start?
```

A round trip through the boundary, without involving a model:

```bash
curl -s -X POST http://127.0.0.1:8081/v1/tokenize \
  -H 'content-type: application/json' \
  -d '{"text":"AWS_ACCESS_KEY_ID=AKIAIOSFODNN7EXAMPLE","session_id":"smoke"}' | jq
```

The `text` in the response is what a cloud model would see. Feed it back to
`/v1/detokenize` with the same `session_id` and the original returns.

## The network model

Two tiers, and the split is deliberate.

**Host networking** for `llm-hasher` and `gateway`. Both bind `127.0.0.1` and
both refuse to start on any other interface. Host networking is what makes
"loopback" mean *the host's* loopback, so the Caddyfile, the MCP manifest and the
bare-metal Ollama daemon all agree on one address space.

**Bridge with loopback-published ports** for everything else. Every mapping
carries a `127.0.0.1:` prefix. Dropping it puts a PII scanner and a credential
vault on the LAN.

## Port map

Kept in step with `../caddy/Caddyfile`. The two entries that moved from the
original design are marked.

| Port | Service | Where |
| ---: | :--- | :--- |
| 443 / 80 | Caddy | bare metal |
| 8080 | sovereign-ai-gateway | host net, loopback, behind mTLS |
| 8081 | llm-hasher | host net, loopback, **never proxied** |
| 11434 | Ollama | bare metal |
| 5001 | Presidio Analyzer | bridge |
| 5002 | Presidio Anonymizer | bridge |
| 3000 | Databunker | bridge |
| 8090 | Structurizr Lite | bridge — *was 8080, collided with the gateway* |
| 8000 | Kroki | bridge |
| 8017 | Niolesk | bridge |
| 9393 | Acra | bridge, `crypto` profile |

## What holds recoverable secrets

Two volumes, and both deserve the same care as a private key:

- `vault-data` — `llm-hasher`'s surrogate map, plus the AES key it generated on
  first boot if you did not supply one.
- `databunker-data` — the upstream API keys.

The `llm-hasher` mapping TTL is 24h from last use, so the exposure window is
bounded; shorten `MAPPING_TTL` to narrow it further.

## Related

- [Architectural Overview](../../Architecture/Architectural%20Overview.md) — the four execution layers this is layer 2 of
- [C4 Model - Implementation Decisions](../../Architecture/C4%20Model%20-%20Implementation%20Decisions.md#d5) — the port map and the 8080 collision
- `../llm-hasher/README.md`, `../sovereign-ai-gateway/README.md`

## App pods (Open WebUI, AnythingLLM, Open Notebook)

`apps/*.yml` are generated from the apps' Quadlet templates; see
[the apps README](apps/README.md). `make compose` in `src/ansible` regenerates
them, `make compose-check` detects drift.
