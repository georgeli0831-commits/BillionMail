import { constants, closeSync, fstatSync, lstatSync, openSync, readSync } from 'node:fs';
import path from 'node:path';

// Local operator configuration only. No symlink, FIFO, shared-readable file or
// unbounded read; never include a path, secret, contents or OS cause in errors.
export function readPrivateFile(file: string, limit: number): Buffer {
  let fd: number | undefined;
  try {
    if (!path.isAbsolute(file) || path.resolve(file) !== file || !process.getuid || !constants.O_NOFOLLOW) throw new Error();
    let parent = file;
    while (true) {
      if (lstatSync(parent).isSymbolicLink()) throw new Error();
      const next = path.dirname(parent);
      if (next === parent) break;
      parent = next;
    }
    fd = openSync(file, constants.O_RDONLY | constants.O_NOFOLLOW | constants.O_NONBLOCK);
    const before = fstatSync(fd);
    if (!before.isFile() || before.uid !== process.getuid() || (before.mode & 0o777) !== 0o600 || before.nlink !== 1 || before.size < 1 || before.size > limit) throw new Error();
    const data = Buffer.alloc(limit + 1);
    let size = 0;
    while (size <= limit) {
      const count = readSync(fd, data, size, limit + 1 - size, null);
      if (!count) break;
      size += count;
    }
    const after = fstatSync(fd);
    if (size > limit || after.size !== before.size || after.mtimeMs !== before.mtimeMs || after.ctimeMs !== before.ctimeMs || after.nlink !== 1 || after.mode !== before.mode) throw new Error();
    return data.subarray(0, size);
  } catch {
    throw new Error('Private local file refused.');
  } finally {
    if (fd !== undefined) closeSync(fd);
  }
}
