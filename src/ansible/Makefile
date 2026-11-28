# quantum — convergence in dependency order.
#
#   make            converge everything that is not yet converged: platform, then ai
#   make platform   hardware, boot and desktop only (runbook Phase 11; no AI, no API key prompt)
#   make ai         ROCm onward: inference, agents, perimeter, boundary, apps … (runbook Phase 12)
#   make plan       dry-run every step (--check --diff), change nothing
#   make plan-platform / make plan-ai   the same, one tier
#   make status     what is converged, pending a reboot, or not yet run
#   make rocm       one step (and anything before it that is not done)
#   make ollama     the inference step (Ollama units, /etc/default/ollama); make plan-ollama first
#   make redo-rocm  forget a step's state so the next make re-runs it
#   make drift      every applied step: its converge dry run, in sync or not (read-only)
#   make audit      drift, then the live verify tags of every step found in sync
#   make drift-rocm / make audit-rocm   the same, one step
#   make reconcile  re-converge the steps the last drift/audit found drifted
#
# Re-run `make` after every reboot: steps that needed one verify themselves and
# the sequence continues. A step re-runs on its own when its playbook, its
# roles or host_vars change. Guarded steps show their diff and ask before
# applying; YES_GUARDED=1 skips the question.
#
# Not in `make`, on purpose:
#   storage-corpora, storage-projects: roles/storage_identity still encodes the
#      pre-18-Oct ntfs3 layout. The q_* LUKS/LVM volumes were built by hand
#      (reinstall runbook Phase 10); the role is rewritten under runbook 0.3.
#   onedrive: waits for roles/inbound_scan (runbook 0.5) and open decision 15.
#      `make onedrive` still runs it on demand.
#   gdrive: same footing as onedrive (inbound_scan, decision 15). `make gdrive`.
#   libvirt: on demand (the Windows VM is "just in case"). `make libvirt`.
#   D2 (Ollama off root): /srv/models is its own ext4 LV since 18 Oct. Set
#      ollama_run_unprivileged: true in host_vars as its own change (Invariant 7);
#      `make` then re-runs inference.
#   biopass-remove: rollback of the abandoned Biopass (replaced by Howdy). Needed
#      once, before `make howdy`, only if Biopass is still installed.
#   podman-rootless: moves the graphroot, which holds the hasher keys (H10/D11).
#      `make podman-rootless H10_SETTLED=1` once that migration is planned.
#   models: ~60 GiB of `ollama create` copies. `make models`.
#   verify-models: loads every catalogue model in turn (evicts the preload).
#
# Status: UNTESTED on quantum.

SHELL        := /bin/bash
# The Ansible virtualenv is put on PATH here, so `make` works from any shell
# without `. ~/.virtualenvs/ansible/bin/activate` first.
ANSIBLE_VENV ?= $(HOME)/.virtualenvs/ansible
export PATH  := $(if $(wildcard $(ANSIBLE_VENV)/bin/ansible-playbook),$(ANSIBLE_VENV)/bin:,)$(PATH)
.DEFAULT_GOAL:= all
STATE        ?= $(HOME)/.local/state/quantum-ansible
S            := $(STATE)/stamps
RUN          := bin/converge
COMMON_DEPS  := ansible.cfg inventory/hosts.yml inventory/host_vars/quantum.yml
roles         = $(shell find $(addprefix roles/,$(1)) -type f 2>/dev/null)

# Order. Each step waits for the one before it (order-only), but re-runs only
# when its own inputs change. Two tiers (2026-10-18, reinstall runbook 0.10):
# the platform (hardware, boot, desktop) converges before anything from ROCm on.
PLATFORM_STEPS := common tmp openlinkhub boot bluetooth howdy
AI_STEPS       := rocm inference agents perimeter boundary speech apps init tetragon monitoring
# onedrive, gdrive and libvirt are steps (make <step>, redo-<step>, status) but in neither tier.
STEPS          := $(PLATFORM_STEPS) $(AI_STEPS) onedrive gdrive libvirt
# Stamped on demand, outside both tiers and `make`.
ONDEMAND_STEPS := lemonade llama-moe hermes models podman-rootless biopass-remove
AUDIT_STEPS    := $(STEPS) $(filter-out $(STEPS),$(ONDEMAND_STEPS))

