---
type: change-record
subject: OneDrive client and GUI on quantum
artifact: onedrive-change-record
status: draft
owner: Valdemar Lemche
concepts: [workstation, cloud-storage, egress, supply-chain]
tags: [ansible, change-record, onedrive]
sources:
  - "https://github.com/abraunegg/onedrive/blob/master/docs/ubuntu-package-install.md (read 2026-10-16)"
  - "https://github.com/bpozdena/OneDriveGUI v1.3.2 source: global_config.py, settings/gui_settings.py, utils/autostart.py, workers.py (read 2026-10-16)"
  - "OBS xUbuntu_26.04 Packages index and Release.key (read 2026-10-16)"
  - src/ansible/roles/onedrive
date: 2026-10-16
---

# Change: OneDrive client and GUI

- **Intent:** OneDrive available to `operator` on Kubuntu, fully declared in `src/ansible`. Done = `make onedrive` green, OneDriveGUI in the menu and at login, each profile in `onedrive_profiles` signed in and syncing.
- **Class:** guarded (third-party apt repository; maintainer scripts run as root). Not a boundary service.
- **Touches:** `/etc/apt/keyrings/obs-onedrive.asc`, `/etc/apt/sources.list.d/onedrive-obs.sources`, `/etc/apt/preferences.d/onedrive-obs.pref`, package `onedrive`, `libfuse2t64`, `/opt/onedrivegui/OneDriveGUI.AppImage`, `/usr/local/bin/OneDriveGUI`, `/usr/local/share/applications/OneDriveGUI.desktop`, `/usr/share/pixmaps/OneDriveGUI.png`; as `operator`: `~/.config/onedrive/accounts/<profile>/config`, `~/.config/onedrive-gui/{profiles,gui_settings}`, `~/.config/autostart/OneDriveGUI.desktop`, `~/OneDrive`. Removes `/etc/apt/sources.list.d/onedrive.list` and `/usr/share/keyrings/obs-onedrive.gpg` if a hand install left them.
- **Invariants checked:** 1 (not a model; out of scope, flagged as §32), 3 (no listener), 4 (refresh token stays in `~/.config/onedrive`, 0600, outside the vault), 6 (§4.1 missing: proposed rule in Risk Register §32; the role enforces the path rule only).
- **Coupled changes:** none on the host. Docs: README, Risk Register §32, Operator Reference §8.

## Design decisions

| Decision | Why |
| :--- | :--- |
| OBS package, not the Ubuntu archive | Upstream says the archive build must not be used. Pinned at 1001 to origin `download.opensuse.org` so an archive version never wins |
| Key checked by fingerprint, fetched every run | `63CE457B…876D807E` **expires 2026-10-24**. OBS extends in place (same fingerprint); a pinned file hash would break on every extension |
| OneDriveGUI as the AppImage | No Debian package exists. Source install needs PySide6 6.11 from PyPI; the AppImage is one pinned file (sha256 measured on download, matches GitHub's published digest) |
| Unversioned AppImage path | The GUI writes `$APPIMAGE` into its own autostart file; a versioned name would break autostart on upgrade |
| GUI drives `onedrive --monitor`; systemd units kept disabled | Two monitors on one config corrupt the client's database |
| Client config seeded once (`force: false`) | The client hashes its config and demands `--resync` after any change. Sync options are changed in the GUI |
| GUI settings managed key by key (`ini_file`) | The GUI rewrites the file but keeps keys it did not change. Ansible owns `client_bin_path`, `start_minimized`, `autostart_enabled`, `debug_level` (INFO, not DEBUG) and `log_file` (moved out of `/tmp`) |

## Pre-checks

| Command | Expect |
| :--- | :--- |
| `dpkg -l onedrive` | not installed, or note the version (an archive build is replaced) |
| `ls /etc/apt/sources.list.d/ \| grep -i onedrive` | nothing, or `onedrive.list` from a hand install (removed by the role) |
| `systemctl --user is-enabled onedrive; systemctl is-enabled onedrive@operator` | not `enabled` |
| `ls -ld ~/OneDrive` | absent, or a real directory (a symlink is refused) |

## Steps

```bash
cd "/srv/projects/second-brain/Sovereign AI Workstation/src/ansible"
make plan-onedrive        # dry run; the key is fetched into /var/cache/onedrive-obs even here
make onedrive             # guarded: shows the diff, asks, applies
```

Then, once per profile (the one step that cannot be automated): start **OneDriveGUI** from the menu, open the profile, sign in to Microsoft in the browser window and paste the response URL back when asked. `make verify-onedrive` lists the profiles still waiting for a sign-in.

## Verification

- `make verify-onedrive`: client ≥ 2.5.11 from OBS, AppImage root-owned with the pinned sha256, no systemd sync unit enabled, sign-in status per profile.
- After sign-in: a test file in `~/OneDrive` appears in the OneDrive web UI within `monitor_interval` (300 s).

## Rollback

Trigger: sync misbehaves, or the policy decision goes against it.

```bash
ansible-playbook playbooks/onedrive.yml -e onedrive_state=absent                                  # keeps configs and synced files
ansible-playbook playbooks/onedrive.yml -e onedrive_state=absent -e onedrive_purge_user_data=true  # also the refresh tokens
```

Then revoke the app's access at account.microsoft.com (Privacy → Apps and services). Synced files under each `sync_dir` are never deleted by the role.

## Test status

- **Tested 2026-10-16 in an Ubuntu 22.04 VM (not quantum), ansible-core 2.17:** `--syntax-check`; preflight accepts `~/OneDrive` and refuses `/srv/projects/x`, `~`, `~/.config/od`, a nested pair and a symlink to `/srv`; the user tasks converge and are idempotent on the second run (`changed=0`); the seeded config parses with OneDriveGUI 1.3.2's own `read_config`; the live OBS key's fingerprint matches and shows expiry 2026-10-24.
- **quantum, 2026-10-16 22:26, `make plan-onedrive`:** failed at the AppImage download — in check mode `/opt/onedrivegui` is not created and `get_url` refuses a missing parent. Everything before it passed on the host (key fingerprint, repository, pin, `libfuse2t64` resolves). Fixed: the download and the menu entry skip in a dry run while their directory is still pending, and `/usr/local/share/applications` is created explicitly (Kubuntu does not ship it). Dry run of the GUI and user tasks re-checked in the VM on a clean home: no failures.
- **Untested:** everything needing root (repository, pin, package, AppImage, units), the GUI's first start and sign-in.

## Open

- OBS key expires 2026-10-24: re-run `make onedrive` after OBS extends it; the role warns 14 days ahead and refuses an expired key.
- §4.1 policy: rule on what may live in a sync_dir (proposal in Risk Register §32).
- If a work account is added: check its tenant's conditional-access policy first; an unmanaged Linux client may be blocked or out of policy.
