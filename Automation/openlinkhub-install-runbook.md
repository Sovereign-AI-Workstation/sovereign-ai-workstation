---
type: runbook
scope: Operations
subject: "OpenLinkHub on quantum — replacing OpenRGB for Corsair fans and lighting"
artifact: openlinkhub-install-runbook
status: untested
owner: Valdemar Lemche
concepts: [thermals, fan-control, rgb, udev, systemd-user, hidraw]
tags: [runbook, automation, openlinkhub, corsair, icue-link, openrgb, thermals]
knowledge_tier: OPERATIONAL
source_type: synthesis
sources:
  - "src/ansible/roles/openlinkhub/ (the declarative form of §3-§7)"
  - "https://github.com/jurkovic-nikola/OpenLinkHub (README, docs/supported-devices.md, remote-install.sh, 99-openlinkhub.rules) — read 2026-10-02"
  - "Operator Reference §1"
  - "lshw.txt (21 Sep 2026) — USB enumeration of 1b1c devices"
  - "[01_Hardware_Topology_and_PCIe_Optimization](../Handbook/01_Hardware_Topology_and_PCIe_Optimization.md) §cooling"
  - "[05_Systems_Benchmarking_CPU_GPU_Tuning_and_OpenLinkHub](../Handbook/05_Systems_Benchmarking_CPU_GPU_Tuning_and_OpenLinkHub.md) §5 — superseded by this file"
date: 2026-10-02
title: OpenLinkHub install runbook
---

# OpenLinkHub on `quantum`

**Status: UNTESTED.** No step below has been executed on the host. The session that
wrote this had the vault mount only, no shell on `quantum`. Every state claim is
from upstream source read on 2026-10-02 or from `lshw.txt`, not from live output.
Run §2 first and correct this file with what it returns.

## 0. What is actually on the host, and what to run

**Read this before §3–§7.** The first `--check` run against `quantum` on
2026-10-02 found an install nobody had documented, and it changed the design.

| Found on the host | Consequence |
| :--- | :--- |
| `/opt/OpenLinkHub` with `config.json`, `dashboard.json`, `display.json`, a populated `database/`, and 4 MB of logs from 15–16 September | OpenLinkHub **worked on this machine for about two days in September**. `database/` holds the fan curves and per-device profiles from then. It is the only thing here that cannot be rebuilt |
| The release files — binary, web assets, udev rules — **gone** from that directory | The unit was in a 5-second `203/EXEC` restart loop. This, not the handbook, is the proximate reason nothing worked |
| `/etc/systemd/system/OpenLinkHub.service`, enabled, `User=openlinkhub` | A system service starting at boot, before any user session. Any second claimant on the HID nodes loses to it |
| `openlinkhub` group, **gid 973**, no members; `/etc/udev/rules.d/99-openlinkhub.rules` dated 15 Sep, upstream's unmodified `OWNER="openlinkhub"` | A coherent service-account install, already wired correctly |
| `dpkg -l` and `apt policy` both empty | Installed by hand, not from the `.deb` or the PPA. Nothing will upgrade it for you |
| `/etc/udev/rules.d/99-corsair-icuelink.rules` and `/etc/openlinkhub/openlinkhub.json` present, `/usr/local/bin/openlinkhub` absent | The handbook procedure **was run**. Its `git clone` failed exactly as §1 predicts, while its world-writable udev rule landed and stayed. Both removed 2026-10-02 |

So the host had already chosen a shape, and it is the better one for this
machine: a dedicated unprivileged account, no login session in the dependency
chain, no linger, no group membership for `operator`, and udev rules that
already match. `src/ansible/roles/openlinkhub/` **adopts** it — restores the
missing release files, preserves the state beside them, and declares the unit.

**§3–§7 below describe the other shape** — a user service under `~/OpenLinkHub`
— and are kept only as the readable by-hand equivalent. Do not follow them
as-is: they would install a second claimant beside `/opt`. They are rewritten
once the role has run clean.

```bash
cd src/ansible
sudo -v && ansible-playbook --check --diff playbooks/openlinkhub.yml -e confirm_apply=true
sudo -v && ansible-playbook playbooks/openlinkhub.yml -e confirm_apply=true
```

One run. No re-login — nothing joins a group. Chain `sudo -v` on the same line:
sudo-rs caches for 15 minutes and the playbook refuses to start without it.

