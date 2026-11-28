/**
 * TokenizationInterceptClient — the semantic gatekeeper.
 *
 * C4 L3 component: "Tokenization Intercept Client".
 * C4 L4 class:     `TokenizationInterceptClient`.
 *
 * This is the choke point the whole architecture exists for. Raw disk content
 * never reaches the JSON-RPC response without passing `/v1/tokenize`, and
 * LLM-authored content never reaches the disk without passing `/v1/detokenize`.
 *
 * The client fails **closed**. If llm-hasher is down, slow, or returns an
 * unexpected body, the call throws and the tool reports an error — it never
 * degrades to returning the raw plaintext, because a degraded read here is
 * exactly the data leak the pipeline was built to prevent.
 *
 * Transport note: the container runs with `--network=host` and talks to
 * llm-hasher on loopback, so no traffic leaves the machine. The endpoint is
 * asserted to be loopback at construction time to keep it that way.
 */

import { TokenizationError } from "./errors.js";
import { logger } from "./logger.js";

/** Direction of travel through the middleware. */
type Operation = "tokenize" | "detokenize";

export interface Tokenizer {
  tokenize(rawContent: string): Promise<string>;
  detokenize(tokenizedContent: string): Promise<string>;
}

export interface TokenizationClientOptions {
  hasherEndpoint: string;
  requestTimeoutMs: number;
  /** Correlates a read with its later write-back inside llm-hasher's vault. */
  sessionId: string;
}

const LOOPBACK_HOSTS = new Set(["localhost", "127.0.0.1", "::1", "[::1]"]);

export class TokenizationInterceptClient implements Tokenizer {
  private readonly hasherEndpoint: string;
  private readonly requestTimeoutMs: number;
  private readonly sessionId: string;

  constructor(options: TokenizationClientOptions) {
    this.hasherEndpoint = options.hasherEndpoint.replace(/\/+$/, "");
    this.requestTimeoutMs = options.requestTimeoutMs;
    this.sessionId = options.sessionId;

    const url = new URL(this.hasherEndpoint);
    if (!LOOPBACK_HOSTS.has(url.hostname)) {
      // Plaintext is POSTed to this endpoint. If it is not loopback, the
      // "secrets never cross the network perimeter" guarantee is void.
      throw new TokenizationError(
        `HASHER_ENDPOINT must point at loopback; got "${url.hostname}". ` +
          `Plaintext is sent to this address before tokenization.`,
      );
    }
  }

  /** Ingestion: raw disk content in, PII-scrubbed FPE tokens out. */
  async tokenize(rawContent: string): Promise<string> {
    if (rawContent === "") return "";
    return this.postToEndpoint("tokenize", rawContent);
  }

  /** Egress: LLM-authored tokens in, real plaintext out, moments before write. */
  async detokenize(tokenizedContent: string): Promise<string> {
    if (tokenizedContent === "") return "";
    return this.postToEndpoint("detokenize", tokenizedContent);
  }

  private async postToEndpoint(operation: Operation, payload: string): Promise<string> {
    const url = `${this.hasherEndpoint}/${operation}`;
    const started = Date.now();

    let response: Response;
    try {
      response = await fetch(url, {
        method: "POST",
        headers: {
          "content-type": "application/json",
          accept: "application/json",
        },
        body: JSON.stringify({ text: payload, session_id: this.sessionId }),
        signal: AbortSignal.timeout(this.requestTimeoutMs),
      });
    } catch (cause) {
      // Includes the timeout abort. Deliberately no fallback path.
      throw new TokenizationError(
        `Tokenization middleware unreachable at ${url}. Refusing to move content ` +
          `without it. Is llm-hasher running on loopback?`,
        { cause: String(cause) },
      );
    }

    if (!response.ok) {
      throw new TokenizationError(
        `Tokenization middleware returned HTTP ${response.status} for /${operation}.`,
        { status: response.status },
      );
    }

    const body = await response.text();
    const result = extractText(body);
    if (result === undefined) {
      throw new TokenizationError(
        `Tokenization middleware returned an unrecognised body for /${operation}.`,
      );
    }

    // Never log the payload itself — pre-tokenization content is exactly the
    // sensitive material, and stderr may be captured by the gateway.
    logger.debug("tokenization round trip", {
      operation,
      bytesIn: Buffer.byteLength(payload, "utf8"),
      bytesOut: Buffer.byteLength(result, "utf8"),
      durationMs: Date.now() - started,
    });

    return result;
  }
}

/**
 * Pull the processed text out of the middleware's response.
 *
 * llm-hasher builds differ in field name, so the common spellings are accepted;
 * a bare JSON string is accepted too. Anything else returns `undefined` and the
 * caller fails the request rather than guessing.
 */
function extractText(body: string): string | undefined {
  let parsed: unknown;
  try {
    parsed = JSON.parse(body);
  } catch {
    return undefined;
  }

  if (typeof parsed === "string") return parsed;
  if (typeof parsed !== "object" || parsed === null) return undefined;

  const record = parsed as Record<string, unknown>;
  for (const key of ["text", "content", "result", "tokenized", "detokenized", "data"]) {
    const value = record[key];
    if (typeof value === "string") return value;
  }
  return undefined;
}

/**
 * Pass-through stand-in used when `TOKENIZATION_MODE=disabled`.
 *
 * Development only: with this in place, raw plaintext reaches the LLM. The
 * composition root logs a warning on every startup that installs it.
 */
export class PassthroughTokenizer implements Tokenizer {
  async tokenize(rawContent: string): Promise<string> {
    return rawContent;
  }

  async detokenize(tokenizedContent: string): Promise<string> {
    return tokenizedContent;
  }
}
