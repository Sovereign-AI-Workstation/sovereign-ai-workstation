---
type: runbook
scope: Operations
subject: "Biopass on quantum — face unlock for the Plasma screen locker"
artifact: biopass-install-runbook
status: untested
owner: Valdemar Lemche
concepts: [pam, biometrics, authentication, screen-locker, supply-chain]
tags: [runbook, automation, biopass, pam, kscreenlocker, sddm, polkit]
knowledge_tier: OPERATIONAL
source_type: synthesis
sources:
  - "src/ansible/roles/biopass/ and src/ansible/playbooks/biopass.yml (the declarative form of §3)"
  - "https://github.com/TickLabVN/biopass at de2ffa4 (README, docs/PAM.md, docs/Polkit.md, docs/IR camera.md, auth/core, auth/pam, app/src-tauri) — read 2026-10-07"
  - "biopass_1.4.1_amd64.deb — dpkg-deb -I/-c, objdump, strace, 2026-10-07"
  - "lshw.txt (21 Sep 2026) — Logitech BRIO on USB"
  - "[Risk Register](../Architecture/Risk%20Register.md) §13, §16"
date: 2026-10-07
title: Biopass install runbook
---

# Biopass on `quantum`

**Status: UNTESTED on quantum.** The role was converged end to end in an Ubuntu 24.04 container on 2026-10-07: check mode, apply, idempotent re-run (`changed=0`), scope change, drift removal, the privilege refusal, the `pam-auth-update` retirement, `biopass_state=absent` and reinstall. A `pamtester kde` run under `strace` confirmed the module loads by absolute path and execs the helper. No camera, no Plasma and no resolute archive were involved, and one dependency was shimmed (§2). The first run on the host is the real test.

## 1. Decision: screen locker only

Biopass's `biopass-helper` reads everything that decides an authentication from the authenticating user's home:

| File | Controls | Writable by |
| :--- | :--- | :--- |
| `~/.config/com.ticklab.biopass/config.yaml` | thresholds, anti-spoofing on/off, IR camera, `ignore_services` | `operator` |
| `~/.config/com.ticklab.biopass/biopass.db` | `models.path`: which file is loaded into onnxruntime | `operator` |
| `~/.local/share/com.ticklab.biopass/` | models, enrolled faces, logs | `operator` |

In a root-run PAM stack (sudo, su, polkit, sshd) the helper runs as root and obeys those files. Any process running as `operator` could then lower the thresholds, switch anti-spoofing off or swap in a model that always matches. That turns the sudo password into a camera frame, or into nothing. `ignore_services` sits in the same file, so it is not a control. **[Risk Register](../Architecture/Risk%20Register.md) §16.**

The Plasma screen locker runs its PAM stack as the user, so the helper runs as the user too and no privilege boundary is crossed. It also gives the lock screen a second input path when the Bluetooth keyboard is not connected yet (§13).

| Service | Default | Why |
| :--- | :--- | :--- |
| `kde` (screen locker) | **on** | Runs as the user, so it is privilege-neutral. Helps with §13 |
| `sddm` (login) | off | Runs as root but only logs in the user whose files hold the policy. Off because a face login gives `pam_kwallet5` no password, so KWallet stays locked |
| `sudo`, `su`, `polkit-1`, `sshd` | **refused** | Root escalation from user-level compromise. Needs `biopass_accept_root_escalation_risk: true` |
| `common-auth` | **refused, always** | Included by every service |

**Kubuntu 26.04 ships no `/etc/pam.d/kde`** (measured on quantum, 7 Oct 2026). kscreenlocker's PAM calls fall back to `/etc/pam.d/other`, which holds only the four `common-*` includes. The role creates `/etc/pam.d/kde` from those four includes plus the Biopass line, so the password path behaves the same as before. It first checks that `other` is unmodified and refuses if it isn't. Rollback deletes the created file, which restores the fallback. The source was read at kscreenlocker v6.6.91 (greeter/CMakeLists.txt, greeterapp.cpp; installed version not yet checked): the locker uses `kde` for the password and starts `kde-fingerprint` and `kde-smartcard` in parallel. PAM runs inside `kscreenlocker_greet` as the user, with no seccomp sandbox. A dedicated `kde-face` service only arrives in Plasma 6.8 (a5ed9ca0, first tagged v6.7.90).

The `.deb`'s `pam-auth-update` profile (`Default: no`) is **diverted** to `biopass.ansible-disabled`, so ticking a box in `sudo pam-auth-update` cannot put Biopass into `common-auth` behind the role. If someone already did that, the role first removes it with `pam-auth-update --package --remove biopass`.

## 2. Findings from reading the release

