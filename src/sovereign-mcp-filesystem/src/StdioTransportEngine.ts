/**
 * StdioTransportEngine — the input/output parser.
 *
 * C4 L3 component: "STDIO Transport Engine".
 * C4 L4 class:     `StdioTransportEngine`.
 *
 * MCP's stdio transport is newline-delimited JSON: one JSON-RPC object per
 * line, and no embedded newlines. That is why the container is run with `-i`
 * but never `-t` — a pseudo-TTY injects terminal control characters that
 * corrupt the frames.
 *
 * Invariant this class exists to protect: **stdout carries protocol frames and
 * nothing else.** All diagnostics go to stderr via `logger`.
 */

import { logger } from "./logger.js";
import type { McpProtocolRouter } from "./McpProtocolRouter.js";
import {
  JsonRpcErrorCode,
  type JsonRpcError,
  type JsonRpcRequest,
  type JsonRpcResponse,
} from "./types.js";

/**
 * Upper bound on a single inbound frame. The limit is enforced while bytes
 * arrive, not after a line is complete: a peer that never sends a newline is
 * cut off at this size instead of growing the buffer until the container is
 * OOM-killed. (The previous readline-based reader buffered the whole line
 * first, so the check it made afterwards could not prevent that.)
 */
const MAX_FRAME_BYTES = 32 * 1024 * 1024;

const NEWLINE = 0x0a;

export interface TransportOptions {
  router: McpProtocolRouter;
  stdin?: NodeJS.ReadableStream;
  stdout?: NodeJS.WritableStream;
  /** Override the frame ceiling; tests use a small one. */
  maxFrameBytes?: number;
}

export class StdioTransportEngine {
  private readonly stdin: NodeJS.ReadableStream;
  private readonly stdout: NodeJS.WritableStream;
  private readonly router: McpProtocolRouter;
  private readonly maxFrameBytes: number;

  /** Stops consuming stdin; set by `listen()`. */
  private stopReading?: () => void;
  /** Serialises writes so concurrently-resolved responses never interleave. */
  private writeChain: Promise<void> = Promise.resolve();
  /** Kept so `close()` can wait for requests still in flight. */
  private readonly pending = new Set<Promise<void>>();

  constructor(options: TransportOptions) {
    this.router = options.router;
    this.stdin = options.stdin ?? process.stdin;
    this.stdout = options.stdout ?? process.stdout;
    this.maxFrameBytes = options.maxFrameBytes ?? MAX_FRAME_BYTES;
  }

  /** Begin consuming stdin. Resolves when the input stream closes. */
  listen(): Promise<void> {
    return new Promise<void>((resolve) => {
      // Bytes of the frame being assembled, kept as chunks so a large frame is
      // concatenated once rather than on every read.
      let partial: Buffer[] = [];
      let partialBytes = 0;
      // Set after an oversized frame, until its terminating newline arrives.
      let discarding = false;
      let finished = false;

      const oversized = () => {
        this.sendError({
          code: JsonRpcErrorCode.INVALID_REQUEST,
          message: `Frame exceeds the ${this.maxFrameBytes}-byte limit.`,
        });
      };

      const emit = (frame: Buffer) => {
        const trimmed = frame.toString("utf8").trim();
        if (trimmed === "") return; // Keep-alive blank lines are legal.
        const task = this.handleLine(trimmed).finally(() => this.pending.delete(task));
        this.pending.add(task);
      };

      const onData = (chunk: Buffer | string) => {
        const bytes = typeof chunk === "string" ? Buffer.from(chunk, "utf8") : chunk;
        let start = 0;
        for (;;) {
          const newline = bytes.indexOf(NEWLINE, start);
          const piece = bytes.subarray(start, newline === -1 ? bytes.length : newline);

          if (discarding) {
            if (newline !== -1) discarding = false;
          } else if (partialBytes + piece.length > this.maxFrameBytes) {
            partial = [];
            partialBytes = 0;
            discarding = newline === -1;
            oversized();
          } else if (newline === -1) {
            partial.push(piece);
            partialBytes += piece.length;
          } else {
            const frame = partial.length === 0 ? piece : Buffer.concat([...partial, piece]);
            partial = [];
            partialBytes = 0;
            emit(frame);
          }

          if (newline === -1) return;
          start = newline + 1;
        }
      };

      const finish = () => {
        if (finished) return;
        finished = true;
        this.stdin.off("data", onData);
        // A final frame without a trailing newline is still a frame.
        if (!discarding && partialBytes > 0) emit(Buffer.concat(partial));
        partial = [];
        logger.info("stdin closed; shutting down");
        void this.drain().then(resolve);
      };

      this.stopReading = () => {
        this.stdin.pause();
        finish();
      };

      this.stdin.on("data", onData);
      this.stdin.on("end", finish);
      this.stdin.on("close", finish);
      this.stdin.on("error", (error) => {
        logger.error("stdin error", { error: String(error) });
        finish();
      });
    });
  }

