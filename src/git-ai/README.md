# git-ai

`git ai` drafts a commit message for the staged diff with a **local** Ollama model and
opens it in `$EDITOR` before committing. Runbook: [git-ai-runbook](../../Automation/git-ai-runbook.md).

| File | Purpose |
|---|---|
| `git-ai-commit` | the script; installed to `~/.local/bin/git-ai-commit` by `roles/git_ai` |
| `Makefile` | `make install` (runs the role), `make check`, `make uninstall` |
| `../ansible/roles/git_ai/` | the install: script, `alias.ai`, `[ai]` config, `alias.cm` policy |

Status: script tested against a mock Ollama; 404 path confirmed on quantum 2026-10-17;
role tested in a scratch HOME with ansible-core + community.general 13.5.0; neither
the role nor the success path confirmed on quantum.
