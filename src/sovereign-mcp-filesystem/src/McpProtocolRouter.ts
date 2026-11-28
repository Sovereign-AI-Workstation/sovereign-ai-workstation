/**
 * McpProtocolRouter — the central coordinator.
 *
 * C4 L3 component: "MCP Protocol & Tool Router".
 * C4 L4 class:     `McpProtocolRouter`.
 *
 * Decodes MCP methods, dispatches tool calls to registered `ToolHandler`s, and
 * turns every outcome into a well-formed JSON-RPC frame.
 *
 * Two deliberate departures from the L4 class diagram, both taken from the
 * validation report:
 *
 *  - Tools are registered handler objects rather than private `handleReadFile`
 *    /`handleWriteFile`/`handleListDirectory` methods, so the `registeredTools`
 *    registry is actually populated (#17).
 *  - Collaborators arrive through the constructor and are held as plain
 *    references, not compositions, so the disk and the tokenizer can be
 *    substituted in tests (#18).
 *
 * The router never writes to the transport itself; `routeRequest` returns a
 * frame and the transport sends it. That keeps the transport -> router
 * dependency one-way instead of adding the back-reference the diagram was
 * missing (#19).
 */

import { ServerError } from "./errors.js";
import { logger } from "./logger.js";
import type { ToolContext, ToolHandler } from "./tools/ToolHandler.js";
import {
  JsonRpcErrorCode,
  type JsonRpcId,
  type JsonRpcRequest,
  type JsonRpcResponse,
  type McpToolDescriptor,
} from "./types.js";

/** MCP revisions this server speaks, newest first. */
const SUPPORTED_PROTOCOL_VERSIONS = ["2025-06-18", "2025-03-26", "2024-11-05"] as const;

export interface RouterOptions {
  context: ToolContext;
  serverName: string;
  serverVersion: string;
}

export class McpProtocolRouter {
  private readonly registeredTools = new Map<string, ToolHandler>();
  private readonly context: ToolContext;
  private readonly serverName: string;
  private readonly serverVersion: string;
  private initialized = false;

  constructor(options: RouterOptions) {
    this.context = options.context;
    this.serverName = options.serverName;
    this.serverVersion = options.serverVersion;
  }

  registerTool(handler: ToolHandler): void {
    if (this.registeredTools.has(handler.name)) {
      throw new Error(`Tool "${handler.name}" is already registered.`);
    }
    this.registeredTools.set(handler.name, handler);
  }

  /**
   * Route one decoded request.
   *
   * Returns `null` for notifications — JSON-RPC forbids answering a message
   * that carries no id, and a stray frame desynchronises the gateway.
   */
  async routeRequest(request: JsonRpcRequest): Promise<JsonRpcResponse | null> {
    const id = request.id;
    const params = request.params ?? {};

    try {
      switch (request.method) {
        case "initialize":
          return this.success(id, this.handleInitialize(params));

        case "notifications/initialized":
        case "initialized":
          this.initialized = true;
          logger.info("client completed initialization handshake");
          return null;

        case "notifications/cancelled":
          // Nothing to cancel: tool calls are short and run to completion.
          return null;

        case "ping":
          return this.success(id, {});

        case "tools/list":
          return this.success(id, { tools: this.describeTools() });

        case "tools/call":
          return this.success(id, await this.handleToolCall(params));

        // Declared as unsupported capabilities in `initialize`, but some
        // clients probe anyway; an empty list is friendlier than -32601.
        case "resources/list":
          return this.success(id, { resources: [] });
        case "prompts/list":
          return this.success(id, { prompts: [] });

        default:
          if (isNotification(request)) return null;
          return this.failure(
            id,
            JsonRpcErrorCode.METHOD_NOT_FOUND,
            `Unknown method: ${request.method}`,
          );
      }
    } catch (error) {
      if (isNotification(request)) {
        logger.warn("notification handler failed", {
          method: request.method,
          error: String(error),
        });
        return null;
      }
      return this.fromError(id, error);
    }
  }

