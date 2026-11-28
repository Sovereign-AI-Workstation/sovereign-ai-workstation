---
type: runbook
scope: Operations
subject: "Change record — drop amdgpu-dkms 7.1.3, run the in-tree amdgpu driver"
artifact: amdgpu-in-tree-change-record
status: applied
owner: Valdemar Lemche
concepts: [amdgpu, dkms, rocm, gaming, proton, vkd3d]
tags: [runbook, change-record, automation, gpu, rocm]
knowledge_tier: OPERATIONAL
source_type: synthesis
sources:
  - "Live host 2026-10-17: modinfo -n amdgpu, /sys/module/amdgpu/version, dkms status, apt-cache policy amdgpu-dkms, per-thread /proc stat, DRM fdinfo engine time, gpu_busy_percent, mem_info_vram/gtt, pp_dpm_*"
  - "Steam logs ~/.steam/debian-installation/logs (console-linux, systemperfmanager), 2026-10-16"
  - "Operator Reference §5 ROCm row, §6 H15, H17, AA-1"
date: 2026-10-17
title: amdgpu in-tree change record
---

# Change: drop amdgpu-dkms, run the in-tree amdgpu driver

**Applied 17 Oct 2026 via `make rocm`; verified after reboot 10:20** (`[rocm] verified after reboot`, changed=0): `amdgpu-dkms absent`, in-tree assert passed for 7.0.0-34 and 7.0.0-38, rocminfo and agent enumerator see gfx1100, `rocm-smi` and `amd-smi` read the GPU under their profiles (pre-check 5 closed: ROCm 10.0.0~pre4 tools work with the in-tree driver). After, 10:27: `modinfo -n amdgpu` → `/lib/modules/7.0.0-38-generic/kernel/drivers/gpu/drm/amd/amdgpu/amdgpu.ko.zst`; Ollama `library=ROCm compute=gfx1100`; eval **58.15 / 36.83 / 36.15 tok/s** vs baseline 37.96 / 38.09 / 38.30. Runs 2–3 are ~4 % lower, but a YouTube video was playing during the after-run and not during the baseline, so not comparable yet; run 1 at 58 tok/s is unexplained. Re-measured idle 10:29: **37.25 / 38.27 / 37.11 tok/s**, within run-to-run noise of the baseline (37.96–38.30): no measurable inference cost from the in-tree driver. **Darktide, same mission, after:** Ollama stopped: Proton 11.0-4 **74–108 fps**, Experimental 76–92, GE-Proton10-34 ~82 (was ~24–32 on DKMS). With `qwen38-27b-text-32k` resident: 10–15 / 10–15 / 15–20 fps — VRAM contention, see Operator Reference GAME-1. Figures are on-screen readings, not MangoHud averages; in-game settings were not re-recorded after the FSR/upscaling changes, so the 3× gain is attributed to the driver with that caveat. **With FSR upscaling + frame generation at native resolution:** Proton 11.0-4 stable offers FSR 3.1.6 → 200+ fps; Proton Experimental offers FSR 4.1.1 (the version Windows uses) → ~165 fps, and with FSR 3.1.5 selected → 180–212 fps. The Proton gap is the FSR version, not Proton. Like-for-like with Windows means FSR 4.1.1 on both. Operator, 17 Oct: Windows with the same settings performs worse; no Windows figure recorded.

## Intent

Games under Proton run at ~24–32 fps where Windows on the same hardware does 100+. Measured 17 Oct in a Darktide mission (Proton Experimental):

| Observation | Value | Reading |
| :--- | :--- | :--- |
| Kernel module | `/lib/modules/7.0.0-38-generic/updates/dkms/amdgpu.ko.zst`, version 7.1.3.31500000 | Out-of-tree ROCm driver replaces in-tree amdgpu |
| Darktide gfx engine time (DRM fdinfo) | 50 % | GPU is underfed |
| `gpu_busy_percent` | 92–99 % | Overstates load; disagrees with fdinfo |
| Power at high busy / 2.6–3.0 GHz | 155–185 W | Not rendering at full rate |
| VRAM / GTT | 8.2 / 24 GiB, 0.7 GiB GTT | No spill |
| `vkd3d_queue` thread | 19 % **sys** | Heavy kernel time in submission |
| Render thread | 82 % user | |
| Power profile, PCIe, CPU governor | auto, 16 GT/s x16, performance @ ~4.28 GHz | Ruled out |

