/**
 * Diagnostics for a STDIO-transport process.
 *
 * `stdout` is the JSON-RPC channel and carries nothing but protocol frames —
 * a single stray `console.log` corrupts the stream and desynchronises the
 * gateway. Every diagnostic therefore goes to `stderr`, which Podman keeps
 * separate from the pipe the gateway reads.
 */

type Level = "debug" | "info" | "warn" | "error";

const LEVEL_ORDER: Record<Level, number> = {
  debug: 10,
  info: 20,
  warn: 30,
  error: 40,
};

function configuredLevel(): Level {
  const raw = (process.env["LOG_LEVEL"] ?? "info").toLowerCase();
  return raw in LEVEL_ORDER ? (raw as Level) : "info";
}

const threshold = LEVEL_ORDER[configuredLevel()];

function emit(level: Level, message: string, fields?: Record<string, unknown>): void {
  if (LEVEL_ORDER[level] < threshold) return;
  const line = JSON.stringify({
    ts: new Date().toISOString(),
    level,
    msg: message,
    ...fields,
  });
  process.stderr.write(`${line}\n`);
}

export const logger = {
  debug: (message: string, fields?: Record<string, unknown>) => emit("debug", message, fields),
  info: (message: string, fields?: Record<string, unknown>) => emit("info", message, fields),
  warn: (message: string, fields?: Record<string, unknown>) => emit("warn", message, fields),
  error: (message: string, fields?: Record<string, unknown>) => emit("error", message, fields),
};
