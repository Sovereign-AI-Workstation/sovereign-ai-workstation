> **Superseded 2026-10-15.** This profile was written for a python3 service that upstream OpenClaw does not ship, and nothing deploys it any more. The profile of record is `src/ansible/roles/openclaw/templates/openclaw.apparmor.j2` (Node, complain mode first). See [ADR-0001 - OpenClaw Operating Envelope](../../Architecture/ADR-0001%20-%20OpenClaw%20Operating%20Envelope.md).


Because **OpenClaw** acts as an active, autonomous background agent with the power to write files and trigger shell-based skills, it is a prime target for lateral exploitation if an adversarial prompt succeeds in tricking your model into executing a rogue shell instruction. This AppArmor profile acts as a kernel-level sandbox that jails its execution runtime, ensuring total safety for your underlying workstation.


> **Corrected 2026-09-22.** The profile is now named `openclaw` and is loaded from `/etc/apparmor.d/openclaw`. The earlier name, `/usr/bin/python3.openclaw`, did not match the `AppArmorProfile=usr.bin.python3.openclaw` value in the unit, so systemd cannot switch to it and the unit fails at exec (`status=231/APPARMOR`; confirm with `systemctl status openclaw`). The playbook deploys this file; the steps below are for a manual install. The profile also stops OpenClaw writing `.obsidian/`, `.vscode/`, `.git/` and `src/` in the vault, because those hold code that other tools run.

---

### How the OpenClaw AppArmor Profile Secures Your System:

1. **Strict Write Scopes:**
   - Restricts OpenClaw's write capabilities strictly to its isolated sandbox directory (** `/var/lib/containers/openclaw/` **) and your designated shared projects directory (** `/srv/projects/second-brain/` **).
   - This permits OpenClaw to safely log its operational progress and write parsed RAG documents into your Obsidian Second Brain, but completely prevents it from writing anywhere else on your system.
2. **Hardened Credential Protection:**
   - Explicity denies both read and write access to highly sensitive directories like ** `~/.ssh/` **, ** `~/.gnupg/` **, and your root directory. Even if a model is compromised, it cannot read your SSH private keys or GPG signing credentials to execute unauthorized network pushes.
3. **Harnessed Shell Execution:**
   - Allows OpenClaw to spawn basic system utilities (** `bash` **, ** `sh` **, ** `git` **, and ** `curl` **) using inherit execution permissions (** `ix` **), but prevents those child shells from traversing outside the boundaries established by the master AppArmor profile.

---

### How to Deploy This Profile on Kubuntu 26.04:

To activate this profile natively on your workstation:

1. **Copy the Profile to Your AppArmor Definitions:**

   ```
   sudo cp openclaw-apparmor-profile /etc/apparmor.d/openclaw
   ```

2. **Activate the Profile:**

   ```
   # Parse and load the profile into the Linux kernel in active enforce mode
   sudo apparmor_parser -r /etc/apparmor.d/openclaw
   # a named profile with no attachment path: nothing to aa-enforce by binary
   ```

3. **Bind Your Systemd Service Unit:** To ensure the profile attaches to your OpenClaw service on system boot, open your service unit file:

   ```
   sudo nano /etc/systemd/system/openclaw.service
   ```

   Add the `AppArmorProfile` key under the ** `[Service]` ** directive to force AppArmor translation on service startup:

   ```
   [Service]
   ...
   User=sandbox
   Group=sandbox
   # Enforce kernel-level Mandatory Access Control on service execution
   AppArmorProfile=openclaw
   ```

4. **Restart the Service:**

   ```
   sudo systemctl daemon-reload
   sudo systemctl restart openclaw.service
   ```

You now have an incredibly robust, multi-layered security layout where your storage is isolated, your transport APIs are encrypted with private ACME, and your local model and agent execution layers are strictly contained at the kernel level!

---
