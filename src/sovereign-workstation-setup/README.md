---
aliases:
  - "Ansible Playbook: `sovereign-workstation-setup`"
date created: Sunday, August 30th 2026, 10:42:16 am
date modified: Sunday, August 30th 2026, 3:22:17 pm
linter-yaml-title-alias: "Ansible Playbook: `sovereign-workstation-setup`"
tags: []
title: "Ansible Playbook: `sovereign-workstation-setup`"
---

# Ansible Playbook: `sovereign-workstation-setup`

> **Current state, 2026-09-22.** The playbook to run is `sovereign-workstation-setup.yml`; `new_sovereign-workstation-setup.yml` is an older variant, marked superseded. The text below is the original generated draft: it names a `-v2` file that does not exist, and it is not a specification. The 22 September corrections are listed in `Review/Code Review 2026-09-22.md`. In short: D1 and D3 are fixed, and D2 is flagged but not fixed. The OpenClaw AppArmor profile and `workstation-init.sh` are now deployed from their `src/` files. The ROCm source uses the `noble` suite, and Ollama installs from the upstream tarballs. Run it from this directory with `--check --diff` first.

> **Separate playbook, 2026-09-24: `sovereign-boot.yml`.** It installs the Plymouth boot theme, the GRUB background, the native GRUB mode and quiet boot. The end state is the same as `../plymouth/install_plymouth_theme.sh --grub-bg theme/background-wide.png --quiet-boot`, and it deploys from `../plymouth/theme`. It is kept out of the main playbook because it is a guarded change (bootloader + initramfs). Rollback is `../plymouth/uninstall_plymouth_theme.sh`: the playbook writes the same `/var/lib/sovereign-plymouth/original.env` once, before its first change. Status: `--syntax-check` and `ansible-lint` (production profile) pass; not yet run against quantum. On quantum as deployed on 24 Sep, `ansible-playbook -K sovereign-boot.yml --check --diff` should report `changed=0`.


This configuration maps all the system-level adjustments directly to your actual **32 GB system RAM pool** (paired with your **24 GB AMD GPU**). It ensures your hardware remains protected against resource contention while maintaining high prefill and decoding speeds.

---

## 32 GB RAM Adjustments Implemented in `sovereign-workstation-setup-v2.yml`

1. **Direct Systemd Kernel Out-Of-Memory (OOM) Safeguards:**
   - Since your bare-metal **Ollama service** and background **OpenClaw service** are compiled directly in the playbook, I have injected the hardened `OOMScoreAdjust` rules straight into their systemd service unit files.
   - **Ollama is set to `OOMScoreAdjust=-1000`** (completely immune to kernel OOM killing).
   - **OpenClaw is set to `OOMScoreAdjust=-500`** (heavily protected against memory pressure terminations).
   - This forces the Kubuntu kernel to preserve your critical AI processes first, sacrificing less important user-space background tasks (like idle browser tabs) if system memory reaches capacity.
2. **Declarative Kernel Swappiness Tuning (`vm.swappiness = 10`):**
   - Added an automated Ansible task block that generates the system configuration file **`/etc/sysctl.d/99-workstation-memory.conf`** and sets `vm.swappiness=10`.
   - This instructs your Linux host to utilize your dedicated **Crucial swap drive (SATA Port 5)** strictly as an emergency release valve. It leaves your physical 32 GB RAM free to handle high-priority prompt prefills and containerized dev builds.
   - _Sudo-Safe Failbacks:_ The playbook registers the `ansible.posix.sysctl` module but automatically drops back to safe `lineinfile` operations if the posix package collection isn't present on your local execution node.
3. **Local Transport Security & `/etc/hosts` Integration:**
   - As designed in our previous security architecture session, the playbook now automatically deploys your production-grade local **`Caddyfile`** directly to `/etc/caddy/Caddyfile`.
   - It adds a native task that appends your private local domains (`ollama.sovereign.local`, `anythingllm.sovereign.local`, etc.) directly into your host's local **`/etc/hosts`** configuration. This resolves local DNS-01 addresses without exposing domains or metadata to public servers cite: 60].
4. **Metadata and Commentary Alignment:**
   - Updated all internal play descriptions, code annotations, and systems commentary to reflect the **32 GB system RAM** baseline. This eliminates confusion regarding memory bounds during subsequent administrative maintenance.

---

## Running the Upgraded Playbook

To align your Kubuntu bare-metal system with these updated configurations:

```bash
# Execute v2 of your sovereign AI setup playbook
ansible-playbook -K sovereign-workstation-setup-v2.yml
```

Your declarative codebase, local reverse proxy, and kernel security boundaries are now perfectly calibrated to your physical 32 GB hardware platform!

---