What the role does **not** do, because it cannot: build the fan curves. Those
live in `/opt/OpenLinkHub/database` and are made in the WebUI. Everything else
is declared.

Deliberate choices:

- Pins `openlinkhub_version` rather than tracking latest, so a thermal profile
  you tuned is not replaced by an upstream release you did not read.
- Resolves the tarball through the GitHub API and unpacks it with Ansible
  instead of piping `remote-install.sh` into a shell.
- Unpacks with `--strip-components=1` and unanchored `--exclude`s, so the
  install does not depend on the archive's inner directory name and
  `config.json`, `database/`, `dashboard.json` and `display.json` are never
  overwritten.
- Installs the udev rules **unmodified**, with `OWNER="openlinkhub"`. The
  `GROUP=` rewrite `remote-install.sh` performs is only correct for a
  user-service install.
- Asserts the invariants before it writes: loopback-only listener, and a refusal
  to enable DDR4 lighting without an explicit SMBus id.
- Rotated logs follow a 14-day retention policy rather than a one-off wipe, so a
  later run cannot delete logs you still need. `stdout.log` itself is the
  daemon's and is left alone.

## 1. Why the handbook procedure cannot work

Chapter 5 §5 and the matching block in
`src/sovereign-workstation-setup/new_sovereign-workstation-setup.yml` (lines
116–175) are generated draft, not a procedure. Six of its claims are wrong, and
the first is fatal on its own.

| Handbook / playbook | Upstream reality |
| :--- | :--- |
| `git clone https://github.com/m-weigand/openlinkhub.git`, `make build`, `cp bin/openlinkhub` | **That repository does not exist.** Upstream is `jurkovic-nikola/OpenLinkHub`, distributed as a release tarball, a `.deb` and a PPA. The playbook task fails at `git clone` |
| Binary at `/usr/local/bin/openlinkhub` | `~/OpenLinkHub/OpenLinkHub` for the tarball install; `/opt/OpenLinkHub/` for the `.deb` |
| `/etc/openlinkhub/openlinkhub.json`, keys `device_vendor_id`, `pump`, `fan_profiles[]`, named devices `TITAN_360_RX_FAN_1` … | Invented schema. Real file is `config.json` beside the binary, and it holds daemon settings only — see §6. Fan curves and lighting live in the daemon's own database, edited in a WebUI |
| `openlinkhub --config <file>` | No such flag. The daemon reads `config.json` from its working directory |
| Unit `openlinkhub.service`, system-wide, `ProtectSystem=full`, `ProtectHome=read-only` | Upstream unit is `OpenLinkHub.service`, and the tarball installer makes it a **user** service under `~/.config/systemd/user/`. Those two directives would block the writes the daemon makes to its own directory |
| udev: `SUBSYSTEM=="usb"`/`"hidraw"`, `ATTR{idVendor}=="1b1c"`, `MODE="0666"` | Upstream `99-openlinkhub.rules` enumerates ~170 explicit product IDs at `MODE="0660"` with group ownership. The handbook version makes **every** Corsair HID world-writable to every local process |

Two further omissions account for most "no devices found" reports:

- **OpenRGB and OpenLinkHub contend for the same `hidraw` nodes.** Whichever
  process opens the iCUE LINK hub first holds it. Closing the OpenRGB window is
  not enough — its service and its autostart entry both have to go.
- **The installer adds you to a new group and then immediately starts the
  service.** The running login session does not have that group, so the first
  start comes up without device permissions. A re-login is mandatory.

### Hardware support (verified against `docs/supported-devices.md`, 2026-10-02)

| Device (from `lshw.txt`) | Upstream entry |
| :--- | :--- |
| `iCUE LINK System Hub`, USB `3:6.4` | `1b1c:0c3f`, supported, with a large sub-device list |
| `HX1200i Power Supply`, USB `3:6.2` | `iCUE LINK HX1200i` listed |
| RX140 / RX140 MAX chassis fans | `iCUE LINK RX`, `RX RGB`, `RX MAX`, `RX MAX RGB` listed |
| TITAN 360 RX AIO | TITAN family listed. The exact `TITAN 360 RX` string was not confirmed — **check what the daemon enumerates in §5** |

## 2. Pre-checks — read-only, run first

Nothing here changes state. Paste the whole block and keep the output.