Hypothesis (unproven): the DKMS driver's graphics submission path on kernel 7.0 is the bottleneck. Done means: in-tree amdgpu loaded, Ollama on ROCm at its benchmark baseline, and the same Darktide mission measured again.

## Class

**Guarded** — kernel module, ROCm stack, reboot.

## Touches

`amdgpu-dkms` package, `/lib/modules/*/updates/dkms/amdgpu*`, initramfs for every installed kernel, `src/ansible/roles/rocm` (defaults, install, preflight), Operator Reference §5 ROCm row and H15.

## Invariants checked

None at risk. No listener, egress or secret changes. Ollama remains on loopback.

## Coupled changes

- **Playbook first.** `roles/rocm` installs `--usecase=rocm,graphics` with DKMS and lists `amdgpu-dkms` as a marker package, so the next `make` would reinstall it. The role must gain `rocm_dkms: false` (→ `amdgpu-install --no-dkms`), drop `amdgpu-dkms` from `rocm_marker_packages`, and replace the "DKMS built for every kernel" assert with "amdgpu is **not** loaded from `updates/dkms`".
- **H17:** all apt/dkms work runs under `systemd-run` (system.slice), never straight from Konsole.

## Pre-checks (read-only)

0. Cheap A/B first: same mission on the newest **stable** Proton. If fps recovers, stop here — this change is not needed.
1. `apt-cache rdepends --installed amdgpu-dkms` → what else pulls it (meta packages from `amdgpu-install`)?
2. `ls /lib/modules/7.0.0-38-generic/kernel/drivers/gpu/drm/amd/amdgpu/` → in-tree `amdgpu.ko.zst` present ("Original modules exist" says yes).
3. `ls /usr/share/vulkan/icd.d/ /etc/vulkan/icd.d/ /opt/amdgpu/share/vulkan/icd.d/ 2>/dev/null; vulkaninfo --summary | grep -E 'driverName|driverInfo'` → which Mesa/RADV games actually load (distro Mesa vs AMD's `amdgpu-lib` 26.1.3 from the `graphics` use case).
4. Baseline before: `rocminfo | grep -m1 -o 'gfx[0-9]*'`, `ollama ps` (100 % GPU), `/usr/local/bin/run-workstation-benchmark.sh`; Darktide thread script + fdinfo output from 17 Oct (above).
5. Compatibility: Ollama runs its bundled ROCm 7.2.1 (§5), which uses the in-tree KFD. Host ROCm is 10.0.0~pre4 — **in-tree driver support for that preview is unverified**; check AMD's release notes before step 2.

### Pre-check results (17 Oct)

| # | Result |
| :--- | :--- |
| 0 | Proton 11.0-4 stable: spread narrower, still ~30 fps. Not the cause |
| 1 | `rdepends --installed amdgpu-dkms`: **empty**. Purging it removes nothing else |
| 3 | Vulkan resolves to distro RADV, `Mesa 26.0.8-1ubuntu0.3`; no ICD under `/opt/amdgpu`. AMD's Mesa is **not** in the game path |
| 2 | In-tree path is **empty** (DKMS moved it). Originals kept in `/var/lib/dkms/amdgpu/original_module/7.0.0-38-generic/x86_64/` (`amdgpu.ko.zst`, `amdxcp.ko.zst`, 4 Sep). Second net: owned by `linux-modules-7.0.0-38-generic` → `apt install --reinstall` restores it. Verify the file is back **before** rebooting |
| 4 | Baseline 17 Oct 10:1x, `qwen38-27b-text-32k:latest`, 32k ctx, 100 % GPU 17 GB, llama-moe inactive, Steam closed, DKMS 7.1.3, Ollama bundled ROCm 7.2.1: **eval 37.96 / 38.09 / 38.30 tok/s** (`ollama run --verbose`, "Explain TCP slow start in 300 words."). Prompt-eval rates 27–95 tok/s are not comparable (short prompt, cache). `run-workstation-benchmark.sh` measured nothing: no `torch`, no llama-bench/model — defect, see Open points |
| 5 | Open — host ROCm 10.0.0~pre4 with the in-tree driver unverified; affects `rocm-smi`/`amd-smi` (OpenLinkHub), not Ollama |

## Backup

Timeshift is not installed (D12). Copy into `/var/backups/pre-amdgpu-in-tree-2026-10-17/` (0700): `dpkg -l 'amdgpu*' 'amdrocm*'` output, `/etc/apt/sources.list.d/`, `/etc/dkms/`, `/etc/modprobe.d/`. Keep the `.deb` cache (`/var/cache/apt/archives/amdgpu-dkms_*`) for rollback.

## Steps

1. **Done 17 Oct (vault only, not applied):** `roles/rocm`
   - `defaults/main.yml`: `rocm_dkms: false`; `amdgpu-dkms` only a marker package when `rocm_dkms` is true. `rocm_dkms` is deliberately **not** in `rocm_declared`, so this does not trigger the role's purge-everything reinstall.
   - `tasks/install.yml`: `--no-dkms` on `amdgpu-install` (dry run and real run); the per-kernel DKMS assert runs only with `rocm_dkms: true`; new block for `rocm_dkms: false`: purge `amdgpu-dkms` under `systemd-run` (H17), reinstall `linux-modules-<k>` for any bootable kernel missing the in-tree module, `update-initramfs -u -k all`, and assert `modinfo -k <k> -n amdgpu` resolves under `kernel/drivers/` for every bootable kernel.
   - Backups: `*.2026-10-17-*.bak` beside both files. `ansible-playbook --syntax-check playbooks/rocm.yml` passes (ansible-core in the Cowork VM, not on quantum). **Untested on quantum.**
2. Pre-check the state file: `cat /var/lib/sovereign-rocm/installed` must read `driver=31.50 radeon=26.14 usecase=rocm,graphics gfx=all state=done`. Anything else and `make` would plan a full clean reinstall — stop.
3. Dry run, read the diff: `cd src/ansible && sudo -v && ansible-playbook --check --diff playbooks/rocm.yml`. Expect the "would be purged" line and nothing from the clean or install blocks.
4. `make rocm` (guarded: answer its prompt; `--reboot` step: it reboots and resumes). Watch `tail -f /var/log/sovereign-rocm.log`.

## Verification

| Command | Expected |
| :--- | :--- |
| `modinfo -n amdgpu` | `…/kernel/drivers/gpu/drm/amd/amdgpu/amdgpu.ko.zst` |
| `dkms status` | no `amdgpu` line |
| `rocminfo \| grep -m1 -o 'gfx[0-9]*'` | `gfx1100` |
| `journalctl -u ollama -b -o cat \| grep 'inference compute' \| tail -1` | `library=ROCm compute=gfx1100` |
| `ollama ps` after a prompt | `100% GPU` |
| `ollama run --verbose` ×3, same model and prompt | eval ≈ 38 tok/s (runs 2–3) |
| Darktide, same mission, same settings | fps, fdinfo gfx %, thread script recorded here |

## Rollback

Trigger: no display after reboot, ROCm discovery fails, or Ollama falls to CPU.

- **No display:** boot the previous kernel from the GRUB menu (5 s), then `sudo systemd-run --wait --pipe apt-get install --reinstall -y linux-modules-$(uname -r)` for the broken kernel.
- **Back to DKMS:** set `rocm_dkms: true` in host_vars and `make rocm`. `amdgpu-dkms` is a marker again, so the role re-runs `amdgpu-install` with DKMS and its per-kernel assert. Fallback: `apt-get install` the cached `amdgpu-dkms_*.deb` under `systemd-run`, `update-initramfs -u -k all`, reboot.

## Sync

- `src/ansible/roles/rocm` (defaults, install, preflight) and its README note.
- Operator Reference §5 ROCm row and §6 H15: "DKMS is the driver in use" → in-tree.
- Risk Register: new entry if the in-tree driver lags gfx1100 fixes that DKMS carried.
- Benchmarks: record the driver (in-tree vs DKMS) in every benchmark header from now on.

## Open points

- Whether `graphics` use case (AMD's Mesa in `/opt/amdgpu`) should stay. Not a gaming factor (pre-check 3), so out of scope here.
- ~~Result of the stable-Proton A/B.~~ **17 Oct: Proton 11.0-4 (stable) narrowed the high/low fps spread but stayed ~30 fps.** Pre-check 0 does not close the issue; the change stays on the table.

- `/usr/local/bin/run-workstation-benchmark.sh` is stale: imports `torch` (not installed) and expects llama-bench + a DeepSeek GGUF. Replace with an Ollama-based measurement (local-model-ops) and record the driver in its header.
- `update-initramfs` reports "will attempt to resume from /dev/sdb1 (UUID=00000000-…)": initramfs-tools auto-selects the swap partition as resume target. Contradicts the Operator Reference H4 corollary ("no resume target is declared anywhere"). Decide whether hibernate is wanted; if not, set `RESUME=none` in `/etc/initramfs-tools/conf.d/resume` via the playbook.
