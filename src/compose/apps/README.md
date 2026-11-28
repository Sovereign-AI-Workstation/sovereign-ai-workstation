---
type: runbook
subject: App pods as compose files
artifact: src/compose/apps
status: draft
owner: valdemar
tags: [podman, compose, quadlet, open-webui, anythingllm, open-notebook]
date: 2026-10-14
---

# App compose files (generated)

`open-webui.yml`, `anythingllm.yml` and `open-notebook.yml` are **generated**
from the Quadlet templates in `roles/open_webui`, `roles/anythingllm` and
`roles/open_notebook`, rendered with `host_vars/quantum.yml` (image digests,
ports, models, URLs). **Never edit them.** On quantum the Quadlets are what
runs; these files are the readable, diffable, runnable-elsewhere equivalent.

```bash
cd src/ansible
make compose          # regenerate (no sudo, deploys nothing)
make compose-check    # exit 1 + diff when stale
```

Run `make compose` after any change to those roles' templates or defaults, or
to `host_vars` values they use (a digest bump, a port, the model list), and
commit the regenerated files with the change.

## How a Quadlet pod maps

| Quadlet | Compose |
| :--- | :--- |
| `Image=repo@sha256:…` | `image:` (the digest pin is preserved; the converter refuses an unpinned image) |
| `PublishPort=127.0.0.1:…` | `ports:` on the service that owns the network namespace (the converter refuses a port without the loopback prefix) |
| `[Pod] Network=pasta:-T,8080,-T,11434` | `network_mode: pasta:…` on the owning service |
| other containers in the pod | `network_mode: service:<owner>` (shared `127.0.0.1`, as in the pod) |
| `UserNS=` | `userns_mode:` on each service |
| `Requires=`/`After=` | `depends_on: … service_started` |
| `EnvironmentFile=`, secret `Volume=` | `env_file:` / `volumes:` with `${HOME}/.config/sovereign-stack/credentials/…` |
| `NoNewPrivileges`, `User`, `Exec`, `Restart` | `security_opt`, `user`, `command`, `restart` |

No podman pod is created (`x-podman.in_pod: false`): podman-compose 1.6.0 adds a
per-container `--network` and `-p` inside a pod, which podman rejects.

## Fail-closed rules in the converter

It stops with an error, and writes nothing, on: a Quadlet directive it does not
map (add a mapping rather than lose the setting), an image without a digest, a
published port without `127.0.0.1:`, host networking, or a secret-looking
`Environment=` value that is not a `*_FILE` path or the documented `gateway`
placeholder (invariant 4).

## Known differences from the Quadlets

- **No systemd.** `Restart=on-failure` becomes `restart: on-failure`, but there
  is no unit ordering at boot, no `TimeoutStartSec`, no linger. On quantum keep
  using `make apps`.
- **Shared network namespace.** In Open Notebook, SurrealDB owns it. If it
  restarts, restart `open-notebook` too. A real pod's infra container does not
  have this weakness.
- **One stack per host.** The container names and ports are the Quadlets', so do
  not run these files on quantum while the Quadlet units are running.

## Status

Rendered with ansible-core 2.17 from the real templates and `host_vars`, and
checked with `podman-compose 1.6.0 --dry-run` against a stub `podman` (the
`create` commands carry the intended `--network`, `-p`, `--userns` and
`--requires`). **Not run with a real podman, and not tested on quantum.**
Before relying on them: `podman-compose -f open-webui.yml up -d` on a scratch
host, then check `ss -ltn` shows only `127.0.0.1:3080`, and
`curl -s http://127.0.0.1:3080/health`.