```bash
echo "== Corsair USB =="            ; lsusb -d 1b1c:
echo "== hidraw nodes =="           ; ls -l /dev/hidraw* 2>/dev/null
echo "== who holds hidraw =="       ; sudo lsof /dev/hidraw* 2>/dev/null | head -20
echo "== OpenRGB processes =="      ; pgrep -a -i openrgb
echo "== OpenRGB system unit =="    ; systemctl list-unit-files | grep -i openrgb
echo "== OpenRGB user unit =="      ; systemctl --user list-unit-files | grep -i openrgb
echo "== autostart entries =="      ; ls -l ~/.config/autostart/ 2>/dev/null
echo "== existing OpenLinkHub =="   ; ls -ld ~/OpenLinkHub /opt/OpenLinkHub 2>/dev/null
echo "== openlinkhub group =="      ; getent group openlinkhub
echo "== relevant udev rules =="    ; ls -l /etc/udev/rules.d/ | grep -iE 'corsair|openlinkhub|openrgb'
echo "== handbook leftovers =="     ; ls -ld /etc/openlinkhub /usr/local/bin/openlinkhub 2>/dev/null
echo "== port 27003 =="             ; ss -ltnp | grep 27003
echo "== i2c buses (for RAM) =="    ; i2cdetect -l 2>/dev/null
echo "== amd-smi =="                ; command -v amd-smi || ls /opt/rocm/bin/amd-smi 2>/dev/null
echo "== cpu sensor chip =="        ; grep -l k10temp /sys/class/hwmon/hwmon*/name 2>/dev/null
```

Two of these decide what §3 has to clean up:

- `/etc/udev/rules.d/99-corsair-icuelink.rules` present means the broken playbook
  ran at some point. **Remove it** — it is the world-writable rule.
- `/usr/local/bin/openlinkhub` or `/etc/openlinkhub/` present means a partial
  install from the same source. Remove both; nothing reads them.

## 3. Retire OpenRGB

**Intent:** stop OpenRGB holding the Corsair HID nodes, without uninstalling it.
**Blast radius:** Corsair lighting reverts to firmware default until §5 is done.
Nothing else on the host touches these devices.
**Go-ahead required:** yes — `sudo`, and it changes service state.

```bash
# Stop whatever is running
pkill -x openrgb 2>/dev/null; pkill -x OpenRGB 2>/dev/null

# Disable both possible service shapes; one or both may not exist
systemctl --user disable --now openrgb.service 2>/dev/null
sudo systemctl disable --now openrgb.service 2>/dev/null

# KDE autostart — move, do not delete, so §9 can put it back
mkdir -p ~/.config/autostart.disabled
mv ~/.config/autostart/*[Oo]pen[Rr][Gg][Bb]*.desktop ~/.config/autostart.disabled/ 2>/dev/null

# Remove the handbook's world-writable rule if §2 found it
sudo rm -f /etc/udev/rules.d/99-corsair-icuelink.rules
sudo rm -f /usr/local/bin/openlinkhub
sudo rm -rf /etc/openlinkhub
sudo udevadm control --reload-rules && sudo udevadm trigger
```

**Verification:** `pgrep -a -i openrgb` returns nothing, and
`sudo lsof /dev/hidraw*` shows no OpenRGB holder.

Also turn off OpenRGB's own "Start at login" / "Start minimised" setting in its
GUI if you ever open it again — it rewrites the autostart file.

## 4. Install OpenLinkHub

**Intent:** the upstream release tarball, as a systemd **user** service.
**Blast radius:** creates system group `openlinkhub`, installs
`/etc/udev/rules.d/99-openlinkhub.rules`, unpacks `~/OpenLinkHub/`, writes
`~/.config/systemd/user/OpenLinkHub.service`. No system service, no root daemon.
**Go-ahead required:** yes — the script escalates with `sudo` for the group and
the udev rules.

Do not pipe it to a shell. Download, read, then run:

```bash
cd /tmp
curl -fsSLO https://raw.githubusercontent.com/jurkovic-nikola/OpenLinkHub/main/remote-install.sh
less remote-install.sh          # confirm it matches what §4.1 describes
bash remote-install.sh
```

### 4.1 What the script does (read from source, 2026-10-02)

1. Resolves the newest release's `.tar.gz` from the GitHub API and downloads it.
2. Extracts into `$HOME`, producing `~/OpenLinkHub/`.
3. Rewrites `OWNER="openlinkhub"` to `GROUP="openlinkhub"` in the bundled
   `99-openlinkhub.rules`, then under `sudo`: creates group `openlinkhub` (first
   free GID counting down from 999), adds you to it, copies the rules to
   `/etc/udev/rules.d/` at mode 644, reloads and triggers udev, and `chown -R`s
   the app directory to you.
