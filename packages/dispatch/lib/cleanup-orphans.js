import { execFileSync, spawnSync } from 'node:child_process';
import fs from 'node:fs';
import path from 'node:path';
import { ghJson } from './gh.js';
import { dispatchHome, ensureDir, worktreesBase } from './paths.js';
import { loadRegistry } from './registry.js';
import { removeWorktreeAndBranch } from './worktree.js';

const GC_STAMP = 'gc-orphans-at';
const GC_INTERVAL_MS = 60 * 60 * 1000;

/**
 * @param {string} root
 */
export function gcStampPath(root) {
  return path.join(dispatchHome(root), GC_STAMP);
}

/**
 * @param {string} root
 * @param {{ now?: number, force?: boolean }} [opts]
 */
export function shouldRunOrphanCleanup(root, opts = {}) {
  if (opts.force) {
    return true;
  }
  const now = opts.now ?? Date.now();
  const stamp = gcStampPath(root);
  if (!fs.existsSync(stamp)) {
    return true;
  }
  try {
    const at = Date.parse(fs.readFileSync(stamp, 'utf8').trim());
    if (!Number.isFinite(at)) {
      return true;
    }
    return now - at >= GC_INTERVAL_MS;
  } catch {
    return true;
  }
}

/**
 * @param {string} root
 * @param {number} [now]
 */
export function markOrphanCleanup(root, now = Date.now()) {
  ensureDir(dispatchHome(root));
  fs.writeFileSync(gcStampPath(root), `${new Date(now).toISOString()}\n`);
}

/**
 * Remove orphan worktrees / branches for closed or merged issues that are no
 * longer in the registry (or stuck in cleanup), and best-effort kill leftover
 * `php -S` / vite processes whose cwd was a removed worktree.
 *
 * @param {string} root
 * @param {{ force?: boolean, dryRun?: boolean }} [opts]
 */
export function cleanupOrphans(root, opts = {}) {
  if (!opts.force && !shouldRunOrphanCleanup(root)) {
    return { skipped: true, removed: [], killed: [], errors: [] };
  }

  const registry = loadRegistry(root);
  const activeIssues = new Set(registry.slots.map((slot) => slot.issue));
  const base = worktreesBase(root);
  /** @type {string[]} */
  const removed = [];
  /** @type {string[]} */
  const killed = [];
  /** @type {string[]} */
  const errors = [];

  if (!fs.existsSync(base)) {
    markOrphanCleanup(root);
    return { skipped: false, removed, killed, errors };
  }

  for (const name of fs.readdirSync(base)) {
    if (name.startsWith('.')) {
      continue;
    }
    const worktree = path.join(base, name);
    if (!fs.statSync(worktree).isDirectory()) {
      continue;
    }
    const match = name.match(/^(\d+)-/);
    if (!match) {
      continue;
    }
    const issue = Number(match[1]);
    const slot = registry.slots.find((row) => row.issue === issue);
    if (slot && slot.phase !== 'cleanup') {
      continue;
    }

    let closedOrMerged = false;
    try {
      const view = ghJson(['issue', 'view', String(issue), '--json', 'state,closedAt'], {
        cwd: root,
      });
      closedOrMerged = String(view?.state || '').toUpperCase() === 'CLOSED';
    } catch (err) {
      errors.push(`#${issue} issue view: ${err.message}`);
      continue;
    }
    if (!closedOrMerged && !slot) {
      // Open issue not in registry — leave it (may be manual / pending claim).
      continue;
    }
    if (!closedOrMerged && slot?.phase !== 'cleanup') {
      continue;
    }

    const branch = slot?.branch || name;
    if (opts.dryRun) {
      removed.push(worktree);
      continue;
    }
    try {
      killWorktreeProcesses(worktree, killed);
      removeWorktreeAndBranch(root, worktree, branch);
      if (fs.existsSync(worktree)) {
        fs.rmSync(worktree, { recursive: true, force: true });
      }
      removed.push(worktree);
      if (slot) {
        // Leave registry cleanup to finishSlot / next tick when phase is cleanup.
      }
      void activeIssues;
    } catch (err) {
      errors.push(`#${issue}: ${err.message}`);
    }
  }

  if (!opts.dryRun) {
    markOrphanCleanup(root);
  }
  return { skipped: false, removed, killed, errors };
}

/**
 * Best-effort: kill php built-in server / vite whose cwd is this worktree.
 *
 * @param {string} worktree
 * @param {string[]} killed
 */
export function killWorktreeProcesses(worktree, killed = []) {
  const abs = path.resolve(worktree);
  let pids = [];
  try {
    const out = execFileSync('lsof', ['-t', `+D`, abs], {
      encoding: 'utf8',
      timeout: 10_000,
    });
    pids = out
      .trim()
      .split(/\s+/)
      .map(Number)
      .filter((n) => Number.isInteger(n) && n > 0 && n !== process.pid);
  } catch {
    // lsof +D can fail on large trees; fall back to ps grep.
    try {
      const ps = execFileSync('ps', ['-ax', '-o', 'pid=,command='], {
        encoding: 'utf8',
        timeout: 10_000,
      });
      for (const line of ps.split('\n')) {
        if (!line.includes(abs)) {
          continue;
        }
        if (!/\bphp\s+-S\b|\bvite\b|npm exec vite|node .*vite/i.test(line)) {
          continue;
        }
        const pid = Number(line.trim().split(/\s+/)[0]);
        if (Number.isInteger(pid) && pid > 0) {
          pids.push(pid);
        }
      }
    } catch {
      return killed;
    }
  }

  for (const pid of [...new Set(pids)]) {
    try {
      const cmd = execFileSync('ps', ['-p', String(pid), '-o', 'command='], {
        encoding: 'utf8',
        timeout: 5_000,
      }).trim();
      if (!/\bphp\s+-S\b|\bvite\b|npm exec vite|node .*vite/i.test(cmd)) {
        continue;
      }
      spawnSync('kill', ['-TERM', String(pid)], { encoding: 'utf8', timeout: 5_000 });
      killed.push(`${pid} ${cmd.slice(0, 80)}`);
    } catch {
      // process may already be gone
    }
  }
  return killed;
}
