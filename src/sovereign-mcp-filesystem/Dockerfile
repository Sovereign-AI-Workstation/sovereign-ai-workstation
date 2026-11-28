# ==========================================
# Stage 1: Build Environment
# ==========================================
FROM node:22-alpine AS builder
WORKDIR /build

# Install dependencies separately to leverage Docker layer caching
COPY package*.json ./
RUN npm ci

# Copy the TypeScript source code (representing the PlantUML classes)
COPY tsconfig.json ./
COPY src/ ./src/

# Compile the Node.js application to vanilla JavaScript
RUN npm run build

# ==========================================
# Stage 2: Minimal Production Runtime
# ==========================================
FROM node:22-alpine AS runtime
WORKDIR /app

# Copy only the compiled assets and package manifests from the builder
COPY --from=builder --chown=node:node /build/package*.json ./
COPY --from=builder --chown=node:node /build/dist ./dist

# Install only production dependencies, stripping out dev tools to minimise
# attack surface. This runs before the USER switch because /app is owned by
# root in the base image; npm would fail with EACCES as the node user.
RUN npm ci --omit=dev && npm cache clean --force

# Enforce security: use the built-in unprivileged 'node' user (UID 1000).
# This is critical for mapping correctly to rootless Podman namespaces.
USER node

# Define internal environment variables
# The restricted sandbox directory the server is permitted to read/write
ENV SECURE_MOUNT_PATH="/srv/projects"
# The local tokenization interceptor. 8081, not 8080: the gateway owns 8080 on
# this workstation, and pointing the MCP server there would send file contents
# to the gateway's OpenAI endpoint instead of the tokenizer.
ENV HASHER_ENDPOINT="http://127.0.0.1:8081/v1"
# Fail closed: refuse to move file content if the tokenizer is unreachable
ENV TOKENIZATION_MODE="enforce"
# Diagnostics go to stderr; stdout is reserved for JSON-RPC frames
ENV LOG_LEVEL="info"
ENV NODE_ENV="production"

# NOTE: No EXPOSE directive is used.
# MCP servers communicate over STDIO pipes, meaning this container
# exposes zero attack surface to the TCP/IP network stack.

# Execute the protocol router
ENTRYPOINT ["node", "dist/index.js"]