# What each step runs: playbook (under playbooks/) and arguments. One table for
# the converge recipes, `make plan` and `make drift`, so a dry run checks
# exactly what converge applies (2026-10-20; before, plan kept its own copy).
PLAY_common          := base.yml --tags common
PLAY_tmp             := tmp.yml
PLAY_openlinkhub     := openlinkhub.yml -e confirm_apply=true
PLAY_boot            := boot.yml
PLAY_bluetooth       := bluetooth.yml
PLAY_howdy           := howdy.yml -e confirm_apply=true
PLAY_rocm            := rocm.yml -e rocm_clean_reinstall=true
PLAY_inference       := inference.yml --skip-tags models
PLAY_agents          := agents.yml
PLAY_perimeter       := perimeter.yml -e pki_allow_init=true
PLAY_boundary        := boundary.yml
PLAY_speech          := speech.yml
PLAY_apps            := apps.yml
PLAY_init            := init.yml
PLAY_tetragon        := tetragon.yml
PLAY_monitoring      := monitoring.yml
PLAY_onedrive        := onedrive.yml
PLAY_lemonade        := lemonade.yml
PLAY_llama-moe       := llama-moe.yml
PLAY_hermes          := hermes.yml
PLAY_models          := inference.yml --tags models
PLAY_podman-rootless := base.yml --tags podman
PLAY_biopass-remove  := biopass.yml -e confirm_apply=true -e biopass_state=absent -e biopass_purge_user_data=true
PLAY_gdrive          := gdrive.yml
PLAY_libvirt         := libvirt.yml

# Live checks per step: the tags `make audit` runs for real once the dry run
# found the step in sync. Most verify tasks are skipped under --check, so
# `make drift` alone proves the config, not that the services work. Steps
# without an entry have no tagged verify tasks yet (see `make audit` output).
VFY_tmp         := tmp-verify
VFY_openlinkhub := preflight,verify
VFY_boot        := verify
VFY_howdy       := preflight,verify
VFY_rocm        := rocm-verify
VFY_inference   := ollama-verify
VFY_agents      := openclaw-verify
VFY_tetragon    := tetragon-verify
VFY_onedrive    := onedrive-preflight,onedrive-verify
VFY_hermes      := hermes-preflight,hermes-verify
VFY_gdrive      := gdrive-preflight,gdrive-verify
VFY_libvirt     := libvirt-preflight,libvirt-verify
audit_spec = "$(1)|$(PLAY_$(1))|$(VFY_$(1))"

.PHONY: all platform ai plan plan-platform plan-ai storage-corpora storage-projects status prereqs verify-models compose compose-check update update-check update-rollback models podman-rootless biopass-remove ollama plan-ollama redo-ollama openclaw plan-openclaw redo-openclaw lemonade plan-lemonade redo-lemonade llama-moe plan-llama-moe redo-llama-moe plan-speech plan-tmp hermes plan-hermes verify-hermes redo-hermes plan-onedrive verify-onedrive plan-gdrive verify-gdrive plan-libvirt verify-libvirt git-ai plan-git-ai drift audit reconcile $(STEPS) $(addprefix redo-,$(STEPS)) $(addprefix drift-,$(AUDIT_STEPS)) $(addprefix audit-,$(AUDIT_STEPS))
all: platform ai
	@echo "quantum is converged."
platform: $(addprefix $(S)/,$(PLATFORM_STEPS))
	@echo "platform tier converged."
ai: $(addprefix $(S)/,$(AI_STEPS))
	@echo "ai tier converged."

# bin/prereqs skips the Anthropic key prompt for the platform tier (runbook 0.14).
# Target-specific, so it is inherited by everything platform pulls in. Under a
# plain `make`, prereqs runs once, from the platform side: enter the key with
# bin/prereqs itself (runbook 12.1).
platform plan-platform: export PREREQS_SECRETS := 0

prereqs:
	@bin/prereqs

