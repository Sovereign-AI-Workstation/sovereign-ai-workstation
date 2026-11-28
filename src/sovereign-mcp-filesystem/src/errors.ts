/**
 * Typed failures raised by the server components.
 *
 * Every error carries a JSON-RPC code so the protocol router can translate it
 * into a wire frame without re-deriving intent from a message string.
 */

import { JsonRpcErrorCode } from "./types.js";

export class ServerError extends Error {
  readonly code: number;
  readonly data: unknown;

  constructor(code: number, message: string, data?: unknown) {
    super(message);
    this.name = new.target.name;
    this.code = code;
    this.data = data;
  }
}

/**
 * Raised by `PathValidator` when a path resolves outside the sandbox root.
 *
 * The validator throws rather than returning a boolean so that a caller who
 * forgets to check the result cannot accidentally read the disk
 * (validation report #22 — fail closed).
 *
 * The message deliberately never echoes the resolved host path, so a probing
 * client cannot map the host filesystem by reading error strings.
 */
export class SandboxViolationError extends ServerError {
  constructor(message: string, data?: unknown) {
    super(JsonRpcErrorCode.SANDBOX_VIOLATION, message, data);
  }
}

/** Raised when the local tokenization middleware refuses, errors, or times out. */
export class TokenizationError extends ServerError {
  constructor(message: string, data?: unknown) {
    super(JsonRpcErrorCode.TOKENIZATION_FAILURE, message, data);
  }
}

/** Raised for physical disk failures (missing file, EACCES, oversized read). */
export class IoError extends ServerError {
  constructor(message: string, data?: unknown) {
    super(JsonRpcErrorCode.IO_FAILURE, message, data);
  }
}

/** Raised when tool arguments fail schema validation. */
export class InvalidParamsError extends ServerError {
  constructor(message: string, data?: unknown) {
    super(JsonRpcErrorCode.INVALID_PARAMS, message, data);
  }
}
