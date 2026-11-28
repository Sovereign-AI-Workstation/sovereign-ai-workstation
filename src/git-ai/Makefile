# git-ai — local-model commit messages (`git ai`).
#
#   make install     converge roles/git_ai (= make -C ../ansible git-ai)
#   make check       verify script, alias, config, Ollama reachability and model presence
#   make uninstall   remove the script, alias.ai and ai.* config
#
# Install has ONE implementation: the Ansible role. Defaults (model, num_ctx,
# alias.cm handling) live in ../ansible/roles/git_ai/defaults/main.yml;
# override them in inventory/host_vars/quantum.yml, not here.
# Status: check/uninstall tested in a scratch HOME; UNTESTED on quantum.

SHELL    := /bin/bash
PREFIX   ?= $(HOME)/.local/bin
ENDPOINT ?= http://127.0.0.1:11434
BIN      := $(PREFIX)/git-ai-commit

.PHONY: install check uninstall
.DEFAULT_GOAL := install

install:
	$(MAKE) -C ../ansible git-ai

check:
	@ok=1; \
	cmp -s git-ai-commit $(BIN) && echo "ok   script installed and current" || { echo "FAIL $(BIN) missing or differs from src (make install)"; ok=0; }; \
	[[ "$$(git config --global --get alias.ai)" == *git-ai-commit* ]] && echo "ok   alias.ai" || { echo "FAIL alias.ai not set"; ok=0; }; \
	m=$$(git config --global --get ai.model); e=$$(git config --global --get ai.endpoint || echo $(ENDPOINT)); \
	echo "info ai.model=$$m ai.numCtx=$$(git config --global --get ai.numCtx) ai.endpoint=$$e"; \
	tags=$$(curl -fsS --noproxy '*' --connect-timeout 3 "$$e/api/tags" 2>/dev/null) \
	  && echo "ok   Ollama reachable at $$e" || { echo "FAIL Ollama not reachable at $$e"; ok=0; }; \
	[[ -n "$$tags" ]] && { jq -e --arg m "$$m" '[.models[].name]|index($$m)' <<<"$$tags" >/dev/null \
	  && echo "ok   model $$m is pulled" || { echo "FAIL model $$m not pulled"; ok=0; }; }; \
	cm=$$(git config --global --get alias.cm || true); \
	[[ "$$cm" == *copilot* ]] && echo "WARN alias.cm sends staged diffs to GitHub Copilot (cloud egress, invariant 1)"; \
	(( ok ))

uninstall:
	rm -f $(BIN)
	-git config --global --unset alias.ai
	-git config --global --remove-section ai
