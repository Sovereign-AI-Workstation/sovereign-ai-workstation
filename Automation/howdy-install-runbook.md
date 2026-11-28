---
type: runbook
scope: Operations
subject: "Howdy on quantum — IR face unlock for the Plasma screen locker with the Logitech BRIO"
artifact: howdy-install-runbook
status: untested
owner: Valdemar Lemche
concepts: [pam, biometrics, authentication, screen-locker, ir-camera, supply-chain]
tags: [runbook, automation, howdy, pam, kscreenlocker, brio, linux-enable-ir-emitter, dlib]
knowledge_tier: OPERATIONAL
source_type: synthesis
sources:
  - "src/ansible/roles/howdy/, src/ansible/roles/ir_emitter/, src/ansible/playbooks/howdy.yml"
  - "https://github.com/boltgolt/howdy at d3ab993 (3.0.0) — meson.build, howdy/src/pam/main.cc, compare.py, paths_factory.py, config.ini; read 2026-10-07"
  - "Launchpad ~boltgolt/howdy published sources and the Ubuntu primary archive, queried 2026-10-07"
  - "PyPI dlib 20.0.1 (sdist digest); davisking/dlib-models at fd81b63"
  - "[biopass-install-runbook](biopass-install-runbook.md) — the BRIO findings this replaces"
  - "[Risk Register](../Architecture/Risk%20Register.md) §13, §16"
date: 2026-10-07
title: Howdy install runbook
---

# Howdy on `quantum`

**Status: UNTESTED on quantum.** The role was converged in an Ubuntu 24.04 container on 2026-10-07, without a camera; see §6 for what that covered. The first run on the host is the real test.

## 1. Why Howdy, and why from source

**Why not Biopass.** Biopass captures through libcamera, which exposes the BRIO as **one** camera. It offers no GREY stream, and asking for `/dev/video2` returns the colour camera that is already in use. The result: `Camera in Running state trying acquire()`, then `exposes no GREY format`. Its AI anti-spoofing then judged a live face a 99 % spoof in colour. Howdy opens `device_path` directly through OpenCV/V4L2, so the BRIO's IR node (`video-index2`, GREY) is usable.

**Why from source.** Ubuntu's archive has no `howdy`. `ppa:boltgolt/howdy` publishes 2.6.1 (from 2020) up to questing and nothing for resolute; its 3.0.0 upload is focal-only. 2.6.1's postinst also pip-installs dlib into the system Python, which PEP 668 refuses on 26.04. Howdy 3.0.0 is `master` at `d3ab993`, whose `debian/changelog` reads `howdy (3.0.0)`; there is no v3 tag. Ubuntu has no `python3-dlib` either, so dlib is built from the PyPI sdist.

## 2. What the role installs

