---
type: runbook
scope: Operations
subject: "Change record — local speech service (STT + TTS) for Open Notebook"
artifact: speech-change-record
status: ready
owner: Valdemar Lemche
concepts: [speech-to-text, text-to-speech, open-notebook, egress, rootless-podman, quadlet]
tags: [runbook, change-record, automation, speech, open-notebook]
knowledge_tier: OPERATIONAL
source_type: synthesis
sources:
  - "https://github.com/speaches-ai/speaches (v0.8.3: Dockerfile, src/speaches/config.py, routers/models.py; docs/usage/{speech-to-text,text-to-speech}.md), read 2026-10-16"
  - "ghcr.io/speaches-ai/speaches tag list and 0.8.3-cpu OCI index digest, read 2026-10-16"
  - "https://github.com/lfnovo/open-notebook v1.15.0: api/routers/models.py, open_notebook/ai/models.py, open_notebook/ai/key_provider.py; main: docs/5-CONFIGURATION/environment-reference.md, read 2026-10-16"
  - "https://github.com/lfnovo/esperanto main: providers/profile_mixin.py (_resolve_base_url), providers/{stt,tts}/openai_compatible.py, read 2026-10-16"
  - "Hugging Face API: deepdml/faster-whisper-large-v3-turbo-ct2, Systran/faster-whisper-medium, speaches-ai/Kokoro-82M-v1.0-ONNX, read 2026-10-16"
  - "Operator Reference §3, §6 MOD-1, §8, §9 · [Risk Register](../Architecture/Risk%20Register.md) §21, §26, §27–28"
date: 2026-10-16
title: Local speech service change record
---

# Change: local speech service (STT + TTS) for Open Notebook

- **Intent:** Open Notebook can transcribe audio and video sources and render podcast audio, with both done on quantum. Closes MOD-1 for Open Notebook. **Done** means `make speech` ends with the TTS→STT round trip passing offline. `make apps` then registers both models and sets Open Notebook's two speech default slots. Finally, one audio source added in the Open Notebook UI is transcribed.
- **Class:** **Guarded.** The service is new and is not a boundary service. But the warm-up opens egress to Hugging Face once, and the Open Notebook pod gets a network change, which means a restart.
- **Code of record:** `src/ansible/roles/speech`, `playbooks/speech.yml`, step `speech` in the Makefile (between `boundary` and `apps`, guarded), plus `plan-speech`, `redo-speech`. Coupled edits:
  - `roles/open_notebook`: Quadlet env, pod pasta forward, `tasks/models.yml`, `defaults`
  - `inventory/host_vars/quantum.yml`: `ports.speech`, `speech_*`
  - `bin/prereqs`: pin loop
  - `update-manifest.yml`: group `speech`
  - `../compose/apps/open-notebook.yml`: regenerated with `make compose`
  - `README.md`
- **Status: untested on quantum.** Static checks only, run in the Cowork VM with ansible-core 2.17.14:
  - `--syntax-check` passes for `speech.yml`, `apps.yml` and `site.yml`.
  - Every changed template renders, with `speech_enabled` both true and false.
  - The `models.yml` slot logic was exercised against mocked API answers. `speech_enabled=true` registers 4 entries and sets both speech slots. `false` changes nothing.
  - `playbooks/compose.yml` regenerated the compose file.

## Decisions (2026-10-16)

