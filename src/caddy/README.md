> **Current state, 2026-09-22.** The hosts line below now includes `gateway.sovereign.local` and `databunker.sovereign.local`, which both have site blocks. `caddy adapt` passes on the current Caddyfile. Two findings are open (see `Review/Code Review 2026-09-22.md`): Caddy listens on `:443` on every interface, so the TLS-only sites (AnythingLLM, Structurizr, Kroki, Niolesk) can be reached from the LAN without a client certificate; and any certificate issued by step-ca is accepted by every mTLS site.


This configuration serves as your central secure ingress proxy, binding your unauthenticated local loopback services behind a unified, encrypted network plane.

---

### How the Central Reverse Proxy Configuration Operates:

1.  **Private CA Root Trust Configuration:**
    - The global configuration block hooks natively into your offline ** `step-ca` ** ACME directory (`https://ca.sovereign.local/...`) and references your local Root CA certificate (`/etc/step-ca/certs/root_ca.crt`). This allows Caddy to automatically fetch, renew, and trust cryptographic keys entirely offline.
2.  **Modern Transport Protocols:**
    - Explicitly restricts incoming connections to **TLS v 1.3** to guarantee the highest standard of transport cryptography across your workstation.
3.  **Enforcing Bidirectional Machine Identities (mTLS):**
    - For highly sensitive endpoints—such as **Ollama (`ollama.sovereign.local`)** and **Microsoft Presidio (`presidio.sovereign.local`)**—the configuration enables ** `client_auth require_and_verify` **.
    - This forces client applications (such as VS Code's `Continue.dev` extension or your background `OpenClaw` agent) to present a valid client certificate signed by your step-ca Root before any model inference or PII redacting instructions can be parsed.
4.  **WebSocket and Stream Compatibility:**
    - The configuration disables caching buffers (`flush_interval -1`) on your streaming endpoints to ensure that model completions are streamed to your IDE and browser instantly, token-by-token, with zero proxy-induced delay.
5.  **Offline Architectural Modeling Integration:**
    - Exposes secure domains for your entire offline plain-text visualization tools (including ** `modeling.sovereign.local` ** for Structurizr, ** `kroki.sovereign.local` ** for offline SVG rendering, and ** `niolesk.sovereign.local` ** for editing playgrounds).

---

### How to Deploy This Proxy Configuration:

To run Caddy with this file natively on your Kubuntu host:

1.  Move the configuration file to Caddy's system folder:
    ```bash
    sudo mv ~/Downloads/Caddyfile /etc/caddy/Caddyfile
    ```
2.  Configure your local hosts file (`/etc/hosts`) to map your local domains to your system loopback:
    ```text
    127.0.0.1 gateway.sovereign.local ollama.sovereign.local anythingllm.sovereign.local openclaw.sovereign.local modeling.sovereign.local kroki.sovereign.local niolesk.sovereign.local presidio.sovereign.local databunker.sovereign.local
    ```
3.  Restart Caddy to reload and start automatically requesting private certificates on boot:
    ```bash
    sudo systemctl restart caddy
    ```

You now have a unified, zero-trust cryptographic reverse proxy layer protecting your bare-metal GPU backends and containerized pipelines!

---

🌿 _Would you like me to update your Ansible playbook (`sovereign-workstation-setup.yml`) to automatically deploy this `Caddyfile` and write the corresponding local `/etc/hosts` DNS entries across your host configuration?_
