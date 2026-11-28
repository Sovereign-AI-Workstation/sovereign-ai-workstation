---
type: runbook
scope: Operations
subject: "Change record — Hermes Agent on quantum (fenced to the gateway and GitHub)"
artifact: hermes-agent-change-record
status: ready
owner: Valdemar Lemche
concepts: [agent-harness, egress, nftables, systemd-sandbox, tokenization, supply-chain]
tags: [runbook, change-record, automation, hermes, agent]
knowledge_tier: OPERATIONAL
source_type: synthesis
sources:
  - "https://hermes-agent.nousresearch.com/docs/getting-started/quickstart"
  - "https://hermes-agent.nousresearch.com/docs/getting-started/installation"
  - "https://hermes-agent.nousresearch.com/docs/integrations/providers"
  - "https://hermes-agent.nousresearch.com/docs/user-guide/configuration"
  - "https://hermes-agent.nousresearch.com/docs/reference/toolsets-reference"
  - "https://github.com/NousResearch/hermes-agent (Dockerfile: uv.lock, Python deps)"
  - "src/sovereign-ai-gateway/README.md (OpenAI /v1/chat/completions only; images refused on the cloud route, D9)"
  - "Operator Reference §3, §8, §9.5 · [Risk Register](../Architecture/Risk%20Register.md) §4, §21, §22–24 · [ADR-0001 - OpenClaw Operating Envelope](../Architecture/ADR-0001%20-%20OpenClaw%20Operating%20Envelope.md)"
date: 2026-10-15
title: Hermes Agent change record
---

# Change: Hermes Agent on quantum

- **Intent:** a local agent harness (Nous Research Hermes Agent, CLI) that Valdemar starts with `hermes`. At runtime it can reach exactly two things: the sovereign gateway on loopback (Claude, tokenized, plus local models) and GitHub. **Done** means `make hermes` ends with the sandbox probe all PASS, and a manual session completes one turn on the Claude model and one `git clone` from GitHub.
- **Class:** **Guarded.** Adds an agent that executes shell commands, a new uid with an egress fence, a sudoers rule and a GitHub token. No boundary component is touched; the gateway is used as-is.
- **Supersedes:** [harness-delegate-change-record](harness-delegate-change-record.md) (Harness SaaS delegate, withdrawn, never applied).
- **Code of record:** `src/ansible/roles/hermes_agent`, `playbooks/hermes.yml`, `bin/hermes-pin`, Makefile `plan-hermes`, `hermes`, `verify-hermes`, `redo-hermes`. **Untested on quantum.** Static checks only: `--syntax-check`, yamllint, templates rendered, `nft -c` on the ruleset, set population exercised in a network namespace, `bash -n`.

## Decisions (2026-10-15)

| # | Decision | Consequence |
| :- | :--- | :--- |
| H1 | Agent harness = **Hermes Agent** | MIT, Python, OpenAI-compatible custom endpoint, so it fits the gateway as-is (Claude Code would need an Anthropic `/v1/messages` route first) |
| H2 | Runtime dependencies: **gateway + GitHub only** | nftables uid fence; web, browser, image/video/TTS, connectors, skills catalogue and messaging toolsets disabled |
| H3 | **PyPI allowed at install time only**, hash-locked by the repo's `uv.lock` | Install runs as root outside the fence. Source, uv and managed Python come from GitHub. No Node, Chromium or ffmpeg bundles (`hermes pm` not used) |
| H4 | **Claude main model, local auxiliary** | Hermes refuses < 64K context and the local route serves 32K, so the main model is a `claude-*` name. Compression and summaries go to `qwen3.8:27b` (`default_chat_model`), vision to `qwen3-vl:8b` (the gateway refuses images on the cloud route, D9) |
| H5 | **Dedicated workspace only:** `/srv/datalake/hermes/work` | Vault, `/srv/projects`, `/srv/corpora`, `/home` and the service data stores are hidden from sessions |

## Design

```mermaid
flowchart LR
  OP[operator: hermes] -- sudo -n --> RUN[/usr/local/sbin/hermes-run/]
  RUN -- refuses if fence absent --> S
  subgraph S["transient unit hermes-session-*  (uid hermes)<br/>ProtectSystem=strict · ProtectHome · InaccessiblePaths<br/>RW: /var/lib/hermes, /srv/datalake/hermes/work"]
    H[Hermes CLI<br/>/opt/hermes/venv, root-owned]
  end
  H -- 127.0.0.1:8080 --> GW[sovereign gateway]
  GW -- claude-*: tokenized --> A[(Anthropic)]
  GW -- other names --> OL[(Ollama)]
  H -- tcp 443/22 --> GH[(GitHub ranges<br/>api.github.com/meta)]
  F{{nftables inet hermes_fence<br/>skuid hermes: lo → :8080 + DNS only<br/>off-host → GitHub sets only<br/>else reject}}
  F -. enforces .- S
```