$(S)/common: playbooks/base.yml $(call roles,common) $(COMMON_DEPS) | prereqs
	@$(RUN) $@ playbooks/$(PLAY_common)

# /tmp tmpfs size (H5, 2026-10-21, roles/tmp_tmpfs): the /tmp fstab row and a
# live remount to tmp_size. No reboot. Guarded: edits fstab. Owns the /tmp line
# alone; storage_identity no longer declares it.
$(S)/tmp: playbooks/tmp.yml $(call roles,tmp_tmpfs) $(COMMON_DEPS) | prereqs $(S)/common
	@$(RUN) --guarded $@ playbooks/$(PLAY_tmp)
plan-tmp: | prereqs
	@sudo -v
	@ansible-playbook playbooks/tmp.yml --check --diff

$(S)/rocm: playbooks/rocm.yml $(call roles,rocm apparmor_gpu) $(COMMON_DEPS) | prereqs $(addprefix $(S)/,$(PLATFORM_STEPS))
	@$(RUN) --guarded --reboot $@ playbooks/$(PLAY_rocm)

$(S)/inference: playbooks/inference.yml $(call roles,ollama ollama_cpu apparmor_gpu) $(COMMON_DEPS) | prereqs $(S)/rocm
	@$(RUN) $@ playbooks/$(PLAY_inference)

$(S)/agents: playbooks/agents.yml $(call roles,openclaw automation) $(COMMON_DEPS) | prereqs $(S)/inference
	@$(RUN) $@ playbooks/$(PLAY_agents)

# The first run creates the CA root key; never again while a CA exists.
$(S)/perimeter: playbooks/perimeter.yml $(call roles,pki caddy) $(COMMON_DEPS) ../caddy/Caddyfile | prereqs $(S)/agents
	@$(RUN) --guarded $@ playbooks/$(PLAY_perimeter)

# The images are built from ../<context>; a source change must re-run the step
# (2026-10-15: before, only roles and host_vars did, so a gateway fix alone left
# the old image running and the step "converged").
srcs = $(shell find $(addprefix ../,$(1)) \( -name .git -o -name node_modules -o -name dist -o -name build-test \) -prune -o -type f -print 2>/dev/null)
$(S)/boundary: playbooks/boundary.yml $(call roles,boundary) $(call srcs,llm-hasher sovereign-ai-gateway sovereign-mcp-filesystem) $(COMMON_DEPS) | prereqs $(S)/perimeter
	@$(RUN) --guarded $@ playbooks/$(PLAY_boundary)

# Local speech (2026-10-16, roles/speech): Speaches on 127.0.0.1:8030, CPU, for
# Open Notebook's transcription and podcasts. Guarded: the warm-up opens egress
# once (Hugging Face model download), then the service runs on an Internal=true
# network. A no-op while speech_enabled is false. Rollback: set it false, `make
# apps` (unwires Open Notebook), then systemctl --user disable --now speech;
# rm ~/.config/containers/systemd/speech.{container,network}.
$(S)/speech: playbooks/speech.yml $(call roles,speech apps_base) $(COMMON_DEPS) | prereqs $(S)/boundary
	@$(RUN) --guarded $@ playbooks/$(PLAY_speech)
plan-speech: | prereqs
	@sudo -v
	@ansible-playbook playbooks/speech.yml --check --diff

$(S)/apps: playbooks/apps.yml $(call roles,apps_base open_webui anythingllm open_notebook continue_dev git_ai) $(COMMON_DEPS) ../git-ai/git-ai-commit | prereqs $(S)/speech
	@$(RUN) $@ playbooks/$(PLAY_apps)

$(S)/init: playbooks/init.yml $(call roles,workstation_init) $(COMMON_DEPS) ../workstation-init/workstation-init.sh | prereqs $(S)/apps
	@$(RUN) $@ playbooks/$(PLAY_init)

$(S)/tetragon: playbooks/tetragon.yml $(call roles,tetragon) $(COMMON_DEPS) | prereqs $(S)/init
	@$(RUN) --guarded $@ playbooks/$(PLAY_tetragon)

