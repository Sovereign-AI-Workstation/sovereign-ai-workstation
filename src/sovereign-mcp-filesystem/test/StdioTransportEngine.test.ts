/**
 * Framing tests: one JSON object per line, nothing but frames on stdout.
 */

import assert from "node:assert/strict";
import { PassThrough, Writable } from "node:stream";
import { describe, it } from "node:test";

import { McpProtocolRouter } from "../src/McpProtocolRouter.js";
import { StdioTransportEngine } from "../src/StdioTransportEngine.js";
import { JsonRpcErrorCode } from "../src/types.js";

function collectingStdout(): { stream: Writable; lines: () => string[] } {
  let buffer = "";
  const stream = new Writable({
    write(chunk, _encoding, callback) {
      buffer += chunk.toString();
      callback();
    },
  });
  return { stream, lines: () => buffer.split("\n").filter((line) => line !== "") };
}

async function exchange(input: string[]): Promise<Array<Record<string, unknown>>> {
  const stdin = new PassThrough();
  const { stream, lines } = collectingStdout();
  const router = new McpProtocolRouter({
    context: {} as never,
    serverName: "sovereign-mcp-filesystem",
    serverVersion: "test",
  });
  const transport = new StdioTransportEngine({ router, stdin, stdout: stream });

  const done = transport.listen();
  for (const line of input) stdin.write(`${line}\n`);
  stdin.end();
  await done;

  return lines().map((line) => JSON.parse(line) as Record<string, unknown>);
}

describe("StdioTransportEngine", () => {
  it("answers one frame per request, in order", async () => {
    const frames = await exchange([
      JSON.stringify({ jsonrpc: "2.0", id: 1, method: "ping" }),
      JSON.stringify({ jsonrpc: "2.0", id: 2, method: "ping" }),
    ]);
    assert.deepEqual(
      frames.map((f) => f["id"]),
      [1, 2],
    );
  });

  it("emits no frame for a notification", async () => {
    const frames = await exchange([JSON.stringify({ jsonrpc: "2.0", method: "notifications/initialized" })]);
    assert.equal(frames.length, 0);
  });

  it("ignores blank keep-alive lines", async () => {
    const frames = await exchange(["", "   ", JSON.stringify({ jsonrpc: "2.0", id: 1, method: "ping" })]);
    assert.equal(frames.length, 1);
  });

  it("answers malformed JSON with a parse error and a null id", async () => {
    const frames = await exchange(["{ this is not json"]);
    assert.equal(frames.length, 1);
    assert.equal(frames[0]!["id"], null);
    assert.equal(
      (frames[0]!["error"] as { code: number }).code,
      JsonRpcErrorCode.PARSE_ERROR,
    );
  });

  it("rejects a frame missing the jsonrpc version", async () => {
    const frames = await exchange([JSON.stringify({ id: 1, method: "ping" })]);
    assert.equal((frames[0]!["error"] as { code: number }).code, JsonRpcErrorCode.PARSE_ERROR);
  });

  it("rejects a batch array — not part of the MCP stdio profile", async () => {
    const frames = await exchange([JSON.stringify([{ jsonrpc: "2.0", id: 1, method: "ping" }])]);
    assert.equal((frames[0]!["error"] as { code: number }).code, JsonRpcErrorCode.PARSE_ERROR);
  });

  it("never writes an embedded newline inside a frame", async () => {
    const frames = await exchange([
      JSON.stringify({ jsonrpc: "2.0", id: 1, method: "tools/call", params: { name: "nope\nnope" } }),
    ]);
    // One line out means the multi-line tool name did not break the delimiter.
    assert.equal(frames.length, 1);
  });

  it("cuts off a frame that exceeds the limit before its newline arrives", async () => {
    const stdin = new PassThrough();
    const { stream, lines } = collectingStdout();
    const router = new McpProtocolRouter({
      context: {} as never,
      serverName: "sovereign-mcp-filesystem",
      serverVersion: "test",
    });
    const transport = new StdioTransportEngine({ router, stdin, stdout: stream, maxFrameBytes: 64 });

    const done = transport.listen();
    // 200 bytes with no newline, in several chunks, then a valid frame.
    for (let i = 0; i < 5; i++) stdin.write("x".repeat(40));
    stdin.write("\n");
    stdin.write(`${JSON.stringify({ jsonrpc: "2.0", id: 7, method: "ping" })}\n`);
    stdin.end();
    await done;

    const frames = lines().map((line) => JSON.parse(line) as Record<string, unknown>);
    assert.equal(frames.length, 2, "one error for the oversized frame, one ping reply");
    assert.equal((frames[0]!["error"] as { code: number }).code, JsonRpcErrorCode.INVALID_REQUEST);
    assert.equal(frames[1]!["id"], 7);
  });

  it("answers a final frame that has no trailing newline", async () => {
    const stdin = new PassThrough();
    const { stream, lines } = collectingStdout();
    const router = new McpProtocolRouter({
      context: {} as never,
      serverName: "sovereign-mcp-filesystem",
      serverVersion: "test",
    });
    const transport = new StdioTransportEngine({ router, stdin, stdout: stream });
    const done = transport.listen();
    stdin.end(JSON.stringify({ jsonrpc: "2.0", id: 9, method: "ping" }));
    await done;
    assert.equal(lines().length, 1);
  });

  it("reassembles a frame split across chunks, including inside a multi-byte rune", async () => {
    const stdin = new PassThrough();
    const { stream, lines } = collectingStdout();
    const router = new McpProtocolRouter({
      context: {} as never,
      serverName: "sovereign-mcp-filesystem",
      serverVersion: "test",
    });
    const transport = new StdioTransportEngine({ router, stdin, stdout: stream });
    const done = transport.listen();
    const frame = Buffer.from(
      `${JSON.stringify({ jsonrpc: "2.0", id: "ø-1", method: "ping" })}\n`,
      "utf8",
    );
    for (const byte of frame) stdin.write(Buffer.from([byte]));
    stdin.end();
    await done;
    const frames = lines().map((line) => JSON.parse(line) as Record<string, unknown>);
    assert.equal(frames[0]!["id"], "ø-1");
  });
});
