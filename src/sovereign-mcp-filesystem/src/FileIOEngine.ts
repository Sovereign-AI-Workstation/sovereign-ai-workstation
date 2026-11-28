/**
 * FileIOEngine — the OS system link.
 *
 * C4 L3 component: "POSIX File I/O Engine".
 * C4 L4 class:     `FileIOEngine`.
 *
 * Every native filesystem call in the server lives here and nowhere else, so
 * the physical disk can be mocked wholesale in tests by substituting this one
 * object. It performs no path validation of its own — by contract it is only
 * ever handed a path that `PathValidator` has already cleared.
 */

import { isUtf8 } from "node:buffer";
import { randomUUID } from "node:crypto";
import { constants } from "node:fs";
import { open, readdir, rename, stat, unlink } from "node:fs/promises";
import path from "node:path";

import { IoError } from "./errors.js";

export interface DirEntry {
  name: string;
  type: "file" | "directory" | "symlink" | "other";
  sizeBytes?: number;
}

export interface FileIO {
  readBlock(absolutePath: string): Promise<string>;
  writeBlock(absolutePath: string, data: string, overwrite: boolean): Promise<void>;
  listDirEntries(absolutePath: string): Promise<DirEntry[]>;
}

export class FileIOEngine implements FileIO {
  private readonly maxFileBytes: number;
  /** Error messages show paths relative to this root, never the host path. */
  private readonly displayRoot: string | undefined;

  constructor(maxFileBytes: number, displayRoot?: string) {
    this.maxFileBytes = maxFileBytes;
    this.displayRoot = displayRoot;
  }

  /**
   * The path as it may appear in an error message. Tool errors go back to the
   * model, so they carry the sandbox-relative path, not the host layout.
   */
  private display(absolutePath: string): string {
    if (this.displayRoot === undefined) return absolutePath;
    return path.relative(this.displayRoot, absolutePath) || ".";
  }

  /**
   * Read a whole file as UTF-8 text.
   *
   * Size is checked with `stat()` before the read so a multi-gigabyte file
   * cannot exhaust the container's memory — and, just as importantly, cannot
   * be shipped wholesale to the tokenizer.
   *
   * Binary files are rejected: the tokenization middleware operates on text,
   * and silently mangling a binary through a UTF-8 round trip would corrupt it
   * on the write-back. So is text that is not valid UTF-8 — a Latin-1 or
   * Windows-1252 file decodes with U+FFFD in place of every accented byte, and
   * the model's edited copy would write those replacement characters back over
   * the originals.
   *
   * O_NOFOLLOW: the path was symlink-resolved by PathValidator, so its final
   * component is not a link — unless one was swapped in since. Refusing to
   * follow it closes that window.
   */
  async readBlock(absolutePath: string): Promise<string> {
    const info = await this.statOrThrow(absolutePath);

    if (!info.isFile()) {
      throw new IoError(`Not a regular file: ${this.display(absolutePath)}`);
    }
    if (info.size > this.maxFileBytes) {
      throw new IoError(
        `File is ${info.size} bytes, exceeding the ${this.maxFileBytes}-byte limit. ` +
          `Raise MAX_FILE_BYTES if this is intended.`,
      );
    }

    let handle;
    try {
      handle = await open(absolutePath, constants.O_RDONLY | constants.O_NOFOLLOW);
      const buffer = await handle.readFile();
      if (isProbablyBinary(buffer)) {
        throw new IoError(
          `Refusing to read binary content: ${path.basename(absolutePath)}. ` +
            `Only UTF-8 text can pass through the tokenization middleware.`,
        );
      }
      if (!isUtf8(buffer)) {
        throw new IoError(
          `Refusing to read ${path.basename(absolutePath)}: it is not valid UTF-8, and ` +
            `writing an edited copy back would replace every non-UTF-8 byte with U+FFFD.`,
        );
      }
      return buffer.toString("utf8");
    } catch (cause) {
      throw asIoError(cause, `Failed to read ${this.display(absolutePath)}`);
    } finally {
      await handle?.close().catch(() => undefined);
    }
  }