$(S)/monitoring: playbooks/monitoring.yml $(call roles,monitoring_host monitoring_stack apps_base) $(COMMON_DEPS) | prereqs $(S)/tetragon
	@$(RUN) $@ playbooks/$(PLAY_monitoring)

$(S)/openlinkhub: playbooks/openlinkhub.yml $(call roles,openlinkhub) $(COMMON_DEPS) | prereqs $(S)/common
	@$(RUN) --guarded $@ playbooks/$(PLAY_openlinkhub)

# storage_identity targets the pre-18-Oct layout (ntfs3 Projects/Corpora, the old
# labels and serials). Refuse rather than let it assert or rewrite a layout that
# no longer exists. Rewritten under reinstall runbook 0.3.
storage-corpora storage-projects:
	@echo "Refusing: roles/storage_identity still encodes the pre-18-Oct ntfs3 layout (reinstall runbook 0.3, 0.12)."; exit 1

# One reboot per boot-path change, so a failed boot names its cause.
$(S)/boot: playbooks/boot.yml $(call roles,boot_plymouth) $(COMMON_DEPS) | prereqs $(S)/common $(S)/openlinkhub
	@$(RUN) --guarded --reboot $@ playbooks/$(PLAY_boot)

$(S)/bluetooth: playbooks/bluetooth.yml $(call roles,bluetooth_hid) $(COMMON_DEPS) | prereqs $(S)/boot
	@$(RUN) --guarded --reboot $@ playbooks/$(PLAY_bluetooth)

# Howdy (IR face unlock, screen locker). Waits on common only. Refuses to run
# while Biopass is still installed. The dlib build takes minutes.
$(S)/howdy: playbooks/howdy.yml $(call roles,howdy ir_emitter) $(COMMON_DEPS) requirements.yml | prereqs $(S)/common
	@$(RUN) --guarded $@ playbooks/$(PLAY_howdy)

# OneDrive (2026-10-16, roles/onedrive): abraunegg/onedrive from OBS (pinned
# to that origin) + OneDriveGUI AppImage (sha256), profiles seeded for
# operator. Waits on common only. Guarded: adds a third-party apt repository.
# After the first run, sign in once per profile in OneDriveGUI.
# Rollback: ansible-playbook playbooks/onedrive.yml -e onedrive_state=absent
$(S)/onedrive: playbooks/onedrive.yml $(call roles,onedrive) $(COMMON_DEPS) | prereqs $(S)/common
	@$(RUN) --guarded $@ playbooks/$(PLAY_onedrive)
plan-onedrive: | prereqs
	@sudo -v
	@ansible-playbook playbooks/onedrive.yml --check --diff
verify-onedrive: | prereqs
	@sudo -v
	@ansible-playbook playbooks/onedrive.yml --tags onedrive-preflight,onedrive-verify

# Google Drive (2026-10-20, roles/gdrive): pinned rclone (sha256) in /opt/rclone,
# `rclone bisync` from a systemd user timer, ~/GoogleDrive bound from
# /srv/sync/GoogleDrive in fstab like OneDrive and Dropbox. Waits on common
# only. Guarded: edits fstab. After the first run, create the gdrive: remote
# once with `rclone config`, then `make redo-gdrive gdrive` to enable the timer.
# Rollback: ansible-playbook playbooks/gdrive.yml -e gdrive_state=absent
$(S)/gdrive: playbooks/gdrive.yml $(call roles,gdrive) $(COMMON_DEPS) | prereqs $(S)/common
	@$(RUN) --guarded $@ playbooks/$(PLAY_gdrive)
plan-gdrive: | prereqs
	@sudo -v
	@ansible-playbook playbooks/gdrive.yml --check --diff
verify-gdrive: | prereqs
	@sudo -v
	@ansible-playbook playbooks/gdrive.yml --tags gdrive-preflight,gdrive-verify

