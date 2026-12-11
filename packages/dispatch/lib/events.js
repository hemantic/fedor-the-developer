import fs from 'node:fs';
import path from 'node:path';
import { dispatchHome, ensureDir, slotDir } from './paths.js';

/**
 * @param {string} rootOrWorktree
 * @param {number|string} issue
 */
export function homeEventsPath(rootOrWorktree, issue) {
  return path.join(dispatchHome(rootOrWorktree), 'events', `${Number(issue)}.jsonl`);
}

/**
 * @param {string} worktree
 */
export function worktreeEventsPath(worktree) {
  return path.join(slotDir(worktree), 'events.jsonl');
}

/**
 * @param {string} dir
 */
function isWorktreePath(dir) {
  if (!dir || !fs.existsSync(dir)) {
    return false;
  }
  return (
    fs.existsSync(path.join(dir, '.dispatch', 'slot.json')) || fs.existsSync(path.join(dir, '.git'))
  );
}

/**
 * Append one JSON line to `<worktree>/.dispatch/events.jsonl` when the path
 * is a worktree, and always mirror to `dispatchHome(...)/events/<issue>.jsonl`
 * so `why` still works after the worktree is removed.
 *
 * @param {string} worktreeOrRoot
 * @param {number|string} issue
 * @param {{ type: string } & Record<string, unknown>} fields
 */
export function appendEvent(worktreeOrRoot, issue, fields) {
  const type = String(fields?.type || '').trim();
  if (!type) {
    throw new Error('appendEvent requires type');
  }
  const n = Number(issue);
  if (!Number.isInteger(n) || n <= 0) {
    throw new Error(`appendEvent needs a positive issue number, got ${issue}`);
  }
  const event = {
    at: new Date().toISOString(),
    issue: n,
    ...fields,
    type,
  };
  const line = `${JSON.stringify(event)}\n`;

  if (isWorktreePath(worktreeOrRoot) && path.basename(worktreeOrRoot) !== '.dispatch') {
    // Skip writing a "worktree" log when the caller passed the main checkout
    // (also has .git) but we only want the durable mirror — detect main by
    // comparing against the worktrees base parent is brittle, so write the
    // local log whenever `.dispatch/slot.json` exists, else only when the
    // directory name looks like `<n>-*`.
    const hasSlot = fs.existsSync(path.join(worktreeOrRoot, '.dispatch', 'slot.json'));
    const looksNumbered = /^\d+-/.test(path.basename(worktreeOrRoot));
    if (hasSlot || looksNumbered) {
      ensureDir(slotDir(worktreeOrRoot));
      fs.appendFileSync(worktreeEventsPath(worktreeOrRoot), line);
    }
  }

  const mirror = homeEventsPath(worktreeOrRoot, n);
  ensureDir(path.dirname(mirror));
  fs.appendFileSync(mirror, line);
  return event;
}

/**
 * Prefer the durable home log; optionally merge a live worktree log.
 *
 * @param {string} root
 * @param {number|string} issue
 * @param {{ limit?: number, worktree?: string|null }} [opts]
 * @returns {Array<Record<string, unknown>>}
 */
export function readEvents(root, issue, opts = {}) {
  const n = Number(issue);
  const limit = opts.limit && opts.limit > 0 ? opts.limit : 200;
  /** @type {string[]} */
  const paths = [];
  const home = homeEventsPath(root, n);
  if (fs.existsSync(home)) {
    paths.push(home);
  }
  if (opts.worktree && fs.existsSync(worktreeEventsPath(opts.worktree))) {
    paths.push(worktreeEventsPath(opts.worktree));
  }
  /** @type {Map<string, Record<string, unknown>>} */
  const byKey = new Map();
  for (const file of paths) {
    for (const event of readJsonl(file)) {
      const key = `${event.at}\0${event.type}\0${JSON.stringify(event)}`;
      byKey.set(key, event);
    }
  }
  const all = [...byKey.values()].sort((a, b) => String(a.at).localeCompare(String(b.at)));
  return all.slice(-limit);
}

/**
 * Light helper for tick: writes with the slot worktree when present, always
 * mirrors under the main dispatch home for `root`.
 *
 * @param {string} root
 * @param {{ issue: number, worktree?: string|null }} slot
 * @param {string} type
 * @param {Record<string, unknown>} [fields]
 */
export function noteSlotEvent(root, slot, type, fields = {}) {
  try {
    const payload = { type, ...fields };
    if (slot.worktree && fs.existsSync(slot.worktree)) {
      return appendEvent(slot.worktree, slot.issue, payload);
    }
    return appendEvent(root, slot.issue, payload);
  } catch {
    return null;
  }
}

/**
 * @param {string} file
 * @returns {Array<Record<string, unknown>>}
 */
function readJsonl(file) {
  if (!fs.existsSync(file)) {
    return [];
  }
  const text = fs.readFileSync(file, 'utf8');
  /** @type {Array<Record<string, unknown>>} */
  const out = [];
  for (const raw of text.split('\n')) {
    const line = raw.trim();
    if (!line) {
      continue;
    }
    try {
      const parsed = JSON.parse(line);
      if (parsed && typeof parsed === 'object') {
        out.push(parsed);
      }
    } catch {
      // skip a damaged line
    }
  }
  return out;
}
