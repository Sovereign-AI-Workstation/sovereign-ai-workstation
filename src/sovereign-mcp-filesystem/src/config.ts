/**
 * Runtime configuration, read once at startup from the environment.
 *
 * The two variables the Dockerfile sets — `SECURE_MOUNT_PATH` and
 * `HASHER_ENDPOINT` — are the only ones required; everything else has a
 * conservative default so the container runs correctly with no `-e` flags
 * beyond those in the image.
 */

export interface ServerConfig {
  /** Sandbox root. Nothing outside this subtree is readable or writable. */
  secureMountPath: string;
  /** Base URL of the local llm-hasher API, e.g. `http://127.0.0.1:8081/v1`. */
  hasherEndpoint: string;
  /** Per-request timeout for tokenize/detokenize calls. */
  requestTimeoutMs: number;
  /** Hard ceiling on a single file read or write, in bytes. */
  maxFileBytes: number;
  /**
   * `enforce` (default) fails closed: if the tokenizer is unreachable, no file
   * content leaves the process. `disabled` bypasses the middleware entirely and
   * is for local development against a machine with no llm-hasher running —
   * raw plaintext then reaches the LLM.
   */
  tokenizationMode: "enforce" | "disabled";
  /** Follow symlinks that resolve back inside the sandbox. Off by default. */
  allowSymlinks: boolean;
  serverName: string;
  serverVersion: string;
}

function requireEnv(name: string, fallback: string): string {
  const value = process.env[name];
  return value !== undefined && value.trim() !== "" ? value.trim() : fallback;
}

function intEnv(name: string, fallback: number): number {
  const raw = process.env[name];
  if (raw === undefined || raw.trim() === "") return fallback;
  const parsed = Number.parseInt(raw, 10);
  if (!Number.isFinite(parsed) || parsed <= 0) {
    throw new Error(`Environment variable ${name} must be a positive integer, got "${raw}"`);
  }
  return parsed;
}

function boolEnv(name: string, fallback: boolean): boolean {
  const raw = process.env[name];
  if (raw === undefined || raw.trim() === "") return fallback;
  return ["1", "true", "yes", "on"].includes(raw.trim().toLowerCase());
}

export function loadConfig(env: NodeJS.ProcessEnv = process.env): ServerConfig {
  const mode = (env["TOKENIZATION_MODE"] ?? "enforce").trim().toLowerCase();
  if (mode !== "enforce" && mode !== "disabled") {
    throw new Error(`TOKENIZATION_MODE must be "enforce" or "disabled", got "${mode}"`);
  }

  // Trailing slash is stripped so path joins produce `/v1/tokenize`, not `/v1//tokenize`.
  const hasherEndpoint = requireEnv("HASHER_ENDPOINT", "http://127.0.0.1:8081/v1").replace(/\/+$/, "");

  return {
    secureMountPath: requireEnv("SECURE_MOUNT_PATH", "/srv/projects"),
    hasherEndpoint,
    requestTimeoutMs: intEnv("HASHER_TIMEOUT_MS", 10_000),
    maxFileBytes: intEnv("MAX_FILE_BYTES", 8 * 1024 * 1024),
    tokenizationMode: mode,
    allowSymlinks: boolEnv("ALLOW_SYMLINKS", false),
    serverName: "sovereign-mcp-filesystem",
    serverVersion: "1.0.0",
  };
}