4. Writes `~/.config/systemd/user/OpenLinkHub.service` with
   `WorkingDirectory=~/OpenLinkHub`, `Restart=always`, `RestartSec=5`.
5. `systemctl --user enable --now OpenLinkHub.service`.
6. Prints `http://127.0.0.1:27003/`.

It pulls *latest* with no checksum. To pin instead, take the tarball from the
releases page, verify it yourself, extract to `$HOME`, and do steps 3–5 by hand.

### 4.2 Expect the first start to fail

`usermod -aG` does not affect the session you are in. The service starts
immediately and will come up without permission on the HID nodes.

```bash
# Log out of the Plasma session and back in — a reboot also works
systemctl --user restart OpenLinkHub.service
systemctl --user status OpenLinkHub.service
journalctl --user -u OpenLinkHub -n 80 --no-pager
```

If the binary refuses to start at all, check its dynamic links:
`ldd ~/OpenLinkHub/OpenLinkHub | grep -i 'not found'`. The prebuilt binary wants
`libudev` and PipeWire; on Kubuntu both are normally present already.

### 4.3 Survive logout

A user service stops when your last session ends. If you want fan control to
hold while logged out or over SSH only:

```bash
sudo loginctl enable-linger "$USER"
```

**Unverified assumption:** with the daemon stopped, the iCUE LINK hub is expected
to fall back to its own firmware curve rather than stopping the fans. Confirm it
before trusting linger-off — stop the service, watch RPM in the BIOS-independent
reading for a minute, and record the result here.

## 5. Verify enumeration

```bash
ss -ltnp | grep 27003              # must show 127.0.0.1:27003, never 0.0.0.0
xdg-open http://127.0.0.1:27003/
```

In the WebUI, confirm the device list contains: the iCUE LINK System Hub, the
TITAN 360 RX pump and its three radiator fans, the five RX140 chassis fans
(3 top, 1 rear, 1 bottom MAX), and the HX1200i. **Write the exact device strings
the daemon reports into this section** — they replace the invented
`TITAN_360_RX_FAN_1` names in Chapter 5.

Per Invariant 3, this listener stays on loopback. It gets no Caddy site block and
no hostname.

## 6. Configure `~/OpenLinkHub/config.json`

Daemon settings only — fan curves are set in the WebUI, not here. Keys that
matter on this host, against upstream defaults:

| Key | Default | Set to | Why |
| :--- | :--- | :--- | :--- |
| `listenAddress` | `127.0.0.1` | leave | Invariant 3 |
| `listenPort` | `27003` | leave | No clash with 8080/8081/8090/8188/1234/11434 |
| `cpuSensorChip` | `k10temp` | leave | Correct for the 5900X. `zenpower` is not installed |
| `amdGpuIndex` | `0` | leave | Single GPU |
| `amdsmiPath` | `""` | `/opt/rocm/bin/amd-smi` | Confirm the path from §2 first. Without it the chassis fans cannot follow GPU temperature, which is the whole point on an inference host |
| `graphProfiles` | `false` | `true` | Interpolated curves instead of the step curves Chapter 5 proposed |
| `memory` | `false` | see §7 | DDR4 lighting — do this **second**, not now |
| `enableMotherboard` | `false` | leave `false` | PWM header control on the MSI X570 Tomahawk. Out of scope and it adds a failure mode |

Edit, then `systemctl --user restart OpenLinkHub.service`.

Build the curves in the WebUI, keeping the intent of Chapter 5 §5B but sourcing
them properly: radiator fans and pump on coolant temperature, chassis fans on
whichever of CPU package and GPU edge is higher.

## 7. RAM lighting — the last thing OpenRGB was doing

The 2 × 16 GB `CMR32GX4M2C3200C16` are Vengeance RGB PRO, DDR4, addressed over
SMBus. This is the one function that would otherwise keep OpenRGB alive.

Do it only after §5 and §6 are confirmed working, and as a separate change:

```bash
sudo modprobe i2c-dev
i2cdetect -l | grep -i piix4      # note the bus number
```

