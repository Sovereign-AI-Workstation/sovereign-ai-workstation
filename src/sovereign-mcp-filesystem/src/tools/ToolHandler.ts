/**
 * ToolHandler — the contract every MCP tool implements.
 *
 * C4 L4 interface: `ToolHandler`.
 *
 * The class diagram declared this interface but no class realised it, leaving
 * the router's registry permanently empty (validation report #17). Here each
 * tool is a class that implements `ToolHandler` and registers itself, so the
 * registry is the single source of truth for both `tools/list` and
 * `tools/call`.
 *
 * Handlers receive their collaborators through `ToolContext` rather than
 * constructing them, which is what makes the disk and the tokenizer mockable
 * in tests (validation report #18).
 */

import type { FileIO } from "../FileIOEngine.js";
import type { PathValidator } from "../PathValidator.js";
import type { Tokenizer } from "../TokenizationInterceptClient.js";
import type { McpToolResult, McpToolSchema } from "../types.js";

export interface ToolContext {
  pathValidator: PathValidator;
  tokenizer: Tokenizer;
  io: FileIO;
}

export interface ToolHandler {
  readonly name: string;
  readonly description: string;
  readonly inputSchema: McpToolSchema;
  execute(params: Record<string, unknown>, context: ToolContext): Promise<McpToolResult>;
}

/** Build the `content` block MCP expects from a tool call. */
export function textResult(text: string): McpToolResult {
  return { content: [{ type: "text", text }] };
}