1. **The `.deb` does not install on Ubuntu 24.04.** It `Depends: libturbojpeg0`, a Debian name; noble calls the package `libturbojpeg`. packages.ubuntu.com lists `libturbojpeg0` for questing and resolute, so 26.04 should resolve it. Preflight simulates the install (`apt-get install --simulate`) and stops with the apt error if it doesn't. Never force the `.deb` past dpkg.
2. **The PAM module path.** The `.deb` puts the module at `/lib/security/libbiopass_pam.so`, but Ubuntu's libpam searches `/usr/lib/x86_64-linux-gnu/security`. The role writes the absolute path into each PAM line.
3. **The global linker path collides with Ubuntu's libcamera.** `/etc/ld.so.conf.d/biopass.conf` publishes the bundled `libcamera.so.0.7` and `libcamera-base.so.0.7` (built from v0.7.0), plus `libonnxruntime.so.1`, to every process. Resolute ships its own libcamera 0.7 in `/usr/lib/x86_64-linux-gnu`; the preflight hit this on quantum on 7 Oct. In the container `ldconfig -p` listed `/usr/lib/biopass` **first**, so pipewire and the KDE camera stack would have loaded Biopass's copy. The role diverts that file to `biopass.conf.ansible-disabled` (the linker reads only `*.conf`) and runs `ldconfig`.
4. **RUNPATH pointed at the CI build tree.** `biopass-helper` and `libbiopass_{as,det,reg}.so` had `RUNPATH=/home/runner/work/biopass/...`, which is searched before the system paths (strace showed the probes). The role rewrites all four to `RUNPATH=/usr/lib/biopass` with `patchelf`. Biopass alone finds its bundle, and the `/home/runner` path is gone. `dpkg --verify biopass` will flag these four files as modified; that is expected. The rewrite is re-applied on every run. If the files were ever unpatched with PAM wired, the helper cannot load, exits non-zero, and the lock screen falls back to the password. Verify asserts `ldd` resolves libcamera and onnxruntime from the bundle, `ldconfig -p` has no `/usr/lib/biopass`, and no RUNPATH mentions `/home/runner`.
5. **The postinst downloads the models unverified.** It curls the five models into `$SUDO_USER`'s home with no checksum and ignores failures. The role puts the pinned models there first, so the script skips every file. In the container log: `Model already present, skipping` ×5.
6. **Recommends.** `fprintd` Recommends `libpam-fprintd`, whose profile enables fingerprint in `common-auth`. The role installs with `install_recommends: false`.
7. **`biopass-helper --version` exits 106** (CLI11 demands a subcommand first). Verify uses `--help` to prove the libraries load, and `dpkg-query` for the version.

## 3. Run

```bash
cd "/srv/projects/second-brain/Sovereign AI Workstation/src/ansible"
make biopass            # dry run, show diff, ask (guarded), apply, verify
```

Directly:

```bash
sudo -v
ansible-playbook --check --diff playbooks/biopass.yml -e confirm_apply=true
ansible-playbook playbooks/biopass.yml -e confirm_apply=true
```

Pins (version, `.deb` and model SHA-256) are in `inventory/host_vars/quantum.yml`. They were read from GitHub's release page and recomputed from a download on 2026-10-07, and both matched. To bump a version, change the version and every digest together.

## 4. Enrol (interactive, cannot be automated)

Until `config.yaml` exists, the helper returns `PAM_IGNORE`, so every service still asks for the password.

1. Start **Biopass** from the menu as `operator`. On first launch it seeds `biopass.db` from the pinned models.
2. **Face:** select the BRIO's RGB node and capture.
3. **Anti-spoofing:** turn on the model, and set **IR Camera** to the BRIO's IR node. `v4l2-ctl --list-devices` lists it; the role installs `v4l-utils`. If the emitter stays dark, see upstream `docs/IR camera.md`. `linux-enable-ir-emitter` is not automated here.
4. Leave **debug** off.

## 4a. IR emitter (linux-enable-ir-emitter)

