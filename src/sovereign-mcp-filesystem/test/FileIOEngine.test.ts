/**
 * The disk engine against a real temporary directory.
 */

import assert from "node:assert/strict";
import { chmod, mkdtemp, readFile, rm, stat, writeFile } from "node:fs/promises";
import { tmpdir } from "node:os";
import path from "node:path";
import { after, before, describe, it } from "node:test";

import { IoError } from "../src/errors.js";
import { FileIOEngine } from "../src/FileIOEngine.js";

describe("FileIOEngine", () => {
  let root: string;
  let io: FileIOEngine;

  before(async () => {
    root = await mkdtemp(path.join(tmpdir(), "sovereign-io-"));
    io = new FileIOEngine(1024 * 1024, root);
  });

  after(async () => {
    await rm(root, { recursive: true, force: true });
  });

  it("round-trips UTF-8 text", async () => {
    const file = path.join(root, "notes.md");
    await io.writeBlock(file, "Søren Ødegård — naïve café\n", true);
    assert.equal(await io.readBlock(file), "Søren Ødegård — naïve café\n");
  });

  it("refuses text that is not valid UTF-8 instead of corrupting it on write-back", async () => {
    const file = path.join(root, "latin1.txt");
    // "Søren" in ISO-8859-1: 0xF8 is not valid UTF-8 on its own.
    await writeFile(file, Buffer.from([0x53, 0xf8, 0x72, 0x65, 0x6e, 0x0a]));
    await assert.rejects(io.readBlock(file), (error: Error) => {
      assert.ok(error instanceof IoError);
      assert.match(error.message, /not valid UTF-8/);
      return true;
    });
  });

  it("keeps the mode of the file it replaces", async (t) => {
    if (process.platform === "win32") return t.skip("POSIX modes only");
    const file = path.join(root, "run.sh");
    await writeFile(file, "#!/bin/sh\necho old\n");
    await chmod(file, 0o755);
    await io.writeBlock(file, "#!/bin/sh\necho new\n", true);
    assert.equal((await stat(file)).mode & 0o777, 0o755);
    assert.equal(await readFile(file, "utf8"), "#!/bin/sh\necho new\n");
  });

  it("creates new files 0600", async (t) => {
    if (process.platform === "win32") return t.skip("POSIX modes only");
    const file = path.join(root, "fresh.env");
    await io.writeBlock(file, "A=1\n", true);
    assert.equal((await stat(file)).mode & 0o777, 0o600);
  });

  it("survives concurrent writes to the same file", async () => {
    const file = path.join(root, "busy.txt");
    await Promise.all(
      Array.from({ length: 20 }, (_, i) => io.writeBlock(file, `version ${i}\n`, true)),
    );
    assert.match(await readFile(file, "utf8"), /^version \d+\n$/);
  });

  it("refuses to overwrite when told not to", async () => {
    const file = path.join(root, "keep.txt");
    await writeFile(file, "original\n");
    await assert.rejects(io.writeBlock(file, "replacement\n", false), IoError);
    assert.equal(await readFile(file, "utf8"), "original\n");
  });

  it("reports paths relative to the sandbox, not the host layout", async () => {
    await assert.rejects(io.readBlock(path.join(root, "missing", "file.txt")), (error: Error) => {
      assert.ok(!error.message.includes(root), `host path leaked: ${error.message}`);
      assert.match(error.message, /missing\/file\.txt/);
      return true;
    });
  });
});
