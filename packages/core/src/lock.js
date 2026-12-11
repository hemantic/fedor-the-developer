import fs from 'node:fs';
import path from 'node:path';

export class LockBusyError extends Error {
  /**
   * @param {{ pid?: number }} holder
   */
  constructor(holder) {
    super(`Lock is held by pid ${holder?.pid ?? 'unknown'}`);
    this.name = 'LockBusyError';
    this.holder = holder;
  }
}

/**
 * @param {number} pid
 */
export function pidAlive(pid) {
  if (!pid || pid <= 0) {
    return false;
  }
  try {
    process.kill(pid, 0);
    return true;
  } catch (err) {
    return /** @type {NodeJS.ErrnoException} */ (err).code === 'EPERM';
  }
}

/**
 * @param {number} ms
 */
export function sleepSync(ms) {
  if (ms <= 0) {
    return;
  }
  const view = new Int32Array(new SharedArrayBuffer(4));
  Atomics.wait(view, 0, 0, ms);
}

/**
 * @param {string} dir
 */
export function ensureDir(dir) {
  fs.mkdirSync(dir, { recursive: true });
}

/**
 * Exclusive lock file. A dead owner's pid is treated as stale.
 *
 * @param {string} file
 * @param {{ waitMs?: number }} [opts]
 * @returns {() => void} release
 */
export function acquireLockAt(file, opts = {}) {
  ensureDir(path.dirname(file));
  const waitMs = opts.waitMs ?? 0;
  const deadline = Date.now() + waitMs;

  for (;;) {
    try {
      const fd = fs.openSync(file, 'wx');
      fs.writeFileSync(
        fd,
        `${JSON.stringify({ pid: process.pid, at: new Date().toISOString() })}\n`,
      );
      fs.closeSync(fd);
      return () => {
        try {
          const current = JSON.parse(fs.readFileSync(file, 'utf8'));
          if (current.pid === process.pid) {
            fs.unlinkSync(file);
          }
        } catch {
          // already released
        }
      };
    } catch (err) {
      if (/** @type {NodeJS.ErrnoException} */ (err).code !== 'EEXIST') {
        throw err;
      }
      let holder = {};
      try {
        holder = JSON.parse(fs.readFileSync(file, 'utf8'));
      } catch {
        holder = {};
      }
      if (!holder.pid || !pidAlive(holder.pid)) {
        try {
          fs.unlinkSync(file);
        } catch {
          // another waiter took it
        }
        continue;
      }
      if (Date.now() >= deadline) {
        throw new LockBusyError(holder);
      }
      sleepSync(200);
    }
  }
}

/**
 * @template T
 * @param {string} file
 * @param {() => T | Promise<T>} fn
 * @param {{ waitMs?: number }} [opts]
 * @returns {Promise<T>}
 */
export async function withLockAt(file, fn, opts = {}) {
  const release = acquireLockAt(file, opts);
  try {
    return await fn();
  } finally {
    release();
  }
}
