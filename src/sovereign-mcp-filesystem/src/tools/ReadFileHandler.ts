/**
 * read_file — the ingestion path.
 *
 * Implements steps 3–10 of the L3 component diagram:
 * validate path → read disk → tokenize → return.
 *
 * The ordering is the security property: `tokenize()` sits between the disk
 * read and the return statement, and there is no branch around it. Raw content
 * exists only in this function's local scope.
 */

import { textResult, type ToolContext, type ToolHandler } from "./ToolHandler.js";
import { parseReadFileParams } from "./params.js";
import type { McpToolResult, McpToolSchema } from "../types.js";

export class ReadFileHandler implements ToolHandler {
  readonly name = "read_file";

  readonly description =
    "Read a UTF-8 text file from the sandboxed workspace. Personally identifiable " +
    "information and secrets are replaced with format-preserving tokens by the local " +
    "tokenization middleware before the content is returned. Write the tokens back " +
    "verbatim in write_file and they will be restored to their real values on disk.";

  readonly inputSchema: McpToolSchema = {
    type: "object",
    properties: {
      path: {
        type: "string",
        description: "File path relative to the workspace root, e.g. \"src/config.env\".",
      },
    },
    required: ["path"],
    additionalProperties: false,
  };

  async execute(params: Record<string, unknown>, context: ToolContext): Promise<McpToolResult> {
    const { path } = parseReadFileParams(params);

    const absolutePath = await context.pathValidator.validateAndResolve(path, { mustExist: true });
    const rawContent = await context.io.readBlock(absolutePath);
    const tokenized = await context.tokenizer.tokenize(rawContent);

    return textResult(tokenized);
  }
}
