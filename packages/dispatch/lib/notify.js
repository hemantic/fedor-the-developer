import { spawnSync } from 'node:child_process';
import fs from 'node:fs';
import path from 'node:path';
import { dispatchHome, ensureDir } from './paths.js';

/**
 * @param {string} root
 */
export function notifyLogPath(root) {
  return path.join(dispatchHome(root), 'notify.log');
}

/**
 * Deliver a short operator message. When `DISPATCH_NOTIFY_HOOK` is set, run
 * that command with the message on stdin. Otherwise append a timestamped line
 * to `dispatchHome/notify.log`.
 *
 * @param {string} root
 * @param {string} message
 * @returns {{ ok: boolean, via: 'hook'|'log', error?: string }}
 */
export function notifyOperator(root, message) {
  const text = String(message || '').trim();
  if (!text) {
    return { ok: false, via: 'log', error: 'empty message' };
  }
  const hook = process.env.DISPATCH_NOTIFY_HOOK;
  if (hook) {
    try {
      // Treat the hook as a plain executable path, not a shell string: the
      // operator points DISPATCH_NOTIFY_HOOK at a script they own and we pipe
      // the message in on stdin. No shell, no argument splitting, nothing a
      // stray space or quote in a message can reinterpret.
      const result = spawnSync(hook, [], {
        input: `${text}\n`,
        encoding: 'utf8',
        shell: false,
        timeout: 15_000,
        cwd: root,
      });
      if (result.status !== 0) {
        appendNotifyLog(root, text);
        return {
          ok: false,
          via: 'hook',
          error: (result.stderr || result.stdout || `exit ${result.status}`).trim(),
        };
      }
      return { ok: true, via: 'hook' };
    } catch (err) {
      appendNotifyLog(root, text);
      return { ok: false, via: 'hook', error: err.message };
    }
  }
  appendNotifyLog(root, text);
  return { ok: true, via: 'log' };
}

/**
 * @param {string} root
 * @param {string} message
 */
function appendNotifyLog(root, message) {
  const file = notifyLogPath(root);
  ensureDir(path.dirname(file));
  fs.appendFileSync(file, `${new Date().toISOString()} ${message}\n`);
}
