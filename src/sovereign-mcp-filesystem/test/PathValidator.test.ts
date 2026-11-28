/**
 * The sandbox guard is the one component whose failure is unrecoverable, so it
 * is tested against a real temporary directory rather than a mock filesystem.
 */

import assert from "node:assert/strict";
import { mkdtemp, mkdir, rm, symlink, writeFile } from "node:fs/promises";
import { tmpdir } from "node:os";
import path from "node:path";
import { after, before, describe, it, type TestContext } from "node:test";

import { SandboxViolationError } from "../src/errors.js";
import { PathValidator } from "../src/PathValidator.js";

describe("PathValidator", () => {
  let root: string;
  let outside: string;
  let validator: PathValidator;
  /**
   * Unprivileged Windows sessions cannot create symlinks. The deployment
   * target is Alpine Linux, so the symlink cases skip rather than fail when
   * the development host refuses to make one.
   */
  let symlinksSupported = true;

  function requireSymlinks(t: TestContext): boolean {
    if (symlinksSupported) return true;
    t.skip("host does not permit symlink creation");
    return false;
  }

  before(async () => {
    const base = await mkdtemp(path.join(tmpdir(), "sovereign-mcp-"));
    root = path.join(base, "projects");
    outside = path.join(base, "secrets");
    await mkdir(path.join(root, "src"), { recursive: true });
    await mkdir(outside, { recursive: true });
    await writeFile(path.join(root, "src", "app.ts"), "export const a = 1;\n");
    await writeFile(path.join(outside, "id_rsa"), "PRIVATE KEY\n");
    validator = await PathValidator.create(root);

    try {
      await symlink(path.join(outside, "id_rsa"), path.join(root, "escape.pem"));
      await symlink(path.join(root, "src", "app.ts"), path.join(root, "alias.ts"));
      await symlink(outside, path.join(root, "linked-dir"), "dir");
    } catch {
      symlinksSupported = false;
    }
  });

  after(async () => {
    await rm(path.dirname(root), { recursive: true, force: true });
  });

  it("resolves a relative path inside the sandbox", async () => {
    const resolved = await validator.validateAndResolve("src/app.ts", { mustExist: true });
    assert.equal(resolved, path.join(validator.root, "src", "app.ts"));
  });

  it("accepts an absolute path inside the sandbox", async () => {
    const target = path.join(validator.root, "src", "app.ts");
    assert.equal(await validator.validateAndResolve(target, { mustExist: true }), target);
  });

  it("rejects relative traversal", async () => {
    await assert.rejects(
      validator.validateAndResolve("../secrets/id_rsa", { mustExist: true }),
      SandboxViolationError,
    );
  });

  it("rejects traversal buried mid-path", async () => {
    await assert.rejects(
      validator.validateAndResolve("src/../../secrets/id_rsa", { mustExist: true }),
      SandboxViolationError,
    );
  });

  it("rejects an unrelated absolute path", async () => {
    await assert.rejects(
      validator.validateAndResolve("/etc/passwd", { mustExist: true }),
      SandboxViolationError,
    );
  });

  it("rejects a sibling directory sharing the root's name prefix", async () => {
    // `${root}-evil` passes a naive string-prefix containment check.
    await assert.rejects(
      validator.validateAndResolve(`${validator.root}-evil/loot`, { mustExist: false }),
      SandboxViolationError,
    );
  });

  it("rejects a NUL byte in the path", async () => {
    await assert.rejects(
      validator.validateAndResolve("src/app.ts\0../../etc/passwd", { mustExist: true }),
      SandboxViolationError,
    );
  });

  it("rejects an empty path", async () => {
    await assert.rejects(
      validator.validateAndResolve("   ", { mustExist: true }),
      SandboxViolationError,
    );
  });

  it("rejects a symlink that escapes the sandbox", async (t) => {
    if (!requireSymlinks(t)) return;
    await assert.rejects(
      validator.validateAndResolve("escape.pem", { mustExist: true }),
      SandboxViolationError,
    );
  });

  it("rejects an in-sandbox symlink unless links are enabled", async (t) => {
    if (!requireSymlinks(t)) return;
    await assert.rejects(
      validator.validateAndResolve("alias.ts", { mustExist: true }),
      SandboxViolationError,
    );

    const permissive = await PathValidator.create(root, true);
    const resolved = await permissive.validateAndResolve("alias.ts", { mustExist: true });
    assert.equal(resolved, path.join(permissive.root, "src", "app.ts"));
  });

  it("still rejects an escaping symlink when links are enabled", async (t) => {
    if (!requireSymlinks(t)) return;
    const permissive = await PathValidator.create(root, true);
    await assert.rejects(
      permissive.validateAndResolve("escape.pem", { mustExist: true }),
      SandboxViolationError,
    );
  });

  it("allows a not-yet-created file whose parent exists", async () => {
    const resolved = await validator.validateAndResolve("src/new-file.ts", { mustExist: false });
    assert.equal(resolved, path.join(validator.root, "src", "new-file.ts"));
  });

  it("rejects a missing path when the target must exist", async () => {
    await assert.rejects(
      validator.validateAndResolve("src/absent.ts", { mustExist: true }),
      SandboxViolationError,
    );
  });

  it("rejects a new file whose parent symlink escapes the sandbox", async (t) => {
    if (!requireSymlinks(t)) return;
    await assert.rejects(
      validator.validateAndResolve("linked-dir/planted.txt", { mustExist: false }),
      SandboxViolationError,
    );
  });

  it("accepts an absolute directory path with a trailing slash", async () => {
    // path.normalize kept the slash, the realpath did not, and the mismatch
    // was reported as a symlink traversal.
    const resolved = await validator.validateAndResolve(`${path.join(root, "src")}/`, { mustExist: true });
    assert.equal(resolved, path.join(validator.root, "src"));
  });

  it("accepts a child whose name merely starts with two dots", async () => {
    await writeFile(path.join(root, "..notes"), "x\n");
    const resolved = await validator.validateAndResolve("..notes", { mustExist: true });
    assert.equal(resolved, path.join(validator.root, "..notes"));
  });

  it("never names the sandbox root or a host path in a refusal", async () => {
    for (const probe of ["../secrets/id_rsa", "/etc/passwd", "src/missing.ts"]) {
      await assert.rejects(
        validator.validateAndResolve(probe, { mustExist: true }),
        (error: Error) => {
          assert.ok(error instanceof SandboxViolationError);
          assert.ok(!error.message.includes(validator.root), `root leaked: ${error.message}`);
          return true;
        },
      );
    }
  });
});