| Piece | Where | Pinned by |
| :--- | :--- | :--- |
| Howdy sources (Python) | `/usr/local/lib/howdy` | git commit `d3ab993…` (full SHA) |
| PAM module | `/usr/local/lib/security/pam_howdy.so` (absolute path in PAM) | same build |
| CLI | `/usr/local/bin/howdy` → venv Python | same build |
| dlib 20.0.1 | `/opt/howdy/venv` (`--system-site-packages` for the distro's cv2 and numpy) | sdist SHA-256, `--require-hashes` |
| dlib models (3 × `.dat`) | `/usr/local/share/howdy/dlib-data` | `davisking/dlib-models` commit plus SHA-256 |
| Config | `/etc/howdy/config.ini`: seeded from upstream, then the keys in `howdy_config` are managed | — |
| Face models | `/etc/howdy/models`, `root:operator 2750` | written by `sudo howdy add` |
| IR emitter tool | `/usr/local/bin/linux-enable-ir-emitter` (`roles/ir_emitter`) | release SHA-256 |
| Emitter config used by PAM | `/etc/linux-enable-ir-emitter.toml`, a root-owned copy of yours | refreshed every run |

How the build works:

- **meson is installed into a stage**, and only the files listed in the role are copied out. `howdy-gtk` is never installed: `compare.py` spawns it when present, and it shares install tags with Howdy.
- **dlib builds with `--no-build-isolation`.** Otherwise pip would fetch its build-requires (`setuptools`, `wheel`, `packaging`, `cmake`) unpinned from PyPI. The distro's packages are used instead.
- **Rebuilds are driven by a stamp.** `/usr/local/lib/howdy/.ansible-build` records the commit plus the meson options, and changing either rebuilds.
- **It builds as root.** The output is a PAM module that root loads anyway. Building as `operator` would let the user tamper with what root then installs.

## 3. Trust model, compared with Biopass (Risk Register §16)

- Everything that decides an authentication is root-owned and not user-writable: `config.ini`, the face models, the sources, the venv, the PAM module and the emitter config PAM uses. The verify step asserts this.
- `pam_howdy` spawns `compare.py` with an **empty environment** (`posix_spawnp(..., envp=nullptr)`, `pam/main.cc`), so `PYTHONPATH` and similar variables do not carry over.
- So the §16 mechanism, where the user rewrites a policy that root obeys, does not exist here.
- The scope is `sddm` (the login greeter) and `kde` (the screen locker), set in `howdy_pam_services` in `host_vars/quantum.yml`. Adding `sudo`, `polkit-1`, `su` or `sshd` makes a face at the console sufficient for root. That is a presentation-attack surface, mitigated by the IR camera, and it needs `howdy_allow_privileged_services: true`.

## 4. PAM

Two services are in scope. `sddm` ships with Kubuntu and is edited in place: the role inserts the emitter hook and Howdy directly above its `@include common-auth` line, and refuses if that include is missing. SDDM runs PAM as root, so a face match works at the greeter; it does not unlock KWallet, which needs a typed password.

Kubuntu 26.04 ships no `/etc/pam.d/kde`. The role creates it from `/etc/pam.d/other`, which holds only the four `common-*` includes, after checking that `other` is still stock:

```
auth  optional    pam_exec.so quiet /usr/local/bin/linux-enable-ir-emitter run --config /etc/linux-enable-ir-emitter.toml  # managed by ansible: howdy-ir
auth  sufficient  /usr/local/lib/security/pam_howdy.so                                                                     # managed by ansible: howdy
@include common-auth
@include common-account
@include common-password
@include common-session
```

- **The emitter hook comes first.** It re-arms the emitter on every unlock, which covers replug, re-enumeration and suspend. It is `optional`: on failure Howdy sees dark frames, fails, and the password prompt follows.
- **`sufficient`:** a match ends the stack, and anything else (no model, timeout, dark frames) falls through to the password.
- **`workaround = off`:** the `input` workaround emulates Enter through `/dev/uinput`, which the locker (running as the user) cannot open.
- **Lock-screen behaviour (Plasma 6.6.5):** PAM starts when the lock UI wakes. On a match Plasma shows its **Unlock** button, because Howdy sends no prompt; press Enter. Setting `detection_notice = true` makes Howdy send an info message, which may let the locker unlock directly. That is untested.
- **Services not in `howdy_pam_services` are cleaned.** Howdy or its hook in any other `/etc/pam.d` file except `common-auth` is removed on the next run, so a hand-added `sddm` entry only survives if `sddm` is in the list.
- **The role refuses to run while** Biopass is installed or referenced in PAM, or while `pam_howdy` is in `common-auth` (which would come from a packaged install).

## 5. Run, enrol, test

```bash
cd "/srv/projects/second-brain/Sovereign AI Workstation/src/ansible"
make howdy                    # dry run, diff, ask, apply; the dlib build takes minutes
```

If `~/.config/linux-enable-ir-emitter.toml` changes (a new `configure`), run `make redo-howdy howdy` to publish the new copy.

```bash
linux-enable-ir-emitter run                 # arm the emitter
sudo howdy add                              # look at the IR camera; label it
sudo howdy list
linux-enable-ir-emitter run && sudo howdy test   # window with the IR feed and detections
```

Then lock the screen (Meta+L), wake it, look at the camera, and press Enter at **Unlock**.

**If it does not recognise you:**

1. `sudo howdy test` shows whether frames are lit. Dark frames mean the emitter is not armed; check `cat /etc/linux-enable-ir-emitter.toml`.
2. `journalctl -b -t kscreenlocker_greet` and `journalctl -b | grep -i howdy` show what the locker and Howdy logged.
3. Tune `dark_threshold` (default 60) and `certainty` (default 3.5) in `howdy_config` in the role defaults or `host_vars`, not by hand-editing `config.ini`: the next run would revert it.

**If `configure` or anything else wedges the BRIO** (kernel: `Failed to set UVC probe control : -71`): unplug it for 10 s. A reboot may not cut its power.

## 6. Tested in the container (2026-10-07)

Ubuntu 24.04, 2 vCPU, no camera, no Plasma. Results are in §6 below once the run completes.

## 7. Rollback

```bash
ansible-playbook playbooks/howdy.yml -e confirm_apply=true -e howdy_state=absent
#   + -e howdy_purge_models=true   also deletes /etc/howdy (config and face models)
```

Removal order: the PAM lines first (the created `/etc/pam.d/kde` is deleted, so the locker falls back to `other`), then the module, the CLI, the sources, the venv, the dlib data, the cache, and last the emitter tool and its root-owned config. `~/.config/linux-enable-ir-emitter.toml` is kept.