  /**
   * Write text to disk atomically.
   *
   * The payload lands in a sibling temp file that is then `rename()`d over the
   * target. Rename is atomic within a filesystem, so a crash mid-write leaves
   * the original file intact rather than a half-detokenized one — which for
   * this server would mean a config file containing live token placeholders
   * where real secrets used to be.
   *
   * The temp file is created 0600 so no one can read the plaintext while it is
   * being written. When it replaces an existing file it takes that file's mode
   * first; otherwise every edit would silently turn a 0644 config or a 0755
   * script into 0600. (Ownership cannot be carried over from a rootless
   * container; on the NTFS mount, the mount options decide both anyway.)
   */
  async writeBlock(absolutePath: string, data: string, overwrite: boolean): Promise<void> {
    const payload = Buffer.from(data, "utf8");
    if (payload.byteLength > this.maxFileBytes) {
      throw new IoError(
        `Payload is ${payload.byteLength} bytes, exceeding the ${this.maxFileBytes}-byte limit.`,
      );
    }

    const existing = await stat(absolutePath).catch(() => undefined);
    if (existing !== undefined && !overwrite) {
      throw new IoError(`Refusing to overwrite existing file: ${this.display(absolutePath)}`);
    }
    if (existing !== undefined && !existing.isFile()) {
      throw new IoError(`Not a regular file: ${this.display(absolutePath)}`);
    }

    // A random suffix: two concurrent writes to one file in the same
    // millisecond would otherwise collide on the name and fail O_EXCL.
    const tempPath = path.join(
      path.dirname(absolutePath),
      `.${path.basename(absolutePath)}.${randomUUID()}.tmp`,
    );

    let handle;
    try {
      // O_EXCL: never clobber a temp file that another writer is using.
      handle = await open(tempPath, constants.O_WRONLY | constants.O_CREAT | constants.O_EXCL, 0o600);
      await handle.writeFile(payload);
      // fsync before rename: without it the rename can land before the data.
      await handle.sync();
      if (existing !== undefined) {
        await handle.chmod(existing.mode & 0o7777);
      }
      await handle.close();
      handle = undefined;
      await rename(tempPath, absolutePath);
    } catch (cause) {
      await handle?.close().catch(() => undefined);
      await unlink(tempPath).catch(() => undefined);
      throw asIoError(cause, `Failed to write ${this.display(absolutePath)}`);
    }
  }

  /** List one directory, non-recursively. */
  async listDirEntries(absolutePath: string): Promise<DirEntry[]> {
    const info = await this.statOrThrow(absolutePath);
    if (!info.isDirectory()) {
      throw new IoError(`Not a directory: ${this.display(absolutePath)}`);
    }

    try {
      const dirents = await readdir(absolutePath, { withFileTypes: true });
      const entries = await Promise.all(
        dirents.map(async (entry): Promise<DirEntry> => {
          const type = entry.isDirectory()
            ? "directory"
            : entry.isSymbolicLink()
              ? "symlink"
              : entry.isFile()
                ? "file"
                : "other";

          if (type !== "file") return { name: entry.name, type };

          // stat may race with a concurrent delete; the size is cosmetic, so a
          // failure here degrades to "size unknown" rather than failing the call.
          const size = await stat(path.join(absolutePath, entry.name))
            .then((s) => s.size)
            .catch(() => undefined);
          return size === undefined
            ? { name: entry.name, type }
            : { name: entry.name, type, sizeBytes: size };
        }),
      );

      return entries.sort((a, b) => a.name.localeCompare(b.name));
    } catch (cause) {
      throw asIoError(cause, `Failed to list ${this.display(absolutePath)}`);
    }
  }

  private async statOrThrow(absolutePath: string) {
    try {
      return await stat(absolutePath);
    } catch (cause) {
      throw asIoError(cause, `Cannot stat ${this.display(absolutePath)}`);
    }
  }
}

/**
 * Heuristic binary sniff over the first 8 KiB.
 *
 * A NUL byte is the strong signal; a high proportion of non-printable bytes is
 * the fallback for encodings such as UTF-16 that contain no lone NULs in ASCII
 * ranges but are still not usable text for the tokenizer.
 */
function isProbablyBinary(buffer: Buffer): boolean {
  const sample = buffer.subarray(0, Math.min(buffer.length, 8192));
  if (sample.length === 0) return false;

  let suspicious = 0;
  for (const byte of sample) {
    if (byte === 0) return true;
    // Printable ASCII, tab, LF, CR, and anything in the UTF-8 continuation range.
    const printable = byte === 9 || byte === 10 || byte === 13 || (byte >= 32 && byte !== 127);
    if (!printable) suspicious += 1;
  }
  return suspicious / sample.length > 0.3;
}

function asIoError(cause: unknown, context: string): IoError {
  if (cause instanceof IoError) return cause;
  const code = (cause as NodeJS.ErrnoException | undefined)?.code;
  const detail = code ? `${context} (${code})` : context;
  return new IoError(detail, { cause: String(cause) });
}