  /** Write one JSON-RPC response frame to stdout. */
  sendResponse(response: JsonRpcResponse): void {
    this.writeJsonRpcFrame(response);
  }

  /**
   * Emit a top-level error that belongs to no request.
   *
   * JSON-RPC requires `id: null` when the id could not be determined — which
   * is exactly the case for a frame that failed to parse.
   */
  sendError(error: JsonRpcError): void {
    this.writeJsonRpcFrame({ jsonrpc: "2.0", id: null, error });
  }

  /** Stop reading input. In-flight requests still finish and reply. */
  close(): void {
    this.stopReading?.();
  }

  private async handleLine(rawFrame: string): Promise<void> {
    let request: JsonRpcRequest;
    try {
      request = this.parseJsonRpcFrame(rawFrame);
    } catch (error) {
      this.sendError({
        code: JsonRpcErrorCode.PARSE_ERROR,
        message: error instanceof Error ? error.message : "Malformed JSON-RPC frame.",
      });
      return;
    }

    try {
      const response = await this.router.routeRequest(request);
      if (response !== null) this.sendResponse(response);
    } catch (error) {
      // The router is expected to convert its own failures into frames; if one
      // escapes, the request would otherwise hang the gateway forever.
      logger.error("router threw past its own handler", { error: String(error) });
      if (request.id !== undefined) {
        this.sendResponse({
          jsonrpc: "2.0",
          id: request.id,
          error: { code: JsonRpcErrorCode.INTERNAL_ERROR, message: "Internal server error." },
        });
      }
    }
  }

  /** Decode and structurally validate one line of input. */
  private parseJsonRpcFrame(rawFrame: string): JsonRpcRequest {
    let parsed: unknown;
    try {
      parsed = JSON.parse(rawFrame);
    } catch {
      throw new Error("Frame is not valid JSON.");
    }

    if (typeof parsed !== "object" || parsed === null || Array.isArray(parsed)) {
      // Batches are not part of the MCP stdio profile.
      throw new Error("Frame must be a single JSON object.");
    }

    const frame = parsed as Record<string, unknown>;
    if (frame["jsonrpc"] !== "2.0") {
      throw new Error('Frame must declare "jsonrpc": "2.0".');
    }
    if (typeof frame["method"] !== "string") {
      throw new Error('Frame must carry a string "method".');
    }

    const id = frame["id"];
    if (id !== undefined && id !== null && typeof id !== "string" && typeof id !== "number") {
      throw new Error('Frame "id" must be a string or a number.');
    }

    const params = frame["params"];
    const normalisedParams =
      typeof params === "object" && params !== null && !Array.isArray(params)
        ? (params as Record<string, unknown>)
        : undefined;

    const request: JsonRpcRequest = { jsonrpc: "2.0", method: frame["method"] };
    // `id: null` denotes a notification just as an absent id does.
    if (id !== undefined && id !== null) request.id = id;
    if (normalisedParams !== undefined) request.params = normalisedParams;
    return request;
  }

  /**
   * Append one frame to the serialised write queue.
   *
   * `JSON.stringify` escapes newlines inside strings, so a single frame can
   * never span two lines and break the delimiter contract.
   */
  private writeJsonRpcFrame(response: JsonRpcResponse): void {
    const line = `${JSON.stringify(response)}\n`;
    this.writeChain = this.writeChain
      .then(
        () =>
          new Promise<void>((resolve, reject) => {
            // Respect backpressure: a large read result can exceed the pipe
            // buffer, and ignoring `false` here silently drops frames.
            const flushed = this.stdout.write(line, (error) =>
              error ? reject(error) : undefined,
            );
            if (flushed) resolve();
            else this.stdout.once("drain", resolve);
          }),
      )
      .catch((error: unknown) => {
        logger.error("failed to write frame to stdout", { error: String(error) });
      });
  }

  /** Wait for in-flight requests and queued writes to finish. */
  private async drain(): Promise<void> {
    await Promise.allSettled([...this.pending]);
    await this.writeChain;
  }
}