| # | Decision | Consequence |
| :- | :--- | :--- |
| S1 | **Speaches 0.8.3-cpu**, one OpenAI-compatible service for STT and TTS | The same endpoint can serve Open WebUI later (MOD-1's "serving both apps"). 0.9.0 is still at rc.3 |
| S2 | **CPU only** | The chat model holds ~17–20 GiB of the 20.6 GiB usable VRAM (MOD-4), and CTranslate2 has no ROCm build. `WHISPER__CPU_THREADS=8` of 12 cores. Models unload after 300 s idle |
| S3 | STT `deepdml/faster-whisper-large-v3-turbo-ct2` (int8). TTS `speaches-ai/Kokoro-82M-v1.0-ONNX`, voice `af_heart` for the smoke test | Turbo is multilingual and fast on CPU. Fallback is the Platform Specification's `Systran/faster-whisper-medium`: change `speech_stt_model`, and the new marker triggers a warm-up |
| S4 | **Lemonade's envelope**: one warm-up with egress, then `Internal=true`, `HF_HUB_OFFLINE=1`, no Gradio UI, no API key | Invariant 1 is enforced by having no route, not by configuration. A key would have to be an env var (invariant 4), so the service stays loopback-only with no auth, like Ollama (invariant 5) |
| S5 | Open Notebook reaches it through `OPENAI_COMPATIBLE_BASE_URL_STT/_TTS`, not the gateway | Esperanto resolves the per-modality variable before the generic one (`profile_mixin._resolve_base_url`). Language models keep going to the gateway. Models are registered **without a stored credential**, because a credential's `base_url` would win over the env vars |
| S6 | **Proposed rule (§4.1): speech never goes to a cloud model** | Audio cannot be tokenized. No cloud STT or TTS provider is to be configured anywhere, in Open Notebook's UI included. This is not enforced technically (Risk Register §28) |
| S7 | `speech` is a `make` step, guarded, after `boundary` | `speech_enabled: false` makes the step a no-op and unwires Open Notebook on the next `make apps` |

## Pre-checks (run on quantum, read-only)

```bash
ss -tlnH 'sport = :8030'                                  # expect: nothing
findmnt -no FSTYPE --target /srv/datalake; df -h /srv/datalake   # ext4; ~2.5 GB needed
free -h                                                    # ~2 GB RAM while both models are loaded
podman --version; podman network ls                        # no network named "speech"
systemctl --user is-active open-notebook-pod.service       # active (it will restart)
```

## Backup

- Vault files: `.2026-10-16-0810.bak` copies sit next to every edited file in `src/ansible` and `src/compose/apps`.
- Host: nothing stateful is changed. Open Notebook's SurrealDB gains two model rows and two default-slot values, and the role's PUT is partial. Before applying, save `GET /api/models` and `GET /api/models/defaults` from a local terminal, never in a cloud chat:

```bash
P=$(cat ~/.config/sovereign-stack/credentials/open-notebook.password)
for e in models models/defaults; do curl -s -H "Authorization: Bearer $P" http://127.0.0.1:8502/api/$e; echo; done \
  > /var/backups/pre-speech-2026-10-16-open-notebook-models.json; unset P; chmod 600 /var/backups/pre-speech-*.json
```

## Steps

```bash
cd "/srv/projects/second-brain/Sovereign AI Workstation/src/ansible"
make plan-speech            # dry run: reports the warm-up and the Quadlets as changes
make speech                 # guarded: diff, ask, warm-up (egress), service, verify
sudo -v && ansible-playbook playbooks/apps.yml --check --diff --tags open_notebook   # dry run
make apps                   # Open Notebook: env, pasta -T 8030, pod restart, model registration, slots
```

`make` alone works too: host_vars changed, so every step re-runs. That is existing behaviour, and guarded steps ask again.

## Verification

| Check | Expected |
| :--- | :--- |
| `make speech` | Ends with `Round trip ok: 'The quick brown fox …'` |
| `ss -tlnH 'sport = :8030'` | `127.0.0.1:8030` only |
| `podman network inspect speech --format '{{.Internal}}'` | `true` |
| `curl -s 127.0.0.1:8030/v1/models \| jq -r '.data[].id'` | both model ids |
| `make apps` | `To register: deepdml/…, speaches-ai/…`, then `Default slots to set: […speech_to_text…, …text_to_speech…]` |
| Open Notebook UI → Settings → Models | STT and TTS defaults set, provider "openai compatible" |
| Add an audio source (a short mp3) in Open Notebook | Transcript appears; `journalctl --user -u speech -f` shows the request |
| `podman exec open-notebook sh -c 'env \| grep -E "_(STT\|TTS)="'` | both base URLs `http://127.0.0.1:8030/v1` |

## Rollback

- **Trigger:** the round trip fails, Open Notebook does not start after the pod change, or transcription errors persist.
- **Open Notebook only:** set `speech_enabled: false` and run `make apps`. This removes the env and the pasta forward and restarts the pod. The registered model rows stay, but they are inert without the URLs. Delete them in the UI if you want them gone.
- **Service:** `systemctl --user disable --now speech`. Remove `~/.config/containers/systemd/speech.{container,network}`, then run `systemctl --user daemon-reload` and `podman network rm speech`. The models in `/srv/datalake/speech` can stay.
- **Vault:** restore the `.2026-10-16-0810.bak` files and remove `roles/speech` and `playbooks/speech.yml`.

## Open points

1. **Rootless publish on an `Internal=true` network** is unverified on this Podman version, the same residual as Risk Register §20. If it fails, `make speech` fails at the health check, closed.
2. **Model revisions are not pinned.** Speaches downloads the current Hugging Face revision of each model (Risk Register §21 amended).
3. **Open WebUI** is not wired yet. It needs `AUDIO_STT_ENGINE=openai`, `AUDIO_TTS_ENGINE=openai` and the base URLs. Those are Open WebUI *PersistentConfig* values, which the env sets only on the first start, and the pod needs `-T,8030`. This is a separate change.
4. **Podcast voices** come from Open Notebook's speaker and episode profiles, not from the default slot. Pick Kokoro voice ids there (`GET 127.0.0.1:8030/v1/audio/voices`).
5. **No CPU or memory cap** on the container. Whisper threads are capped at 8. A cgroup cap via `PodmanArgs=--cpus/--memory` depends on rootless cgroup delegation, which nobody has checked on quantum.
6. Not checked: whether faster-whisper's Silero VAD and Kokoro's espeak-ng data ship inside the image. If either needs a runtime download, the offline smoke test fails. Then run with `-e speech_force_warmup=true` and widen the warm-up.
7. **Not reflected yet:** the handbook chapter for the app layer and the Platform Specification's model table (which still names faster-whisper as an Ollama model).

## Run log

- **2026-10-16 08:29, first `make speech` — failed in the warm-up, closed.**
  - Worked: the image pull, the download of both models from Hugging Face, Kokoro loading on CPU (6.2 s) and TTS (44 characters in 0.8 s).
  - Failed: STT answered `415 Failed to decode audio`. Cause: `ansible.builtin.uri` with `form-multipart` base64-encodes file parts (`Content-Transfer-Encoding: base64`, reproduced with `prepare_multipart` from ansible-core 2.17). Starlette ignores that header, so Speaches received base64 text.
  - Fixed in `roles/speech/tasks/smoke.yml`, which now uses curl `--form file=@…`. This was a defect in the test, not in the service.
  - No marker was written, so the next run repeats the warm-up from the cached models.
  - Noise, not a fault: onnxruntime logs a failed CUDA provider (`libcublasLt.so.12`), then uses the CPU.