  private handleInitialize(params: Record<string, unknown>): unknown {
    const requested =
      typeof params["protocolVersion"] === "string" ? params["protocolVersion"] : undefined;
    // Echo the client's revision when we speak it; otherwise offer our newest
    // and let the client decide whether it can proceed.
    const negotiated =
      requested !== undefined &&
      (SUPPORTED_PROTOCOL_VERSIONS as readonly string[]).includes(requested)
        ? requested
        : SUPPORTED_PROTOCOL_VERSIONS[0];

    logger.info("initialize", { requested, negotiated });

    return {
      protocolVersion: negotiated,
      capabilities: {
        tools: { listChanged: false },
      },
      serverInfo: {
        name: this.serverName,
        version: this.serverVersion,
      },
      instructions:
        "Filesystem access is confined to a single sandboxed workspace. File contents " +
        "returned by read_file are tokenized: secrets and personal data appear as " +
        "format-preserving placeholders. Pass those placeholders back unchanged in " +
        "write_file and the real values are restored on disk. Do not attempt to guess " +
        "or reconstruct the value behind a token.",
    };
  }

  private describeTools(): McpToolDescriptor[] {
    return [...this.registeredTools.values()].map((tool) => ({
      name: tool.name,
      description: tool.description,
      inputSchema: tool.inputSchema,
    }));
  }

  /**
   * Execute a tool.
   *
   * Per the MCP spec a tool that fails for a domain reason (missing file,
   * blocked path) reports `isError: true` inside a *successful* result, so the
   * model can read the message and adapt. Protocol-level faults — malformed
   * frames, unknown methods — remain JSON-RPC errors.
   */
  private async handleToolCall(params: Record<string, unknown>): Promise<unknown> {
    const name = params["name"];
    if (typeof name !== "string") {
      throw new ServerError(
        JsonRpcErrorCode.INVALID_PARAMS,
        'tools/call requires a string "name".',
      );
    }

    const handler = this.registeredTools.get(name);
    if (handler === undefined) {
      throw new ServerError(JsonRpcErrorCode.METHOD_NOT_FOUND, `Unknown tool: ${name}`);
    }

    const args = params["arguments"];
    const toolArgs: Record<string, unknown> =
      typeof args === "object" && args !== null && !Array.isArray(args)
        ? (args as Record<string, unknown>)
        : {};

    if (!this.initialized) {
      // Not fatal — some gateways skip the notification — but worth flagging,
      // since it usually means a client is not following the MCP lifecycle.
      logger.warn("tools/call received before initialized notification", { tool: name });
    }

    const started = Date.now();
    try {
      const result = await handler.execute(toolArgs, this.context);
      logger.info("tool executed", { tool: name, durationMs: Date.now() - started });
      return result;
    } catch (error) {
      const message = error instanceof Error ? error.message : String(error);
      logger.warn("tool failed", { tool: name, durationMs: Date.now() - started, error: message });
      return {
        content: [{ type: "text", text: `${name} failed: ${message}` }],
        isError: true,
      };
    }
  }

  private success(id: JsonRpcId | undefined, result: unknown): JsonRpcResponse | null {
    if (id === undefined) return null;
    return { jsonrpc: "2.0", id, result };
  }

  private failure(
    id: JsonRpcId | undefined,
    code: number,
    message: string,
    data?: unknown,
  ): JsonRpcResponse | null {
    if (id === undefined) return null;
    return data === undefined
      ? { jsonrpc: "2.0", id, error: { code, message } }
      : { jsonrpc: "2.0", id, error: { code, message, data } };
  }

  private fromError(id: JsonRpcId | undefined, error: unknown): JsonRpcResponse | null {
    if (error instanceof ServerError) {
      return this.failure(id, error.code, error.message, error.data);
    }
    logger.error("unhandled router error", { error: String(error) });
    return this.failure(id, JsonRpcErrorCode.INTERNAL_ERROR, "Internal server error.");
  }
}

function isNotification(request: JsonRpcRequest): boolean {
  return request.id === undefined;
}
