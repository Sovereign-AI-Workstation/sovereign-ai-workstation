/**
 * Router and interception-loop tests.
 *
 * The disk and the tokenizer are substituted with in-memory doubles, which is
 * the payoff for injecting collaborators instead of composing them.
 */

import assert from "node:assert/strict";
import { describe, it } from "node:test";

import type { DirEntry, FileIO } from "../src/FileIOEngine.js";
import { McpProtocolRouter } from "../src/McpProtocolRouter.js";
import { PathValidator } from "../src/PathValidator.js";
import type { Tokenizer } from "../src/TokenizationInterceptClient.js";
import { ListDirectoryHandler } from "../src/tools/ListDirectoryHandler.js";
import { ReadFileHandler } from "../src/tools/ReadFileHandler.js";
import { WriteFileHandler } from "../src/tools/WriteFileHandler.js";
import { JsonRpcErrorCode, type JsonRpcResponse } from "../src/types.js";

class MemoryFileIO implements FileIO {
  readonly files = new Map<string, string>();
  readonly writes: Array<{ path: string; data: string }> = [];

  async readBlock(absolutePath: string): Promise<string> {
    const content = this.files.get(absolutePath);
    if (content === undefined) throw new Error(`no such file: ${absolutePath}`);
    return content;
  }

  async writeBlock(absolutePath: string, data: string): Promise<void> {
    this.writes.push({ path: absolutePath, data });
    this.files.set(absolutePath, data);
  }

  async listDirEntries(): Promise<DirEntry[]> {
    return [
      { name: "README.md", type: "file", sizeBytes: 12 },
      { name: "src", type: "directory" },
    ];
  }
}

/** Stands in for llm-hasher: swaps one known secret for one known token. */
class FakeTokenizer implements Tokenizer {
  readonly tokenizeCalls: string[] = [];
  readonly detokenizeCalls: string[] = [];

  async tokenize(raw: string): Promise<string> {
    this.tokenizeCalls.push(raw);
    return raw.replaceAll("sk-live-abc123", "TOKEN_KEY_4f8a2b");
  }

  async detokenize(tokenized: string): Promise<string> {
    this.detokenizeCalls.push(tokenized);
    return tokenized.replaceAll("TOKEN_KEY_4f8a2b", "sk-live-abc123");
  }
}

class ExplodingTokenizer implements Tokenizer {
  async tokenize(): Promise<string> {
    throw new Error("Tokenization middleware unreachable");
  }

  async detokenize(): Promise<string> {
    throw new Error("Tokenization middleware unreachable");
  }
}

/** Accepts anything under a virtual root; path safety is covered elsewhere. */
function stubValidator(root: string): PathValidator {
  return {
    root,
    async validateAndResolve(target: string) {
      return target.startsWith("/") ? target : `${root}/${target}`;
    },
  } as unknown as PathValidator;
}

function buildRouter(overrides: { io?: FileIO; tokenizer?: Tokenizer } = {}) {
  const io = overrides.io ?? new MemoryFileIO();
  const tokenizer = overrides.tokenizer ?? new FakeTokenizer();
  const router = new McpProtocolRouter({
    context: { pathValidator: stubValidator("/srv/projects"), tokenizer, io },
    serverName: "sovereign-mcp-filesystem",
    serverVersion: "test",
  });
  router.registerTool(new ReadFileHandler());
  router.registerTool(new WriteFileHandler());
  router.registerTool(new ListDirectoryHandler());
  return { router, io, tokenizer };
}

function resultOf(response: JsonRpcResponse | null): Record<string, unknown> {
  assert.ok(response, "expected a response frame");
  assert.ok("result" in response, `expected success, got ${JSON.stringify(response)}`);
  return response.result as Record<string, unknown>;
}

function firstText(response: JsonRpcResponse | null): string {
  const result = resultOf(response);
  const content = result["content"] as Array<{ text: string }>;
  return content[0]!.text;
}

