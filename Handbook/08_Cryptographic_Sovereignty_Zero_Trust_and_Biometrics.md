---
title: "08 Cryptographic Sovereignty Zero Trust and Biometrics"
type: workstation-handbook
tags: [apparmor, caddy, mtls, howdy, yubikey, biometrics, pam]
---

# Chapter 8: Cryptographic Sovereignty, Zero Trust, & Biometrics

## 1. AppArmor Mandatory Access Control Profile for OpenClaw (`/etc/apparmor.d/usr.bin.python3.openclaw`)

```text
#include <tunables/global>
/usr/bin/python3.openclaw {
  #include <abstractions/base>
  #include <abstractions/nameservice>
  #include <abstractions/python>

  /usr/bin/python3 mr,
  /usr/include/** r,
  /usr/lib/python3*/** r,
  /usr/local/lib/python3*/** r,

  deny /home/*/.ssh/** rw,
  deny /home/*/.gnupg/** rw,
  deny /root/** rw,

  /var/lib/containers/openclaw/ r,
  /var/lib/containers/openclaw/** rwk,
  /srv/projects/second-brain/ r,
  /srv/projects/second-brain/** rwk,

  /bin/bash ix,
  /bin/sh ix,
  /usr/bin/git ix,
  /usr/bin/curl ix,

  network tcp,
}
```

## 2. Caddy Reverse Proxy with mTLS (`/etc/caddy/Caddyfile`)

```text
{
    local_certs
    skip_install_trust
}

gateway.sovereign.local {
    tls {
        ca https://ca.sovereign.local/acme/acme/directory
        ca_root /etc/step-ca/certs/root_ca.crt
        client_auth {
            mode require_and_verify
            trusted_ca_cert_file /etc/step-ca/certs/root_ca.crt
        }
    }
    reverse_proxy 127.0.0.1:8080 {
        flush_interval -1
    }
}
```

## 3. Biometric IR Facial Recognition & YubiKey 5 NFC Setup

### A. Logitech BRIO 4K Setup via `Howdy`
```bash
sudo apt install -y howdy v4l-utils
# Map IR video device stream (/dev/video2) and configure
sudo howdy config # set device_path = /dev/video2, dark_threshold = 60, certainty = 3.5
sudo howdy add -U operator
```

### B. YubiKey 5 NFC Hardware Key Mapping
```bash
sudo apt install -y libpam-u2f pamu2fcfg yubikey-touch-detector
mkdir -p ~/.config/Yubico && pamu2fcfg > ~/.config/Yubico/u2f_keys
```

### C. Non-Blocking PAM Rules (`/etc/pam.d/sudo` & `/etc/pam.d/sddm`)
Add the following `sufficient` rules at the top of `/etc/pam.d/sudo` and `/etc/pam.d/sddm`:

```text
# 1. Howdy IR Facial Recognition (~0.5s response)
auth       sufficient   pam_howdy.so

# 2. YubiKey 5 NFC Hardware Touch Tap
auth       sufficient   pam_u2f.so authfile=/home/operator/.config/Yubico/u2f_keys cue

# 3. Standard Password Fallback
@include common-auth
```

---
**Navigation:** [Overview](00_Overview_and_Architecture.md) ∙ [Ch 1: Hardware Topology](01_Hardware_Topology_and_PCIe_Optimization.md) ∙ [Ch 2: Host OS & Boot](02_Host_OS_Setup_fstab_and_Boot_Customization.md) ∙ [Ch 3: WSL2 Mounting](03_Windows_and_WSL2_Physical_Drive_Mounting.md) ∙ [Ch 4: AI Software Stack](04_Sovereign_Software_Stack_and_Cross_OS_AI.md) ∙ [Ch 5: Benchmarks & Tuning](05_Systems_Benchmarking_CPU_GPU_Tuning_and_OpenLinkHub.md) ∙ [Ch 6: Session State](06_Harness_State_Preservation_and_Backups.md) ∙ [Ch 7: Obsidian Vault](07_Obsidian_Knowledge_Management_and_Git_Sync.md) ∙ [Ch 8: Zero Trust & Biometrics]() ∙ [Ch 9: Mobile Edge NPU](09_Mobile_Edge_Client_Intel_NPU_Integration.md)
