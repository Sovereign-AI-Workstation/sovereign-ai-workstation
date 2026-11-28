---
type: runbook
scope: Operations
subject: "git ai — commit messages from a local model"
artifact: git-ai-runbook
status: partially-tested
owner: Valdemar Lemche
concepts: [local-ai, inference, egress, developer-experience]
tags: [runbook, automation, local-ai, ollama, git]
knowledge_tier: OPERATIONAL
source_type: synthesis
sources:
  - "src/git-ai/git-ai-commit"
  - "src/git-ai/Makefile"
  - "src/ansible/roles/git_ai/"
  - "Operator Reference"
date: 2026-10-17
title: git ai — commit messages from a local model
---

# git ai — commit messages from a local model

`git ai` sends the **staged** diff to Ollama on loopback, gets a drafted commit
message back, and opens it in `$EDITOR`. You review, save, and the commit happens;
quit without saving and nothing is committed.

**Status: PARTIALLY TESTED.**

| What | Where tested | Result |
|---|---|---|
| Script: guards, retry, dry run, commit, Ollama down | mock Ollama, scratch repo | pass |
| Script: 404 / model-not-found path | `quantum`, 2026-10-17 | pass (listed models) |
| Script: successful generation | `quantum` | **not yet confirmed** |
| `roles/git_ai`: check mode writes nothing, apply, idempotent re-run (changed=0) | scratch `HOME`, ansible-core + community.general 13.5.0, mock Ollama | pass |
| `roles/git_ai`: model not pulled → fails before any write; cloud model / non-loopback endpoint refused; Ollama down fails | same | pass |
| `roles/git_ai`: `alias.cm` keep (warns) / repoint / absent | same | pass |
| `roles/git_ai` inside `playbooks/apps.yml` (play-level `become`) | `ansible-lint` + `--syntax-check` only | lint clean; **not run** |
| `make git-ai` on `quantum` | — | **not run** (installed by hand on 2026-10-17) |

## 1. Install

There is one install path: `roles/git_ai`, part of the `apps` step.

```bash
cd "/srv/projects/second-brain/Sovereign AI Workstation/src/ansible"
make plan-git-ai     # --check --diff, changes nothing
make git-ai          # converge only this role
# or, as part of the full sequence: make   (the apps step includes git_ai)
```

`make install` in `src/git-ai/` does the same thing as `make git-ai`.

**Blast radius:** user state only, namely `~/.local/bin/git-ai-commit`, `alias.ai` and the
`[ai]` section of `~/.gitconfig`, plus `alias.cm` if you set `git_ai_cm_alias` to `repoint` or `absent`.
No packages, no services. `sudo -v` is needed only because `apps.yml` gathers
facts with `become`; every role task runs as you.

**Order:** the role checks the endpoint, the model and Ollama before it writes anything. If
any check fails, the run stops and `~/.gitconfig` is left untouched.

Override in `inventory/host_vars/quantum.yml`:

| Variable | Default | Git config key |
|---|---|---|
| `git_ai_model` | `qwen38-27b-text-32k:latest` | `ai.model` |
| `git_ai_num_ctx` | `32768` | `ai.numCtx` |
| `git_ai_max_chars` | `24000` | `ai.maxChars` |
| `git_ai_endpoint` | `http://127.0.0.1:{{ ports.ollama }}` | `ai.endpoint` |
| `git_ai_cm_alias` | `keep` | `alias.cm`: `keep` (warn) / `repoint` / `absent` |
| `git_ai_verify_model` | `true` | fail if Ollama is down or the model isn't pulled |

Keep `git_ai_num_ctx` equal to the context the model was created with
(`src/ollama-modelfiles/`). A mismatch makes Ollama reload the model on every call.

## 2. Verify

```bash
make check
```

Checks: the installed script matches `src/`, `alias.ai` is set, Ollama answers on
the endpoint, the configured model is pulled. Warns if `alias.cm` still points at
GitHub Copilot (see §5). Exits non-zero on any FAIL.

## 3. Use

```bash
git add -p
git ai                  # draft → editor → commit
git ai -n               # print the draft only
git ai -y               # commit without the editor
git ai -m gemma4:26b    # one-off model override
git ai --amend -s       # unknown args pass through to git commit
```

The draft follows the style of the last 10 commit subjects (Conventional Commits
only if the repo already uses them). The draft is kept in
`.git/AI_COMMIT_EDITMSG` until the next run.

## 4. Model choice

Use an instruction-tuned chat model. On `quantum` (2026-10-17 `ollama list`):

| Use | Model | Note |
|---|---|---|
| default | `qwen38-27b-text-32k:latest` | best instruction-following on the host; thinking is disabled per request |
| faster | `gemma4:26b` | not benchmarked |
| don't | `*-embedding`, `bge-*`, `nomic-*`, rerankers | not chat models |
| don't | `qwen2.5-coder:1.5b-base` | base model, ignores instructions |
| don't | `*-vl` | vision models, no gain here |

No latency or quality benchmark has been recorded. Use `local-model-ops` conventions if one is
needed.

## 5. Egress and failure behaviour

- **Loopback only.** Endpoints other than `127.0.0.1`, `localhost` or `[::1]` are
  refused. curl runs with `--noproxy '*'`, so `HTTPS_PROXY` cannot reroute it.
- **No Ollama cloud models.** Any tag containing `cloud` is refused, because those
  run on ollama.com (invariant 1).
- **Fail closed.** Nothing staged, Ollama down, non-200, empty reply: exit 1, no
  commit.
- **Excluded from the prompt:** `*.lock`, `package-lock.json`, `*.min.*`, `*.svg`.
  Large diffs are cut at `ai.maxChars`.
- **Open item:** the pre-existing `alias.cm`
  (`gh copilot suggest … $(git diff --staged)`) sends staged diffs to GitHub
  Copilot without the gateway or tokenization. That breaks invariant 1. Set
  `git_ai_cm_alias: repoint` or `absent` in host_vars. The default `keep` only
  warns. Decision pending.

## 6. Troubleshooting

| Symptom | Cause | Fix |
|---|---|---|
| `HTTP 404: model '…' not found` | model not pulled | pick one from the printed list, `git config --global ai.model <tag>` |
| `HTTP 000 … Connection refused` | Ollama down | `systemctl status ollama` → `workstation-triage` |
| Slow first call, fast after | model load | expected; `keep_alive` is 10 min |
| Every call slow | `ai.numCtx` ≠ model's baked context | align `NUM_CTX` |
| `<think>` text in draft | model ignored `think:false` | stripped automatically; report if it isn't |

## 7. Rollback

```bash
cd "/srv/projects/second-brain/Sovereign AI Workstation/src/git-ai" && make uninstall
```

Removes the script, `alias.ai` and the `[ai]` section. `alias.cm` is left as it is.
To stop it coming back, also remove `- {role: git_ai, ...}` from
`playbooks/apps.yml`. Otherwise the next `make` (the apps step) reinstalls it.
A pre-change copy of the config is at `~/.gitconfig.bak-20261017`.

## 8. Drift

Kept in step, 2026-10-17:

- `src/git-ai/git-ai-commit` is the only copy of the script. The role copies it, and the
  `apps` step re-runs when it changes, because it is a Makefile input.
- `roles/git_ai` is the only install implementation. `src/git-ai/Makefile install`
  delegates to it.
- `playbooks/apps.yml`, `src/ansible/Makefile` (`apps` inputs, `git-ai`,
  `plan-git-ai`). Backups: `*.2026-10-17-1230.bak`.

- `src/ansible/README.md` lists the role.
