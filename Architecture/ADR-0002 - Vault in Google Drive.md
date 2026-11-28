---
type: note
scope: Architecture
subject: "ADR-0002 — The Sovereign AI Workstation vault lives in Google Drive; the code lives in its own repository"
artifact: adr
status: accepted
owner: Valdemar Lemche
concepts:
  - knowledge-vault
  - egress-control
  - google-drive
  - git
  - data-classification
tags: [architecture, adr, vault, google-drive, egress, invariant-6]
knowledge_tier: NORMATIVE
source_type: decision
sources:
  - "Operator Reference"
  - "[Risk Register](Risk%20Register.md)"
  - "[ADR-0001 - OpenClaw Operating Envelope](ADR-0001%20-%20OpenClaw%20Operating%20Envelope.md)"
  - "Project doc: Vault-code split plan 2026-10-24 (supersedes Vault-code split plan 2026-10-20)"
  - "Operator decision, 24 Oct 2026 (chat): whole vault in Drive; git dir outside Drive; code history filtered and force-pushed; Automation/ with the code"
  - "Live host 24 Oct 2026: directory listings of the vault, the Drive copy and /srv/projects; .git/config; .gitignore; roles/gdrive, roles/openclaw, roles/automation, roles/boundary defaults"
date: 2026-10-24
aliases: [ADR-0002, Vault in Google Drive]
title: ADR-0002 - Vault in Google Drive
---

# ADR-0002 — The vault lives in Google Drive; the code lives in its own repository

## Status

**Accepted**, 2026-10-24, by the operator. Implemented by `src/vault-split/vault-split` and the 2026-10-24 changes to `roles/gdrive`, `roles/openclaw`, `roles/automation`, `roles/onedrive` and `roles/workstation_init`. **Untested on quantum.** Supersedes decisions D1 and D3 of the 20 Oct split plan, which kept the vault on local ext4 and published only an allowlisted subset.

This is the first written piece of the missing data-classification and egress policy (Operator Reference §6, "§4.1"). It rules on one path only: the vault to Google Drive.

## Context

- One git repository (`LemcheNET/workstation`) held both the Obsidian notes and the code (`src/`, `Automation/`), checked out at `/srv/sync/ObsidianVaults/Sovereign AI Workstation`.
- Google Drive syncs both ways between `/srv/sync/GoogleDrive` and My Drive with `rclone bisync` every 15 minutes (`roles/gdrive`). A stale copy of the whole tree (about 1 Sep 2026, no `.git`) already sits in `My Drive/Obsidian Vaults/Sovereign AI Workstation`, **including the three plugin settings files that hold credentials**.
- Three `.obsidian/plugins/*/data.json` files hold credentials (Local REST API key and certificate, MCP-tools tokens). They are tracked in git and have been pushed to GitHub.
- Drive is cloud **storage**, not a cloud model, so Invariant 1 does not cover it. Like OneDrive (Risk Register §32), it is a plaintext path to a third party that bypasses the gateway and tokenization.

## Decision

1. **The vault's work tree lives in Google Drive**, at `/srv/sync/GoogleDrive/Obsidian Vaults/Sovereign AI Workstation` (`vault_path`). The whole vault is synced, including the Operator Reference, the Risk Register and `Review/`. Google holds them in plaintext.
2. **Never uploaded** (bisync filters, `gdrive_vault_excludes`): the `.git` gitfile, `.obsidian/plugins/*/data.json`, `.obsidian/workspace*.json`, `.vscode/`. A missing filters file stops the sync (fail closed).
3. **The vault's git dir lives outside Drive**, at `/srv/projects/workstation-vault.git` (`vault_git_dir`). `vault_path/.git` is a gitfile pointing to it. Git objects and lock files never enter the two-way sync. Remote: `LemcheNET/workstation-vault`, **private**.
4. **The code lives in `LemcheNET/workstation`**, checked out at `/srv/projects/workstation` (`repo_path`): `src/`, `Automation/` (runbooks and change records stay in the same commit as the code they describe), `README.md`, `.gitignore`. Its history is filtered to those paths and force-pushed.
5. **Both histories are purged of the plugin settings and workspace files**, and the three credentials are **rotated before** the push. Purging alone does not help: clones, forks and the stale Drive copy already hold the old values.
6. **What must never be written into the vault**, because it now goes to Google: secrets of any kind (Invariant 4 already forbids it), raw corpora, unredacted personal data, tokenized-session transcripts or surrogate mappings, and anything a client or employer classifies above internal. Such material goes to `/srv/projects`, `/srv/datalake` or `/srv/corpora`, which are not synced.
7. `roles/gdrive` refuses a vault inside the Drive tree unless `gdrive_vault_inside: true`, and with it refuses a git dir or code repo inside the Drive tree.

## Consequences

- **Accepted residual risk:** Google, and anyone who gets the Google account, reads the full design of the host, including its open defects and the locations of its credentials (not their values). Risk Register §39.
- Two-way sync means an edit on another device (phone, web) reaches the vault within 15 minutes, and conflicts resolve as newer wins, with the loser kept as `<name>.conflictN`. Git shows both.
- The vault's history no longer depends on Drive's revision history; H16 can close once `ai-obsidian-sync` (or hand commits) runs against `vault_git_dir`.
- OpenClaw reads the vault and the repo through two read-only binds. The vault's parent folder (`Obsidian Vaults`, which holds other vaults) is no longer bound (`roles/openclaw`).
- Wikilinks from notes into `src/` and `Automation/` break in Obsidian; `vault-split check` lists them for rewriting as GitHub URLs.
- **Coupled exposure (not decided here):** both git dirs sit under `/srv/projects`, which the Filesystem MCP server mounts read-write for the cloud-path tool loop. Risk Register §40, plan decision D7.

## Alternatives considered

- **Local vault, one-way publication of an allowlist** (20 Oct plan). Keeps sensitive notes off Google. Rejected by the operator on 24 Oct in favour of the whole vault in Drive.
- **Whole vault minus sensitive folders.** Splits the vault across two places, which Obsidian handles badly.
- **`.git` inside the Drive folder** (as the Reframe vault does today). bisync would sync pack files and lock files independently; a conflict or a partial sync corrupts the repository.
- **No git, Drive revisions only.** Limited retention, no meaningful history; H16 stays open.

## Roll-out and verification

`src/vault-split/README.md`. Becomes verified when `vault-split verify` passes and OpenClaw's drift pack cites `vault/…` and `repo/…` paths after `make openclaw`.