# libvirt/KVM (2026-10-20, roles/libvirt): system-mode libvirt for the Windows 11
# guest. Pools on q_vm (/srv/vm/images = pool `default`, /srv/vm/iso), OVMF
# Secure Boot + swtpm, libvirt-sock gated by polkit (admin_user kept out of the
# libvirt group), NAT network off (guests use passt), tcp/tls sockets masked,
# then a transient smoke guest. Waits on common only. Guarded: a root daemon
# that writes AppArmor profiles per guest, and the access model changes.
# Rollback: ansible-playbook playbooks/libvirt.yml -e libvirt_state=absent
$(S)/libvirt: playbooks/libvirt.yml $(call roles,libvirt) $(COMMON_DEPS) | prereqs $(S)/common
	@$(RUN) --guarded $@ playbooks/$(PLAY_libvirt)
plan-libvirt: | prereqs
	@sudo -v
	@ansible-playbook playbooks/libvirt.yml --check --diff
verify-libvirt: | prereqs
	@sudo -v
	@ansible-playbook playbooks/libvirt.yml --tags libvirt-preflight,libvirt-verify

# Step names as targets, and redo-<step>.
$(STEPS): %: $(S)/%
$(addprefix redo-,$(STEPS)): redo-%:
	@rm -fv $(S)/$* $(S)/$*.reboot-pending

# --- Ollama shortcuts (2026-10-10) -------------------------------------------------
# `ollama` is the `inference` step under a name that says what it touches:
# binary, /etc/default/ollama (first deploy only), units, AppArmor profile,
# smoke test. It restarts Ollama when the unit changes, which unloads models.
# Not --guarded, so it applies without asking: run plan-ollama first.
ollama: inference
redo-ollama: redo-inference
plan-ollama: | prereqs
	@sudo -v
	@ansible-playbook playbooks/inference.yml --skip-tags models --check --diff

# --- OpenClaw shortcuts (2026-10-14, ADR-0001) ---------------------------------------
# `openclaw` is the `agents` step: pinned Node + lockfile install, openclaw.json
# (validated by OpenClaw), gateway token, AppArmor profile (complain), unit,
# then verify (readiness, egress probe, one agent turn, security audit) and the
# automation sync. Not --guarded: run plan-openclaw first. The Tetragon policy
# that goes with it is in the guarded `tetragon` step.
openclaw: agents
redo-openclaw: redo-agents
plan-openclaw: | prereqs
	@sudo -v
	@ansible-playbook playbooks/agents.yml --check --diff

# --- git ai (2026-10-17, roles/git_ai) ------------------------------------------
# User-level only (~/.local/bin, ~/.gitconfig); part of the `apps` step, and
# runnable alone because it needs nothing that `apps` waits for.
# Runbook: Automation/git-ai-runbook.md.
git-ai: | prereqs
	@sudo -v
	@ansible-playbook playbooks/apps.yml --tags git_ai
plan-git-ai: | prereqs
	@sudo -v
	@ansible-playbook playbooks/apps.yml --tags git_ai --check --diff

# --- Lemonade (2026-10-15, roles/lemonade) ------------------------------------------
# Image generation (sd-cpp) on 127.0.0.1:13305. Not in `make`: on demand only.
# Guarded: the warm-up opens egress once (model + backend download), then the
# service runs on an Internal=true network. Refuses while Ollama holds too much
# VRAM (`ollama stop <model>` first). Rollback: systemctl --user disable --now
# lemonade; rm ~/.config/containers/systemd/lemonade.{container,network}.
lemonade: | prereqs $(S)/inference
	@$(RUN) --guarded $(S)/lemonade playbooks/$(PLAY_lemonade)
plan-lemonade: | prereqs
	@sudo -v
	@ansible-playbook playbooks/lemonade.yml --check --diff
redo-lemonade:
	@rm -fv $(S)/lemonade

# --- MoE with experts in RAM (2026-10-16, roles/llama_moe) ---------------------
# gemma4:26b as gemma4-26b-moe-ram on 127.0.0.1:11436 via Ollama's bundled
# llama-server, all experts in RAM (~3.5 GiB VRAM), resident beside the chat
# model. Not in `make`. Guarded. Re-run after every Ollama upgrade (it uses
# Ollama's binary and ROCm runtime). Rollback:
# ansible-playbook -K playbooks/llama-moe.yml -e llama_moe_state=absent
llama-moe: | prereqs $(S)/inference
	@$(RUN) --guarded $(S)/llama-moe playbooks/$(PLAY_llama-moe)