Then in `config.json`: `"memory": true`, `"memoryType": 4`,
`"memorySmBus": "i2c-N"` with N from above, and leave `decodeMemorySku: true`.
Persist the module with `echo i2c-dev | sudo tee /etc/modules-load.d/i2c-dev.conf`.

**Risk:** pointing the daemon at the wrong SMBus can stall the bus. If the
restart hangs or sensors go missing, set `memory` back to `false` and restart.

## 8. Verification checklist

- [ ] `pgrep -a -i openrgb` empty, and no OpenRGB autostart entry
- [ ] `systemctl --user is-active OpenLinkHub` → `active`
- [ ] `journalctl --user -u OpenLinkHub` free of permission errors
- [ ] `ss -ltnp | grep 27003` bound to `127.0.0.1` only
- [ ] All eight fans, the pump and the PSU enumerated in the WebUI
- [ ] A curve change in the WebUI produces an audible RPM change within ~5 s
- [ ] Setting survives `systemctl --user restart OpenLinkHub.service`
- [ ] Setting survives a reboot
- [ ] Under a `check_gpu_tflops.py` run, chassis fans ramp on GPU temperature
- [ ] `/etc/udev/rules.d/99-corsair-icuelink.rules` is gone

## 9. Rollback

```bash
systemctl --user disable --now OpenLinkHub.service
rm -f ~/.config/systemd/user/OpenLinkHub.service
systemctl --user daemon-reload
sudo rm -f /etc/udev/rules.d/99-openlinkhub.rules
sudo udevadm control --reload-rules && sudo udevadm trigger
rm -rf ~/OpenLinkHub
sudo gpasswd -d "$USER" openlinkhub && sudo groupdel openlinkhub
sudo loginctl disable-linger "$USER"

# Restore OpenRGB
mv ~/.config/autostart.disabled/*.desktop ~/.config/autostart/ 2>/dev/null
sudo systemctl enable --now openrgb.service 2>/dev/null
```

Then log out and back in to drop the group.

## 10. Drift to close once this is verified

| Artifact | Action |
| :--- | :--- |
| `05_Systems_Benchmarking_CPU_GPU_Tuning_and_OpenLinkHub.md` §5 | Replace A/B/C wholesale. The udev rule, the JSON schema and the systemd unit are all wrong, and §5B's device names do not exist |
| `src/sovereign-workstation-setup/new_sovereign-workstation-setup.yml` lines 116–175 | **Still present.** Delete the four OpenLinkHub tasks when the monolith goes. `src/ansible/roles/openlinkhub/` is now the replacement; until then the monolith must not be run |
| `src/ansible/host_vars/` | **Fixed 2026-10-02 — tree-wide defect, found by the first run of this playbook.** `host_vars/quantum.yml` sat at the tree root, where Ansible never looks: it resolves `host_vars/` beside the inventory source and beside the directory of the playbook being parsed, and with `import_playbook` the latter is `playbooks/`, never the root. So the file the tree README calls "the point of the exercise" had never been read by anything, `site.yml` included. Every role referencing `admin_user`, `ports.*`, `quantum_gid`, `ollama_models_dir` or `vault_path` would have failed on an undefined variable at first contact. Moved to `inventory/host_vars/quantum.yml`, verified in all four playbook/inventory combinations against core 2.21.4 |
| `src/ansible/` | **Done 2026-10-02.** `roles/openlinkhub/`, `playbooks/openlinkhub.yml` (guarded, `-e confirm_apply=true`), `openlinkhub_gid: 6001` and `ports.openlinkhub: 27003` in `host_vars/quantum.yml`, the guarded list in `site.yml`, and the tree README. Syntax-checked under ansible-core 2.21.4; `config.json` and the unit template verified by rendering. Never run against the host |
| `Operator Reference` §1, cooling row | Currently "TITAN 360 RX AIO + RX140 fans via OpenLinkHub … *fans per Ch 1/5*". Ch 5 is not a source. Re-cite to this runbook and to live enumeration |
| Risk Register | Add: handbook chapters carry fabricated procedures with no provenance marker, and the playbook was written from them. Ch 5 §5 is the worked example |

---
**Navigation:** [Ch 5: Benchmarks & Tuning](../Handbook/05_Systems_Benchmarking_CPU_GPU_Tuning_and_OpenLinkHub.md) ∙ [Ch 1: Hardware Topology](../Handbook/01_Hardware_Topology_and_PCIe_Optimization.md) ∙ Operator Reference
