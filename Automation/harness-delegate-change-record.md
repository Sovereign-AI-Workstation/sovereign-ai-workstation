---
type: runbook
scope: Operations
subject: "Change record — Harness NextGen Delegate on quantum (outbound-only, dedicated user, local builds)"
artifact: harness-delegate-change-record
status: withdrawn
owner: Valdemar Lemche
concepts: [ci-cd, delegate, rootless-podman, quadlet, nftables, secrets, egress, supply-chain]
tags: [runbook, change-record, automation, harness, podman, quadlet]
knowledge_tier: OPERATIONAL
source_type: synthesis
sources:
  - "https://developer.harness.io/docs/platform/delegates/delegate-reference/docker-delegate-environment-variables/"
  - "https://developer.harness.io/docs/platform/delegates/secure-delegates/delegate-read-only-file-system-config-guide"
  - "https://developer.harness.io/docs/continuous-integration/use-ci/set-up-build-infrastructure/define-a-docker-build-infrastructure"
  - "https://developer.harness.io/release-notes/delegate.md"
  - "Live host 2026-10-15: ~operator/.config/containers/systemd/, ~/.config/sovereign-caddy/Caddyfile, /etc/default/ollama"
  - "Operator Reference §2, §3, §8, §9.5 · [Risk Register](../Architecture/Risk%20Register.md) §4, §21, §22–24"
date: 2026-10-15
title: Harness Delegate change record
---

# Change: Onboard Harness Delegate on quantum

> **Withdrawn 2026-10-15, never applied.** The requirement is a local agent harness with no runtime dependency except Claude (through the gateway) and GitHub; the Harness SaaS delegate needs app.harness.io. Superseded by [hermes-agent-change-record](hermes-agent-change-record.md). Code moved to `src/ansible/_superseded/harness-delegate-2026-10-15/`; Makefile, host_vars, Risk Register and Operator Reference restored from the `2026-10-15-1803` backups. The loopback-fence and `user@<uid>` confinement design below is reused there.

- **Intent:** a Harness NextGen Delegate on `quantum`, registered to the **personal** Harness account, able to run pipeline steps **and local container builds**. **Done** means `make harness` ends with V1–V8 green, the delegate shows **Connected** in Harness, and V6 (a test pipeline) passes.
- **Class:** **Guarded.** No boundary component is touched, but it adds remote-executed code with a container engine, new key material and new egress while no egress policy exists (§4.1).
- **Code of record:** `src/ansible/roles/harness_delegate`, `playbooks/harness.yml`, `bin/harness-prereqs`, Makefile targets `plan-harness`, `harness`, `verify-harness`, `redo-harness`. **Untested on quantum** (syntax-checked, templates rendered, nft ruleset parsed with `nft -c`).

## Decisions (2026-10-15)

| # | Decision | Consequence |
| :- | :--- | :--- |
| D1 | Harness.io CI/CD delegate (not an agent harness) | — |
| D2 | **Accept** the `DELEGATE_TOKEN` env-var exception to Invariant 4 | Risk Register §23 |
| D3 | **Personal** Harness account, `https://app.harness.io` | Account ID in host_vars (not a secret). Change `harness_manager_url` if the wizard shows another cluster |
| D4 | **Local builds: yes** | Redesign below; Risk Register §22, §24 |
| D5 | Delivered as an Ansible role behind one guarded make target | Only manual inputs: account ID (once), digest confirmation (once), token (hidden, once) |

## Why not Harness's "local runner" build infrastructure

Harness CI's local runner needs the delegate on `--net=host` and the `harness-docker-runner` binary run with `sudo` on the host, listening on port 3000. On quantum that is three violations at once: the delegate would see every loopback service (Invariant 5), a root process would execute pipeline code, and `:3000` is Databunker. Rejected.

**Instead:** builds run through the `harness` user's **own** rootless Podman socket, mounted into the delegate with a pinned `podman-remote` static client (`podman` and `docker` on its PATH). Use them from Shell Script steps (`podman build`, `podman push`). Never `operator`'s socket.

## Design

```mermaid
flowchart LR
  H[Harness SaaS<br/>app.harness.io] <-- outbound HTTPS --> D
  subgraph U["user@&lt;uid&gt;.service — user harness<br/>InaccessiblePaths, CPU/mem/task caps"]
    D[harness-delegate<br/>ro rootfs, caps dropped] -- unix socket --> P[podman.socket<br/>harness rootless]
    P --> B[build containers]
  end
  F{{nftables inet harness_confine<br/>uid harness + subuids → lo: reject<br/>except DNS 127.0.0.53/54}}
  U -. Requires .-> F
  B -. blocked .-> L[(loopback: Ollama, LM Studio,<br/>llm-hasher, gateway, Databunker, Caddy…)]
  D -. blocked .-> L
```