1. **User `hermes`**, system account, no shell, no supplementary groups (asserted), no subuids (no container engine). `$HOME=/var/lib/hermes` (0700), `HERMES_HOME=/var/lib/hermes/home`.
2. **Fence (`/etc/hermes/fence.nft`, `hermes-fence.service`).** Matches by socket owner uid, so it covers Hermes, its terminal tool, subagents and every child process. Loopback: `127.0.0.1:8080` and the stub resolver only. Ollama, LM Studio, `llm-hasher`, Databunker, Caddy and the rest are rejected (Invariant 5). Off-host: GitHub's published `git`, `api` and `web` ranges on tcp 443/22, loaded by `hermes-fence-refresh` (daily timer; last known ranges reloaded at boot; empty = fail closed). Everything else is rejected and counted.
3. **Fail closed.** `hermes-run` refuses to start if the fence table is not loaded or `/srv/datalake` is not the ext4 volume, and the session unit has `Requires=hermes-fence.service`.
4. **Per-session sandbox.** Each `hermes` call is a transient systemd unit: `ProtectSystem=strict`, `ProtectHome=yes`, `PrivateTmp`, `PrivateDevices` (no GPU), `NoNewPrivileges`, write access only to its state and the workspace, data stores in `InaccessiblePaths`, memory/CPU/task caps.
5. **Install** (root, outside the fence): pinned commit cloned from GitHub into `/opt/hermes/src-<c12>`, `uv sync --frozen` into `/opt/hermes/venv-<c12>`, managed Python. The project itself is an **editable** install: upstream refuses to build a wheel (first apply failed on this, 2026-10-15). The venv imports from the root-owned `src-<c12>`, which is byte-compiled as root. Root-owned and not writable by `hermes` (asserted), so `hermes update` cannot change it. Updates: blank `hermes_commit`, `make hermes`.
6. **Configuration** (`config.yaml`, re-asserted by every `make hermes`): provider `custom` at the gateway, context lengths pinned (stops OpenRouter and models.dev lookups), auxiliary models local, `.env` empty. The fence holds even if the file is changed.
7. **GitHub token** (optional): fine-grained PAT, entered hidden on first apply, stored at `/etc/credstore/hermes.github-token` (root 0600), given to each session via `LoadCredential=` and read by git's credential helper. Never in env, config, unit files or the vault (Invariant 4).

## Invariants

| Invariant | Status |
| :--- | :--- |
| 1 — cloud models only via the gateway, `enforce` | ✅ The only off-host route is GitHub. Claude is reached only at `127.0.0.1:8080`. Residual: GitHub hosts models too (§25) |
| 2 — fail closed | ✅ No fence, no session. Empty GitHub set = no GitHub, not open |
| 3 — loopback-only listeners | ✅ No listener (CLI only; messaging gateway and API server not used) |
| 4 — no secrets in files, units, env, vault | ✅ Token via `LoadCredential=`; probe asserts no secret-looking env |
| 5 — loopback is not trusted | ✅ Fence rejects every loopback port but the gateway's |
| 6 — no classification policy | ⚠️ Workspace content sent to a `claude-*` model leaves the host tokenized, like every other app. The policy is still missing (§4.1) |
| 7 — coupled fixes | ✅ Fence loaded and asserted before anything runs as `hermes` |

## Procedure

```bash
cd "/srv/projects/second-brain/Sovereign AI Workstation/src/ansible"
make plan-hermes      # pins on first use (commit, uv, model name), then dry run
sudo timeshift --create --comments "pre: Hermes Agent"
make hermes           # guarded: diff, ask, apply, GitHub token prompt (hidden, Enter skips), verify
hermes                # new login first, so the hermes group applies to the workspace
```

## Verification (`make verify-hermes`, inside the same sandbox a session gets)

| Check | Expected |
| :--- | :--- |
| Runs as `hermes` | PASS |
| `127.0.0.1:8080` | reachable |
| Every other port in `ports:` on loopback | fenced |
| `https://api.anthropic.com`, `https://pypi.org`, `1.1.1.1:443` | fenced |
| `git ls-remote` on the Hermes repo | reachable |
| Inaccessible paths and `/home` | hidden |
| Workspace writable; `/etc` and `/opt/hermes` read-only | PASS |
| No secret-looking env var | PASS |
| `hermes --version` | prints |
| Fence counters `lo_rejects`, `wan_rejects` | both moved (the probes hit the rules) |
| **Manual:** one turn on the Claude model; `git clone` of a repo the token allows | answer arrives; gateway log shows the cloud route |

## Rollback

```bash
sudo rm /etc/sudoers.d/hermes /usr/local/bin/hermes /usr/local/sbin/hermes-run
sudo systemctl disable --now hermes-fence-refresh.timer hermes-fence.service   # only after no session runs
sudo rm /etc/systemd/system/hermes-fence{,-refresh}.{service,timer} 2>/dev/null; sudo systemctl daemon-reload
sudo rm -r /opt/hermes /var/cache/hermes /etc/hermes /var/lib/hermes-fence
sudo rm /etc/credstore/hermes.github-token        # and revoke it on GitHub
sudo gpasswd -d operator hermes; sudo userdel hermes   # /var/lib/hermes and the workspace stay until deleted deliberately
```

**Untested.** Removing the fence first would leave a running session unfenced, so stop sessions first.

## Sync

- [x] `src/ansible`: role, playbook, `bin/hermes-pin`, Makefile targets, host_vars block (backups `*.2026-10-15-1930.bak`).
- [x] Risk Register §22–25 · Operator Reference §3, §8, §9.5 (vault copy and project doc).
- [ ] Handbook Ch 04: add an agent-harness section once applied and verified. Ch 06 ("harness state") is generated draft; this record is the code of record.
- [ ] Set `status: applied` with the measured probe output after the first green run.

## Open points (unverified against the installed version)

- Config keys `auxiliary.<task>.{provider,base_url,model}` and `providers.<name>.models.<id>.context_length` are from the docs, not from the pinned commit. Check `hermes config` output after install.
- Whether the default dependency set (no extras) is enough. If `hermes --version` fails on a missing module, add the extra to `hermes_extras`.
- Whether Hermes rewrites `config.yaml` at start. If it does, `make hermes` reports drift every run.
- Compression on a 32K local model may fail on very long sessions. If so, pin compression to the Claude model (it is then tokenized like the rest).
- `systemd-run -p Requires=` on a transient unit is expected to work on systemd 258+; `hermes-run` checks the fence itself either way.
- An ADR is probably warranted (agent with shell access plus cloud model), like ADR-0001 for OpenClaw.