plan-llama-moe: | prereqs
	@sudo -v
	@ansible-playbook playbooks/llama-moe.yml --check --diff
redo-llama-moe:
	@rm -fv $(S)/llama-moe

# --- Hermes Agent (2026-10-15, roles/hermes_agent) --------------------------------
# Nous Research Hermes Agent, CLI only, as user `hermes` in a per-session
# systemd sandbox. Runtime reach: the gateway on loopback (Claude tokenized,
# local models) and GitHub's published ranges, enforced by the nftables uid
# fence `inet hermes_fence`, loaded before anything runs as hermes. Install-time
# egress (root): GitHub + PyPI (uv.lock). Not in `make`. Guarded. bin/hermes-pin
# pins commit, uv and the model on first use. The GitHub token is asked
# (hidden) on first apply; rotate with `make hermes ROTATE=1`.
# Start a session: `hermes`. Rollback: Automation/hermes-agent-change-record.md.
hermes: | prereqs $(S)/boundary
	@bin/hermes-pin
	@$(RUN) --guarded $(S)/hermes playbooks/$(PLAY_hermes) $(if $(filter 1,$(ROTATE)),-e hermes_rotate_token=true)
plan-hermes: | prereqs
	@bin/hermes-pin
	@sudo -v
	@ansible-playbook playbooks/hermes.yml --check --diff
verify-hermes: | prereqs
	@sudo -v
	@ansible-playbook playbooks/hermes.yml --tags hermes-verify,hermes-preflight
redo-hermes:
	@rm -fv $(S)/hermes

# --- Outside the default sequence -------------------------------------------------
models: | prereqs $(S)/inference
	@$(RUN) $(S)/models playbooks/$(PLAY_models)

# Model catalogue check (2026-10-15, roles/ollama/tasks/catalogue_verify.yml):
# capabilities per role, every chat/vision model loaded alone and required 100%
# on the GPU, one inline image through the gateway to each vision model, and the
# same image to a claude-* name, which must be refused. Evicts the preloaded
# model while it runs and loads it again at the end. Read-only otherwise.
verify-models: | prereqs $(S)/apps
	@sudo -v
	@ansible-playbook playbooks/inference.yml --tags verify-models --skip-tags ollama-verify

# Biopass was dropped 2026-10-07: libcamera exposes the BRIO as one camera with
# no GREY (IR) stream, so it never authenticated. Howdy replaces it. This is the
# rollback only, never part of `make`: absent also strips linux-enable-ir-emitter
# lines from PAM, which Howdy uses too, so run it BEFORE `make howdy`, never after.
# Howdy's preflight refuses to run while Biopass is installed.
biopass-remove: | prereqs $(S)/common
	@$(RUN) --guarded $(S)/biopass-remove playbooks/$(PLAY_biopass-remove)

podman-rootless: | prereqs $(S)/common
	@[ "$(H10_SETTLED)" = 1 ] || { echo "Refusing: the graphroot holds the hasher keys (H10/D11). H10_SETTLED=1 once migrated."; exit 1; }
	@$(RUN) --guarded $(S)/podman-rootless playbooks/$(PLAY_podman-rootless)

# --- Compose files for the app pods (2026-10-14) -----------------------------------
# ../compose/apps/*.yml are GENERATED from the Quadlet templates of open_webui,
# anythingllm and open_notebook (playbooks/compose.yml + bin/quadlet-to-compose).
# Not a convergence step: nothing is deployed, no sudo. Run `make compose` after
# any change to those roles' templates, role defaults or host_vars, and commit
# the result with the change. `make compose-check` exits 1 when they are stale.
compose: | prereqs
	@ansible-playbook playbooks/compose.yml
compose-check: | prereqs
	@ansible-playbook playbooks/compose.yml -e compose_check=true

