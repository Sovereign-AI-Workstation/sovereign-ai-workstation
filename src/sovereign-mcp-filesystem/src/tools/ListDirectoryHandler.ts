/**
 * list_directory — enumeration.
 *
 * This server does not tokenize file names: they are metadata the LLM needs to
 * navigate at all. On the cloud path the gateway tokenizes every tool result
 * before it leaves the host, so a name the analyzer recognises (an email
 * address, an internal hostname) reaches the model as a surrogate and is
 * reverted in the tool arguments the model sends back. Names the analyzer does
 * not recognise — a client or project name without Presidio — are visible to
 * the cloud model. Keep secrets in file contents rather than in paths.
 */

import { textResult, type ToolContext, type ToolHandler } from "./ToolHandler.js";
import { parseListDirParams } from "./params.js";
import type { McpToolResult, McpToolSchema } from "../types.js";

export class ListDirectoryHandler implements ToolHandler {
  readonly name = "list_directory";

  readonly description =
    "List the immediate contents of a directory in the sandboxed workspace. " +
    "Returns one entry per line as [FILE]/[DIR]/[LINK] with the file size in bytes. " +
    "File names may appear as placeholders; pass them back unchanged.";

  readonly inputSchema: McpToolSchema = {
    type: "object",
    properties: {
      path: {
        type: "string",
        description: "Directory path relative to the workspace root. Defaults to the root.",
        default: ".",
      },
    },
    required: [],
    additionalProperties: false,
  };

  async execute(params: Record<string, unknown>, context: ToolContext): Promise<McpToolResult> {
    const { path } = parseListDirParams(params);

    const absolutePath = await context.pathValidator.validateAndResolve(path, { mustExist: true });
    const entries = await context.io.listDirEntries(absolutePath);

    if (entries.length === 0) {
      return textResult(`${path} is empty.`);
    }

    const lines = entries.map((entry) => {
      const marker =
        entry.type === "directory"
          ? "[DIR] "
          : entry.type === "symlink"
            ? "[LINK]"
            : entry.type === "file"
              ? "[FILE]"
              : "[----]";
      const size = entry.sizeBytes === undefined ? "" : ` (${entry.sizeBytes} bytes)`;
      return `${marker} ${entry.name}${size}`;
    });

    return textResult(lines.join("\n"));
  }
}
