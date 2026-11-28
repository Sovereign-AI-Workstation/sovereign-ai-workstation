---
aliases:
  - Workstation Init
date created: Sunday, August 30th 2026, 10:10:46 am
date modified: Sunday, August 30th 2026, 10:13:03 am
linter-yaml-title-alias: Workstation Init
tags: []
title: Workstation Init
---

# Workstation Init

> **Current state, 2026-09-22.** The playbook deploys `workstation-init.sh` from this folder; the text below is the original generated draft. Site settings go in `/etc/default/workstation-init`: `STACK_USER`, `COMPOSE_FILE`, `COMPOSE_ENV_FILE`, `STEP_CA_HEALTH_URL`, `REQUIRED_MOUNTS` and `OPTIONAL_MOUNTS`. The container stack is started only when `STACK_USER` and `COMPOSE_FILE` are both set, and it runs as that user through `runuser`. `/var/lib/lancedb` is optional, because its drive is not installed. Exit codes: `2` means a required mount is missing and nothing was started; `3` means at least one service failed to start.


This unified startup script handles the hardware checks and service choreography required to spin up your workstation's entire private AI ecosystem on boot.

## Core Operations Executed by the Startup Daemon

1.  **Administrative Privilege Enforcement:**
    - Verifies root execution context (`sudo`) and establishes a centralized, system-administrator-grade log surface at ** `/var/log/workstation-init.log` **.
2.  **Strict Physical Mount Verification:**
    - Iterates through your FHS-compliant drives (**Samsung 970 EVO Plus 1 TB**, **WDC 2 TB HDD**, **Toshiba 1 TB HDD**, **Crucial BX 500 120 GB**, and **Samsung 970 EVO 256 GB**) to verify they are writeable and clean.
    - _System Guard:_ If a critical storage partition is missing or locked in a read-only state (e.g., Windows leaving an NTFS dirty lock on your shared drive), **the script safely aborts the startup loop** to prevent phantom database writes or file systems pollution.
3.  **Sequential Cryptographic Transport Bootstrap:**
    - Starts your private certificate authority (** `step-ca` **) natively in systemd.
    - Pauses briefly to let the CA generate dynamic certificates, then boots your local **Caddy reverse proxy** to automatically bind your unauthenticated ports behind secure, offline HTTPS tunnels.
4.  **Isolating Container Microservices:**
    - Configures the rootless Podman user context socket and launches your complete local tokenization and diagramming stack (**Microsoft Presidio**, **Databunker**, **Kroki**, and **Structurizr**). It routes all active log files and rendering caches onto your dedicated **Crucial BX 500 SATA SSD sandbox**.
5.  **Bare-Metal GPU Inference Initialization:**
    - Verifies that your physical AMD direct rendering nodes (`/dev/kfd` and `/dev/dri`) are fully addressable, then initializes **Ollama** to bind natively to your host's loopback interface.
6.  **Autonomous Agent Bootstrap:**
    - Warms up the inference engines, then initializes your background **OpenClaw action gateway** to begin monitoring active workspace directories and private mobile channels.

---

## How to Deploy This Script Natively on Boot

To run this unified orchestration daemon automatically every time your Kubuntu host system boots up, you can register it as a native systemd unit file:

1.  Move the executable script to your local system binaries:

    ```bash
    sudo mv ~/Downloads/workstation-init.sh /usr/local/bin/workstation-init.sh
    sudo chmod +x /usr/local/bin/workstation-init.sh
    ```

2.  Create a systemd unit file:

    ```bash
    sudo nano /etc/systemd/system/workstation-init.service
    ```

3.  Inject the following service unit parameters:

    ```ini
    [Unit]
    Description=Sovereign AI Workstation Storage Validation and Service Orchestration
    After=network.target local-fs.target
    Wants=step-ca.service

    [Service]
    Type=oneshot
    RemainAfterExit=yes
    ExecStart=/usr/local/bin/workstation-init.sh
    StandardOutput=journal+console
    StandardError=journal+console

    [Install]
    WantedBy=multi-user.target
    ```

4.  Reload the daemon and enable the service on system boot:

    ```bash
    sudo systemctl daemon-reload
    sudo systemctl enable workstation-init.service
    ```

You now have a fully coordinated startup sequence that ensures your physical storage is clean and mounts your local databases, private CA layers, reverse proxies, and agent interfaces sequentially!

---