# --- Updates (2026-10-14) ------------------------------------------------------------
# Containers only: Open WebUI, AnythingLLM, Open Notebook, SurrealDB (capped at v2)
# and the monitoring stack. Latest *stable* tag per update-manifest.yml; the new
# digest is read from the registry (trust on first use), so read the release
# notes it lists. Not touched: perimeter/boundary images (guarded), Ollama, ROCm,
# apt, models.
#   make update-check     look only, change nothing
#   make update           look, show old -> new, ask, back up, apply, converge
#   make update-rollback  restore the pins from before the last update
# `make update` edits host_vars, and every step above depends on host_vars, so the
# next plain `make` re-runs them all (idempotent; guarded steps ask again).
update-check: | prereqs
	@STATE=$(STATE) bin/update --check
update: | prereqs
	@sudo -v
	@STATE=$(STATE) bin/update
update-rollback: | prereqs
	@sudo -v
	@STATE=$(STATE) bin/update --rollback

# --- Read-only ----------------------------------------------------------------------
PLAN_PLATFORM := $(foreach s,$(PLATFORM_STEPS),"$(PLAY_$(s))")
PLAN_AI       := $(foreach s,$(AI_STEPS),"$(PLAY_$(s))")
plan_loop = for p in $(1); do \
	  echo "===== $$p"; ansible-playbook playbooks/$$p --check --diff 2>&1 | grep -E '^(TASK|changed|fatal|quantum +:)|^[-+]{3}' ; \
	done
plan: plan-platform plan-ai
plan-platform: | prereqs
	@sudo -v
	@$(call plan_loop,$(PLAN_PLATFORM))
plan-ai: | prereqs
	@sudo -v
	@$(call plan_loop,$(PLAN_AI))

status:
	@for s in $(STEPS); do \
	  if   [ -f $(S)/$$s.reboot-pending ]; then st="applied, reboot pending"; \
	  elif [ -f $(S)/$$s ]; then st="converged $$(date -r $(S)/$$s '+%F %H:%M')"; \
	  else st="not run"; fi; printf '  %-17s %s\n' $$s "$$st"; done

# --- Drift and verification (2026-10-20, bin/audit) ----------------------------------
# Covers every step with a stamp: both tiers, onedrive, and the on-demand steps
# (lemonade, llama-moe, hermes, models, podman-rootless, biopass-remove, gdrive).
#   drift      each applied step's converge dry run (PLAY_<step>, --check --diff):
#              in sync, DRIFT (the tasks that would change) or FAILED. Changes
#              nothing, touches no stamp. Exit 1 on any drift or failure.
#   audit      drift, then, for steps found in sync, their VFY_<step> tags run
#              LIVE (readiness, AppArmor labels, smoke tests, egress probes; the
#              OpenClaw check runs one local agent turn, inference loads the
#              default model). A drifted step is never run live.
#   reconcile  forget the stamps of the steps the last run listed as drifted and
#              converge them through bin/converge (dry run, diff, guarded steps ask).
# Reports and logs: $(STATE)/audit/latest/. Neither drift nor audit runs
# bin/hermes-pin, so a hermes check uses the pins already in host_vars.
drift: | prereqs
	@bash bin/audit $(STATE) $(foreach s,$(AUDIT_STEPS),$(call audit_spec,$(s)))
audit: | prereqs
	@bash bin/audit --verify $(STATE) $(foreach s,$(AUDIT_STEPS),$(call audit_spec,$(s)))
$(addprefix drift-,$(AUDIT_STEPS)): drift-%: | prereqs
	@bash bin/audit $(STATE) $(call audit_spec,$*)
$(addprefix audit-,$(AUDIT_STEPS)): audit-%: | prereqs
	@bash bin/audit --verify $(STATE) $(call audit_spec,$*)
reconcile:
	@f=$(STATE)/audit/latest/drifted; \
	if [ ! -s "$$f" ]; then echo "Nothing to reconcile: no drift in the last run (make drift)."; exit 0; fi; \
	steps=$$(cat "$$f"); echo "Re-converging: $$steps"; \
	for s in $$steps; do rm -fv $(S)/$$s; done; \
	$(MAKE) --no-print-directory $$steps
