/**
 * Wire types for the JSON-RPC 2.0 / MCP surface of the Filesystem MCP Server.
 *
 * C4 L4 reference: `JsonRpcRequest`, `JsonRpcResponse`, `JsonRpcError`,
 * `ReadFileParams`, `WriteFileParams`, `ListDirParams`.
 *
 * The class diagram declared only the first two; the remaining four were
 * dangling type references (validation report #16) and are declared here.
 * `JsonRpcResponse` is modelled as a discriminated union of success and
 * failure rather than one object carrying both `result` and `error`, because
 * JSON-RPC 2.0 requires exactly one of them (validation report #20).
 */

/** JSON-RPC 2.0 identifier. Notifications carry no id. */
export type JsonRpcId = string | number;

export interface JsonRpcRequest {
  jsonrpc: "2.0";
  /** Absent for notifications, which must not be answered. */
  id?: JsonRpcId;
  method: string;
  params?: Record<string, unknown>;
}

export interface JsonRpcError {
  code: number;
  message: string;
  data?: unknown;
}

export interface JsonRpcSuccess {
  jsonrpc: "2.0";
  id: JsonRpcId;
  result: unknown;
}

export interface JsonRpcFailure {
  jsonrpc: "2.0";
  id: JsonRpcId | null;
  error: JsonRpcError;
}

/** Exactly one of `result` / `error` is present. */
export type JsonRpcResponse = JsonRpcSuccess | JsonRpcFailure;

/** Standard JSON-RPC 2.0 error codes, plus the server-defined range we use. */
export const JsonRpcErrorCode = {
  PARSE_ERROR: -32700,
  INVALID_REQUEST: -32600,
  METHOD_NOT_FOUND: -32601,
  INVALID_PARAMS: -32602,
  INTERNAL_ERROR: -32603,
  /** Server-defined: path escaped the sandbox root. */
  SANDBOX_VIOLATION: -32000,
  /** Server-defined: the tokenization middleware refused or was unreachable. */
  TOKENIZATION_FAILURE: -32001,
  /** Server-defined: the physical disk operation failed. */
  IO_FAILURE: -32002,
} as const;

export type JsonRpcErrorCode =
  (typeof JsonRpcErrorCode)[keyof typeof JsonRpcErrorCode];

/* -------------------------------------------------------------------------- */
/* Tool parameter shapes                                                       */
/* -------------------------------------------------------------------------- */

export interface ReadFileParams {
  /** Path relative to, or absolute within, the sandbox root. */
  path: string;
}

export interface WriteFileParams {
  path: string;
  /** Tokenized content as produced by the LLM; detokenized before it hits disk. */
  content: string;
  /** Overwrite an existing file. Defaults to true. */
  overwrite?: boolean;
}

export interface ListDirParams {
  path: string;
}

/* -------------------------------------------------------------------------- */
/* MCP tool-call result                                                        */
/* -------------------------------------------------------------------------- */

export interface McpTextContent {
  type: "text";
  text: string;
}

export interface McpToolResult {
  content: McpTextContent[];
  /** Tool-level failure: reported inside the result, not as a protocol error. */
  isError?: boolean;
}

/** JSON Schema fragment describing a tool's `arguments` object. */
export interface McpToolSchema {
  type: "object";
  properties: Record<string, unknown>;
  required?: string[];
  additionalProperties?: boolean;
}

export interface McpToolDescriptor {
  name: string;
  description: string;
  inputSchema: McpToolSchema;
}
