#!/usr/bin/env node
/**
 * Composition root for the Sovereign Filesystem MCP Server.
 *
 * Wires the five components of the C4 L3 container diagram together and hands
 * control to the STDIO transport:
 *
 *   StdioTransportEngine -> McpProtocolRouter -> { PathValidator,
 *                                                 FileIOEngine,
 *                                                 TokenizationInterceptClient }
 *
 * Construction order matters. The sandbox root is resolved and the hasher
 * endpoint is validated *before* stdin is read, so a misconfigured container
 * dies at startup rather than serving the first tool call from the wrong
 * directory or with tokenization silently absent.
 */

import { randomUUID } from "node:crypto";

import { loadConfig } from "./config.js";
import { FileIOEngine } from "./FileIOEngine.js";
import { logger } from "./logger.js";
import { McpProtocolRouter } from "./McpProtocolRouter.js";
import { PathValidator } from "./PathValidator.js";
import { StdioTransportEngine } from "./StdioTransportEngine.js";
import {
  PassthroughTokenizer,
  TokenizationInterceptClient,
  type Tokenizer,
} from "./TokenizationInterceptClient.js";
import { ListDirectoryHandler } from "./tools/ListDirectoryHandler.js";
import { ReadFileHandler } from "./tools/ReadFileHandler.js";
import { WriteFileHandler } from "./tools/WriteFileHandler.js";

async function main(): Promise<void> {
  const config = loadConfig();
  const sessionId = randomUUID();

  const pathValidator = await PathValidator.create(config.secureMountPath, config.allowSymlinks);
  const io = new FileIOEngine(config.maxFileBytes, pathValidator.root);

  let tokenizer: Tokenizer;
  if (config.tokenizationMode === "disabled") {
    logger.warn(
      "TOKENIZATION_MODE=disabled — raw file contents will be returned to the model unscrubbed. " +
        "Never run a production workstation like this.",
    );
    tokenizer = new PassthroughTokenizer();
  } else {
    tokenizer = new TokenizationInterceptClient({
      hasherEndpoint: config.hasherEndpoint,
      requestTimeoutMs: config.requestTimeoutMs,
      sessionId,
    });
  }

  const router = new McpProtocolRouter({
    context: { pathValidator, tokenizer, io },
    serverName: config.serverName,
    serverVersion: config.serverVersion,
  });

  router.registerTool(new ReadFileHandler());
  router.registerTool(new WriteFileHandler());
  router.registerTool(new ListDirectoryHandler());

  const transport = new StdioTransportEngine({ router });

  // The gateway destroys the container with `--rm` once it closes the pipe;
  // handling the signals lets in-flight writes finish first so a detokenized
  // file is never left half-written.
  for (const signal of ["SIGINT", "SIGTERM"] as const) {
    process.on(signal, () => {
      logger.info("received shutdown signal", { signal });
      transport.close();
    });
  }

  logger.info("sovereign-mcp-filesystem ready", {
    sandboxRoot: pathValidator.root,
    hasherEndpoint: config.tokenizationMode === "disabled" ? null : config.hasherEndpoint,
    tokenizationMode: config.tokenizationMode,
    maxFileBytes: config.maxFileBytes,
    allowSymlinks: config.allowSymlinks,
    sessionId,
  });

  await transport.listen();
  logger.info("transport closed; exiting");
}

// A failure here means the process never became safe to use, so exit non-zero
// and let the gateway surface the spawn failure rather than hanging on a pipe
// that will never answer.
main().catch((error: unknown) => {
  logger.error("fatal startup error", {
    error: error instanceof Error ? error.message : String(error),
  });
  process.exitCode = 1;
});
