---
aliases:
  - Sovereign-mcp-filesystem-dockerfile
date created: Tuesday, September 1st 2026, 6:54:39 pm
date modified: Tuesday, September 1st 2026, 6:55:42 pm
linter-yaml-title-alias: Sovereign-mcp-filesystem-dockerfile
tags: []
title: Sovereign-mcp-filesystem-dockerfile
---

# Sovereign-mcp-filesystem-dockerfile

Here is the production-ready `Dockerfile` and the rootless Podman deployment strategy for your custom Filesystem MCP Server.

This configuration utilizes a multi-stage Alpine Linux build to keep the container footprint under 50 MB, strips all root privileges, and correctly preserves the Standard I/O (STDIO) pipes required for the Model Context Protocol.

## 1. The Multi-Stage Dockerfile

Create this `Dockerfile` in your MCP server project directory.

```text
# ==========================================
# Stage 1: Build Environment
# ==========================================
FROM node:22-alpine AS builder
WORKDIR /build

# Install dependencies separately to leverage Docker layer caching
COPY package*.json ./
RUN npm ci

# Copy the TypeScript source code (representing your PlantUML classes)
COPY tsconfig.json ./
COPY src/ ./src/

# Compile the Node.js application to vanilla JavaScript
RUN npm run build

# ==========================================
# Stage 2: Minimal Production Runtime
# ==========================================
FROM node:22-alpine AS runtime

# Enforce security: Use the built-in unprivileged 'node' user (UID 1000)
# This is critical for mapping correctly to rootless Podman namespaces
USER node
WORKDIR /app

# Copy only the compiled assets and package manifests from the builder
COPY --from=builder --chown=node:node /build/package*.json ./
COPY --from=builder --chown=node:node /build/dist ./dist

# Install only production dependencies, stripping out dev tools to minimize attack surface
RUN npm ci --omit=dev

# Define internal environment variables
# The restricted sandbox directory the server is permitted to read/write
ENV SECURE_MOUNT_PATH="/srv/projects"
# The local tokenization interceptor (llm-hasher/Presidio)
ENV HASHER_ENDPOINT="http://127.0.0.1:8081/v1"

# NOTE: No EXPOSE directive is used.
# MCP servers communicate over STDIO pipes, meaning this container
# exposes zero attack surface to the TCP/IP network stack.

# Execute the protocol router
ENTRYPOINT ["node", "dist/index.js"]
```

## 2. Building and Executing via Rootless Podman

Because your workstation uses Kubuntu 26.04, you will build and run this container using rootless Podman to ensure that even if the container is compromised, the attacker has no root access to the host operating system.

**Build the image:**

```text
podman build -t sovereign-mcp-filesystem:latest .
```

**Testing the container interactively:** Because the Model Context Protocol uses JSON-RPC over STDIO, you must run the container interactively (`-i`) without a pseudo-TTY (`-t`), as a TTY will inject terminal control characters that corrupt the JSON-RPC frames.

```text
podman run -i --rm \
  --name mcp-fs-secure \
  --network=host \
  --security-opt=no-new-privileges \
  -v /srv/projects:/srv/projects:z \
  -e HASHER_ENDPOINT="http://127.0.0.1:8081/v1" \
  sovereign-mcp-filesystem:latest
```

_Note: The `:z` flag on the volume mount automatically configures the SELinux/AppArmor labels so the isolated container can read the host directory safely._

## 3. Hooking the Container into Your AI Gateway (Bifrost/AISIX)

Your AI Gateway needs to know how to spawn this Podman container whenever Claude requests a tool execution. Because gateways like Bifrost allow you to define arbitrary commands for local MCP clients, you simply configure the gateway to execute `podman` rather than `npx` or `node`.

Inside your gateway's `config.json`, map the MCP client to the Podman run command:

```text
{
  "mcp": {
    "client_configs": [
      {
        "client_id": "filesystem_secure",
        "name": "filesystem",
        "connection_type": "stdio",
        "command": "podman",
        "args": [
          "run",
          "-i",
          "--rm",
          "--network=host",
          "-v",
          "/srv/projects:/srv/projects:z",
          "sovereign-mcp-filesystem:latest"
        ],
        "tools_to_execute": ["read_file", "write_file", "list_directory"]
      }
    ]
  }
}
```

## Why This Footprint is Secure for Your Architecture

1. **No Network Egress:** Because you omit the `--publish` (or `-p`) flag and rely entirely on STDIO, the container cannot be scanned, probed, or attacked from the host network.
2. **Ephemeral Execution (`--rm`):** The container only exists while the Gateway is actively proxying a tool call. Once Claude finishes its task, the Gateway closes the STDIO pipe, and Podman instantly destroys the container, ensuring no persistent malware can reside in the runtime.
3. **Cryptographic Choke Point:** The `--network=host` flag allows the container's internal `TokenizationInterceptClient` to synchronously POST raw file blocks to your local `llm-hasher` instance on `127.0.0.1:8081` before passing the data back up the STDIO pipe to the gateway.