1. **Dedicated system user `harness`**, home `/var/lib/harness` (0700), no shell, no supplementary groups (asserted: no `render`, `video`, `sudo`), subuids `300000–365535` (preflight refuses overlaps).
2. **Loopback fence (coupled fix, Invariant 7).** A separate uid does not stop a pipeline from starting a `--network=host` container, and Ollama, LM Studio and `llm-hasher` are unauthenticated on loopback. `/etc/harness/confine.nft` rejects everything the harness uid and its subuid range send to `lo`, except DNS to the stub resolver. Traffic to the host's own LAN address also goes through `lo`, so Caddy is fenced too. Loaded by `harness-confine.service`.
3. **Fail closed.** `user@<uid>.service` gets a drop-in with `Requires=harness-confine.service`: no fence, no user manager, so no socket, no delegate and no builds. The delegate's `ExecStartPre` probes every port in `ports:` and refuses to start if any answers.
4. **Host data hidden.** `/srv/projects` and `/srv/corpora` are ntfs3 with `fmask=0133`, so world-readable. The same drop-in sets `InaccessiblePaths` on the data mounts, `/home`, `/var/lib/containers`, `/var/lib/ollama` and `/etc/step-ca`, so a build container cannot bind-mount them.
5. **Caps for the whole user** (delegate plus build containers): `CPUQuota=600%`, `MemoryHigh=6G`, `MemoryMax=8G`, `TasksMax=4096`. The delegate container itself has 1 CPU, 2 GB and 512 pids.
6. **Delegate container:** digest-pinned `26.10.90203.minimal`, read-only rootfs, `/tmp` and `/writable` on tmpfs, `DropCapability=ALL`, `NoNewPrivileges`, `User=0` (= host uid `harness`, the socket owner), no `PublishPort`, no Caddy site, never on `sovereign-sandbox.network`.
7. **Storage:** graphroot under `/var/lib/harness` on the root SSD, with a weekly prune timer and a start refusal below 20 % free (Risk Register §24).

## Invariants

| Invariant | Status |
| :--- | :--- |
| 1 — cloud models only via the gateway | ✅ The fence makes `:8080`, `:8081`, `:11434` and `:1234` unreachable to the harness uid range (V5). |
| 3 — loopback-only listeners | ✅ No listener at all (V3). |
| 4 — no secrets in files, units, env or the vault | ⚠️ Accepted exception D2: the token exists only as a container env var, via a Podman secret (V4). |
| 5 — loopback is not trusted | ✅ The design does not rely on loopback trust. It blocks loopback for this uid. |
| 6 — no egress/classification policy | ⚠️ Still open. The delegate has unrestricted internet egress. Personal account only; **no employer data or employer pipelines on this host** until §4.1 exists. |
| 7 — coupled fixes | ✅ The socket is enabled only after the fence and the confinement, and the user manager Requires the fence. |

## Procedure

```bash
cd "/srv/projects/second-brain/Sovereign AI Workstation/src/ansible"
make plan-harness     # asks for the account ID once, pins the digest and podman-remote, then dry run
sudo timeshift --create --comments "pre: Harness Delegate onboarding"
make harness          # guarded: shows the diff, asks, applies; asks for the token (hidden) on first apply
```

Get the token from Harness UI → Account Settings → Delegates → Tokens. `make harness` creates the user, loads the fence, confines the user manager, installs `podman-remote`, enables the socket, stores the token, pulls the pinned image, installs the Quadlet and prune timer, starts the delegate, then runs verification. Re-run `make verify-harness` at any time (read-only).

## Verification (automated in `tasks/verify.yml`)

| # | Check | Expected |
| :- | :--- | :--- |
| V1 | `harness-delegate.service` | active |
| V2 | Delegate log, then Harness UI → Delegates | `quantum` **Connected**, tags `quantum, sovereign, podman-build` (UI check is manual) |
| V3 | Listening sockets owned by the harness uid | none |
| V4 | `podman inspect harness-delegate` | read-only rootfs, zero effective caps, token value absent |
| V5 | From a `--network=host` container: connect to every port in `ports:` | all fail, and the `lo_rejects` counter moved |
| V6 | Test pipeline, delegate selector `quantum`: Shell Script `id; df -h /; podman build -t t - <<<'FROM docker.io/library/alpine:3.22'` | succeeds; root filesystem is read-only (manual) |
| V7 | `podman run -v /srv/projects:/x …  ls /x` as harness | empty or fails |
| V8 | `podman version` inside the delegate | server version = host Podman |

## Rollback

**Trigger:** V3, V5 or V7 fails, the delegate crash-loops, or any unexpected access.

```bash
sudo systemctl --user -M harness@ disable --now harness-delegate.service harness-prune.timer podman.socket
sudo rm /var/lib/harness/.config/containers/systemd/harness-delegate.container
sudo -u harness XDG_RUNTIME_DIR=/run/user/$(id -u harness) podman secret rm harness_delegate_token
# Harness UI: revoke the token, delete the delegate
# Optional full removal (deletes the user's images and build cache):
sudo loginctl disable-linger harness
sudo systemctl stop user@$(id -u harness).service
sudo rm -r /etc/systemd/system/user@$(id -u harness).service.d
sudo systemctl disable --now harness-confine.service && sudo rm /etc/systemd/system/harness-confine.service /etc/harness/confine.nft
sudo userdel -r harness && sudo sed -i '/^harness:/d' /etc/subuid /etc/subgid
sudo systemctl daemon-reload
```

Disable the fence only after the user manager is stopped. Rollback is manual and **untested**.

## Sync

- [x] `src/ansible`: role, playbook, `bin/harness-prereqs`, Makefile targets, host_vars block (backups `*.2026-10-15-1803.bak`).
- [x] Operator Reference: §3 row, §8 row, §9.5 block, changelog (vault copy and project doc).
- [x] Risk Register: §22–24, §21 amended.
- [ ] Handbook Ch 04: add a delegate section once applied and verified.
- [ ] Change `status` to `applied` after the first green `make harness`, with the measured results.

## Open points

- `InaccessiblePaths` and `CPUQuota` on `user@.service` are untested with rootless Podman on this systemd version. If the user manager fails to start, check `journalctl -u user@<uid>` first.
- `User=0` assumes the minimal image tolerates running as container root. If Harness requires a specific uid, switch to `UserNS=keep-id` and re-run V4 and V8.
- Delegate egress allowlist (Harness manager, log service, registries) when the D5 nftables egress work lands.
- Whether a Harness account holding employer work may ever target this host. It needs the §4.1 classification policy first.
