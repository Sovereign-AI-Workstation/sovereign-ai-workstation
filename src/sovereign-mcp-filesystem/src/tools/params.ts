/**
 * Argument parsing for tool calls.
 *
 * MCP transmits `arguments` as an untyped JSON object, so each handler narrows
 * it here before use. Every rejection is an `InvalidParamsError`, which the
 * router maps to JSON-RPC -32602.
 */

import { InvalidParamsError } from "../errors.js";
import type { ListDirParams, ReadFileParams, WriteFileParams } from "../types.js";

function requireString(params: Record<string, unknown>, key: string): string {
  const value = params[key];
  if (typeof value !== "string") {
    throw new InvalidParamsError(`Parameter "${key}" is required and must be a string.`);
  }
  return value;
}

function optionalBoolean(
  params: Record<string, unknown>,
  key: string,
  fallback: boolean,
): boolean {
  const value = params[key];
  if (value === undefined || value === null) return fallback;
  if (typeof value !== "boolean") {
    throw new InvalidParamsError(`Parameter "${key}" must be a boolean when present.`);
  }
  return value;
}

export function parseReadFileParams(params: Record<string, unknown>): ReadFileParams {
  return { path: requireString(params, "path") };
}

export function parseWriteFileParams(params: Record<string, unknown>): WriteFileParams {
  return {
    path: requireString(params, "path"),
    content: requireString(params, "content"),
    overwrite: optionalBoolean(params, "overwrite", true),
  };
}

export function parseListDirParams(params: Record<string, unknown>): ListDirParams {
  // Default to the sandbox root so `list_directory` with no argument is useful
  // as the client's first orientation call.
  const value = params["path"];
  if (value === undefined || value === null || value === "") return { path: "." };
  return { path: requireString(params, "path") };
}
