/**
 * write_file — the reverted-write path.
 *
 * Implements the write half of the pipeline, which the L3 component diagram
 * omits entirely (validation report #12): validate path → detokenize →
 * write disk.
 *
 * `detokenize()` runs before `writeBlock()` so the plaintext exists only in
 * memory between those two statements. If detokenization fails, the write is
 * abandoned — a file full of live token placeholders where secrets used to be
 * is worse than no write at all.
 */

import { textResult, type ToolContext, type ToolHandler } from "./ToolHandler.js";
import { parseWriteFileParams } from "./params.js";
import type { McpToolResult, McpToolSchema } from "../types.js";

export class WriteFileHandler implements ToolHandler {
  readonly name = "write_file";

  readonly description =
    "Write UTF-8 text to a file in the sandboxed workspace, creating it if needed. " +
    "Any format-preserving tokens in the content are restored to their real values by " +
    "the local middleware immediately before the bytes reach disk. The write is atomic.";

  readonly inputSchema: McpToolSchema = {
    type: "object",
    properties: {
      path: {
        type: "string",
        description: "File path relative to the workspace root. Parent directory must exist.",
      },
      content: {
        type: "string",
        description: "Full file content. Tokens from read_file may be included verbatim.",
      },
      overwrite: {
        type: "boolean",
        description: "Replace the file if it already exists. Defaults to true.",
        default: true,
      },
    },
    required: ["path", "content"],
    additionalProperties: false,
  };

  async execute(params: Record<string, unknown>, context: ToolContext): Promise<McpToolResult> {
    const { path, content, overwrite = true } = parseWriteFileParams(params);

    // mustExist: false — the target may legitimately be a new file. The
    // validator still resolves the parent directory's symlinks.
    const absolutePath = await context.pathValidator.validateAndResolve(path, { mustExist: false });
    const plaintext = await context.tokenizer.detokenize(content);
    await context.io.writeBlock(absolutePath, plaintext, overwrite);

    return textResult(
      `Wrote ${Buffer.byteLength(plaintext, "utf8")} bytes to ${path} (tokens restored).`,
    );
  }
}