describe("McpProtocolRouter", () => {
  it("negotiates a protocol version the client asked for", async () => {
    const { router } = buildRouter();
    const result = resultOf(
      await router.routeRequest({
        jsonrpc: "2.0",
        id: 1,
        method: "initialize",
        params: { protocolVersion: "2024-11-05" },
      }),
    );
    assert.equal(result["protocolVersion"], "2024-11-05");
    assert.deepEqual(result["serverInfo"], {
      name: "sovereign-mcp-filesystem",
      version: "test",
    });
  });

  it("falls back to its newest revision for an unknown version", async () => {
    const { router } = buildRouter();
    const result = resultOf(
      await router.routeRequest({
        jsonrpc: "2.0",
        id: 1,
        method: "initialize",
        params: { protocolVersion: "1999-01-01" },
      }),
    );
    assert.equal(result["protocolVersion"], "2025-06-18");
  });

  it("lists exactly the three tools from the container diagram", async () => {
    const { router } = buildRouter();
    const result = resultOf(await router.routeRequest({ jsonrpc: "2.0", id: 2, method: "tools/list" }));
    const names = (result["tools"] as Array<{ name: string }>).map((t) => t.name);
    assert.deepEqual(names, ["read_file", "write_file", "list_directory"]);
  });

  it("returns no frame for a notification", async () => {
    const { router } = buildRouter();
    assert.equal(await router.routeRequest({ jsonrpc: "2.0", method: "notifications/initialized" }), null);
  });

  it("reports unknown methods as -32601", async () => {
    const { router } = buildRouter();
    const response = await router.routeRequest({ jsonrpc: "2.0", id: 3, method: "does/not/exist" });
    assert.ok(response && "error" in response);
    assert.equal(response.error.code, JsonRpcErrorCode.METHOD_NOT_FOUND);
  });

  it("tokenizes file content on the way out", async () => {
    const io = new MemoryFileIO();
    io.files.set("/srv/projects/config.env", "AWS_SECRET=sk-live-abc123\n");
    const { router, tokenizer } = buildRouter({ io });

    const text = firstText(
      await router.routeRequest({
        jsonrpc: "2.0",
        id: 4,
        method: "tools/call",
        params: { name: "read_file", arguments: { path: "config.env" } },
      }),
    );

    assert.equal(text, "AWS_SECRET=TOKEN_KEY_4f8a2b\n");
    assert.equal((tokenizer as FakeTokenizer).tokenizeCalls.length, 1);
    assert.ok(!text.includes("sk-live-abc123"), "raw secret must never reach the response frame");
  });

  it("detokenizes content on the way to disk", async () => {
    const io = new MemoryFileIO();
    const { router } = buildRouter({ io });

    await router.routeRequest({
      jsonrpc: "2.0",
      id: 5,
      method: "tools/call",
      params: {
        name: "write_file",
        arguments: { path: "config.env", content: "AWS_SECRET=TOKEN_KEY_4f8a2b\n" },
      },
    });

    assert.equal(io.writes.length, 1);
    assert.equal(io.writes[0]!.data, "AWS_SECRET=sk-live-abc123\n");
  });

  it("fails closed: a dead tokenizer yields no content and no write", async () => {
    const io = new MemoryFileIO();
    io.files.set("/srv/projects/config.env", "AWS_SECRET=sk-live-abc123\n");
    const { router } = buildRouter({ io, tokenizer: new ExplodingTokenizer() });

    const read = resultOf(
      await router.routeRequest({
        jsonrpc: "2.0",
        id: 6,
        method: "tools/call",
        params: { name: "read_file", arguments: { path: "config.env" } },
      }),
    );
    assert.equal(read["isError"], true);
    assert.ok(!JSON.stringify(read).includes("sk-live-abc123"));

    const write = resultOf(
      await router.routeRequest({
        jsonrpc: "2.0",
        id: 7,
        method: "tools/call",
        params: { name: "write_file", arguments: { path: "out.env", content: "x" } },
      }),
    );
    assert.equal(write["isError"], true);
    assert.equal(io.writes.length, 0, "nothing may reach disk without detokenization");
  });

  it("reports a domain failure as isError rather than a protocol error", async () => {
    const { router } = buildRouter();
    const result = resultOf(
      await router.routeRequest({
        jsonrpc: "2.0",
        id: 8,
        method: "tools/call",
        params: { name: "read_file", arguments: { path: "absent.txt" } },
      }),
    );
    assert.equal(result["isError"], true);
  });

  it("rejects tool arguments that fail the schema", async () => {
    const { router } = buildRouter();
    const result = resultOf(
      await router.routeRequest({
        jsonrpc: "2.0",
        id: 9,
        method: "tools/call",
        params: { name: "write_file", arguments: { path: "a.txt" } },
      }),
    );
    assert.equal(result["isError"], true);
    assert.match(String((result["content"] as Array<{ text: string }>)[0]!.text), /content/);
  });

  it("rejects an unknown tool name", async () => {
    const { router } = buildRouter();
    const response = await router.routeRequest({
      jsonrpc: "2.0",
      id: 10,
      method: "tools/call",
      params: { name: "delete_everything", arguments: {} },
    });
    assert.ok(response && "error" in response);
    assert.equal(response.error.code, JsonRpcErrorCode.METHOD_NOT_FOUND);
  });
});