Biopass only reads the IR node and does not drive the emitter (upstream `docs/IR camera.md`). On many UVC IR cameras, the BRIO likely among them, the emitter stays dark until a vendor extension-unit control is set. [linux-enable-ir-emitter](https://github.com/EmixamPP/linux-enable-ir-emitter) finds that control and re-applies it.

**What the role does:**
- Installs the pinned **7.0.0-beta2** binary to `/usr/local/bin`, owned by root. Biopass's doc names 6.1.2, but upstream's README now directs users to 7.0. 7.0 records the camera by its `/dev/v4l/by-id` name, which survives the unstable device numbering on quantum. It is a single binary with no service.
- Adds `auth optional pam_exec.so quiet /usr/local/bin/linux-enable-ir-emitter run --config ~/.config/linux-enable-ir-emitter.toml` directly ahead of Biopass in every Biopass PAM service. The emitter is re-armed on every unlock, so replug, re-enumeration and suspend cannot leave it off. Because the line is `optional`, a failure (no config yet, camera unplugged) is ignored: Biopass's IR check then fails and the password prompt follows. Under `kde` this runs as you.
- Verifies the hook sits directly ahead of Biopass, and reports whether the configuration exists yet.
- Rollback removes the hook and the binary. `biopass_purge_user_data=true` also removes the `.toml`.
- Switch it off with `biopass_ir_emitter: false`.

**What you do once, interactively** (it cannot be automated: you confirm each attempt, and upstream warns it can corrupt camera firmware):

```bash
ls /sys/bus/usb/drivers/uvcvideo/          # BRIO listed -> UVC, the tool applies
v4l2-ctl --list-devices                     # the BRIO's nodes
ls -l /dev/v4l/by-id/ | grep -i brio        # stable names; the IR one is the GREY node
for d in /dev/v4l/by-id/*BRIO*; do echo "$d"; v4l2-ctl -d "$d" --list-formats | grep -E "GREY|YUYV|MJPG"; done
linux-enable-ir-emitter --grey-devices      # what the tool considers IR
linux-enable-ir-emitter configure           # large terminal; IR Enabler; answer Y when the preview flashes
linux-enable-ir-emitter --config            # prints the saved configuration
```

If the automatic analyser does not find it, re-run with **Manual mode** on and judge by the preview, or by the BRIO's emitter through a phone camera (IR shows as purple). If the tool asks you to shut down, do that, not a reboot, so the camera loses power. Then retry; the control that hung is skipped. Logs: `linux-enable-ir-emitter --log`.

**Biopass camera fields — what the app actually does (1.4.1, `app/src-tauri/src/system.rs`, measured on quantum 2026-10-07):**
- The dropdowns list `/dev/video*` only, labelled with the kernel name, which is **"Logitech BRIO" for all four BRIO nodes**. Pick by number: **Camera = `/dev/video0`** (MJPG/YUYV, `video-index0`) and **IR Camera = `/dev/video2`** (GREY, `video-index2`). `video1` and `video3` are metadata nodes.
- A `/dev/v4l/by-id/...` path written into `config.yaml` works for authentication, because the helper resolves cameras by `stat()`. The app, however, shows it as "Selected camera unavailable", and capturing a face makes you pick from the list, which writes `/dev/videoN` back. On 7 Oct that silently put the IR node (`/dev/video2`) in as the face camera, so recognition ran on IR frames.
- So: enrol through the app with the `/dev/videoN` values above. Afterwards you can optionally switch both to by-id with `sed`, but redo it after any save in the app. With the BRIO as the only camera, the numbers have stayed put so far. They will move if another V4L device appears first.
- **If `configure` wedged the camera** (kernel: `Failed to query ... UVC control ...: -110`, then `Failed to set UVC probe control : -71` on every stream), only a power cycle clears it: **unplug the BRIO for 10 s**. A reboot may not cut its power. Seen at 22:12 on 7 Oct; after a replug both nodes streamed with and without the emitter armed.

## 5. Verify (interactive)

```bash
grep -n biopass /etc/pam.d/kde            # one line, directly above @include common-auth
grep -l libbiopass /etc/pam.d/* | grep -v '~$'   # kde only (plus sddm if enabled)
dpkg-divert --list | grep biopass          # the profile is diverted
```

Lock the screen (Meta+L), look at the camera and press Enter. You should unlock without typing. Then cover the camera and check that the password still works. Logs: `~/.local/share/com.ticklab.biopass/logs/`, and `journalctl -b -t kscreenlocker_greet`.

**Lock-screen behaviour on quantum (libkscreenlocker6 6.6.5, from source: kscreenlocker v6.6.5 `pamauthenticators.cpp`, plasma-desktop v6.6.5 `LockScreenUi.qml`):** PAM starts when the lock UI wakes (mouse or key), not at lock time, so the camera runs while you are in front of it. Biopass tries the face up to 5 times (default `retries: 5`, `retry_delay: 200` ms). The password prompt appears only after it gives up. On a match Plasma shows its **Unlock** button rather than unlocking outright, because Biopass sends no PAM prompt (`hadPrompt` is false). Press Enter or click to finish. `kde-face`, which runs alongside the password check, needs Plasma 6.8; revisit then. `kde-fingerprint` would also run in parallel, but its label reads "scan your fingerprint" and it needs its own deny-terminated stack. Not done. Turn **fingerprint** off in Biopass: quantum has no reader, and Biopass's default order includes it with a 5 s timeout.

**Also open:** it has not been verified that `kscreenlocker_greet`'s sandbox lets the helper open `/dev/video*`. If the face check never fires, that is the first suspect. The `kde-fingerprint` service, which Plasma runs in parallel without needing Enter, has not been tried.

## 6. Rollback

```bash
ansible-playbook playbooks/biopass.yml -e confirm_apply=true -e biopass_state=absent
# also deletes enrolled faces, config and models:
#   ... -e biopass_purge_user_data=true
```

The rollback takes the PAM lines out first, then removes the polkit drop-in, purges the package, removes the diversion and deletes `/var/cache/biopass`. Each PAM edit leaves a timestamped `~` backup beside the file in `/etc/pam.d`.
