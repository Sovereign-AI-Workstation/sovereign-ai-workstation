/**
 * PathValidator — the directory jail.
 *
 * C4 L3 component: "Path Validator & Sandbox Guard".
 * C4 L4 class:     `PathValidator`.
 *
 * Every path supplied by the LLM passes through `validateAndResolve()` before
 * a single disk sector is touched. The method **throws** on violation instead
 * of returning a boolean, so a caller that forgets to check the result cannot
 * silently escape the sandbox (validation report #22).
 *
 * Two attacks are defended against:
 *
 *   1. Traversal — `../../../etc/passwd`, absolute paths outside the root, and
 *      paths that normalise their way out. Caught lexically after resolution.
 *   2. Symlink escape — a symlink *inside* `/srv/projects` pointing at
 *      `~/.ssh`. Lexical checks pass; only `realpath()` catches it, so the
 *      deepest existing ancestor is resolved and re-checked.
 */

import { realpath } from "node:fs/promises";
import path from "node:path";

import { SandboxViolationError } from "./errors.js";

export interface ResolveOptions {
  /**
   * `true` for reads and listings: the target itself must already exist and is
   * fully symlink-resolved. `false` for writes: the target may be new, so only
   * its deepest existing ancestor is resolved.
   */
  mustExist: boolean;
}

export class PathValidator {
  /** Sandbox root, already symlink-resolved and absolute. */
  private readonly rootSandboxPath: string;
  private readonly allowSymlinks: boolean;

  private constructor(rootSandboxPath: string, allowSymlinks: boolean) {
    this.rootSandboxPath = rootSandboxPath;
    this.allowSymlinks = allowSymlinks;
  }

  /**
   * Resolve the sandbox root once at startup.
   *
   * The root is `realpath()`ed here so that a root which is itself a symlink
   * (a bind mount, a `/srv/projects -> /mnt/ssd/projects` convenience link)
   * does not make every subsequent containment check fail.
   */
  static async create(rootSandboxPath: string, allowSymlinks = false): Promise<PathValidator> {
    const absoluteRoot = path.resolve(rootSandboxPath);
    let realRoot: string;
    try {
      realRoot = await realpath(absoluteRoot);
    } catch (cause) {
      throw new SandboxViolationError(
        `Sandbox root "${rootSandboxPath}" does not exist or is not readable. ` +
          `Mount it into the container (-v ${rootSandboxPath}:${rootSandboxPath}:z).`,
        { cause: String(cause) },
      );
    }
    return new PathValidator(realRoot, allowSymlinks);
  }

  get root(): string {
    return this.rootSandboxPath;
  }

  /**
   * A path as the client should see it: relative to the sandbox root, or "."
   * for the root itself. Anything outside the root is shown as "<outside>".
   */
  display(absolutePath: string): string {
    const relative = path.relative(this.rootSandboxPath, absolutePath);
    if (relative === "") return ".";
    if (relative.split(path.sep).includes("..") || path.isAbsolute(relative)) return "<outside>";
    return relative;
  }

  /**
   * Turn an untrusted client path into an absolute host path guaranteed to sit
   * inside the sandbox, or throw `SandboxViolationError`.
   *
   * Relative paths are interpreted against the sandbox root, so the client can
   * say `src/index.ts` and never needs to know the host layout.
   */
  async validateAndResolve(targetPath: string, options: ResolveOptions): Promise<string> {
    if (typeof targetPath !== "string" || targetPath.trim() === "") {
      throw new SandboxViolationError("Path must be a non-empty string.");
    }
    // A NUL byte truncates the path at the syscall boundary: "safe.txt\0../../etc"
    // passes a JavaScript string check but opens a different file.
    if (targetPath.includes("\0")) {
      throw new SandboxViolationError("Path contains a NUL byte.");
    }

    // path.resolve, not path.normalize, for absolute input too: normalize keeps
    // a trailing slash, and "/srv/projects/src/" would then never equal the
    // realpath "/srv/projects/src", which the no-symlinks check below reads as
    // "this path went through a link".
    const absolute = path.isAbsolute(targetPath)
      ? path.resolve(targetPath)
      : path.resolve(this.rootSandboxPath, targetPath);

    // Pass 1: lexical. Rejects `..` traversal and unrelated absolute paths
    // before any syscall runs.
    this.checkDirectoryTraversal(absolute);

    // Pass 2: physical. Rejects symlinks that point out of the sandbox.
    const resolved = await this.resolveSymlinks(absolute, options.mustExist);
    this.checkDirectoryTraversal(resolved);

    if (!this.allowSymlinks && resolved !== absolute) {
      throw new SandboxViolationError(
        "Path traverses a symbolic link. Set ALLOW_SYMLINKS=true to permit links " +
          "that stay inside the sandbox.",
      );
    }

    return resolved;
  }

  /**
   * Lexical containment: `candidate` must be the root itself or a descendant.
   *
   * Uses `path.relative` rather than a string prefix test, so a sibling
   * directory such as `/srv/projects-evil` cannot masquerade as a child of
   * `/srv/projects`.
   */
  private checkDirectoryTraversal(candidate: string): void {
    const relative = path.relative(this.rootSandboxPath, candidate);
    // Compare path segments, not a string prefix: a file literally named
    // "..notes" inside the root is a legitimate child, not a traversal.
    const escapes = relative.split(path.sep).includes("..") || path.isAbsolute(relative);

    if (escapes) {
      // No path in the message — neither the one requested nor the sandbox
      // root. The text goes back to the model, so it must not map the host
      // layout for a probing client.
      throw new SandboxViolationError("Access denied: path resolves outside the sandbox.");
    }
  }

  /**
   * Return the fully symlink-resolved form of `candidate`.
   *
   * When the target need not exist (a `write_file` creating a new file), the
   * deepest existing ancestor is resolved and the not-yet-created tail is
   * appended — which is what actually matters, since the tail cannot be a
   * symlink if it does not exist yet.
   */
  private async resolveSymlinks(candidate: string, mustExist: boolean): Promise<string> {
    try {
      return await realpath(candidate);
    } catch (cause) {
      if (mustExist) {
        // Relative to the root, so the message carries no host layout.
        throw new SandboxViolationError(
          `Path does not exist or is not accessible: ${this.display(candidate)}`,
          { cause: String(cause) },
        );
      }
    }

    const parent = path.dirname(candidate);
    if (parent === candidate) {
      // Walked all the way to the filesystem root without finding anything real.
      throw new SandboxViolationError("Path could not be resolved to a real location.");
    }

    const resolvedParent = await this.resolveSymlinks(parent, false);
    return path.join(resolvedParent, path.basename(candidate));
  }
}
