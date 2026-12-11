import { spawnSync } from 'node:child_process';
import fs from 'node:fs';
import path from 'node:path';
import { ensureComposerVendorForPublish } from './composer-vendor.js';
import { commandArgv, projectHooks } from './project-command.js';
import { clearCiFailure } from './ci-fail.js';
import { gh, ghJson } from './gh.js';
import { ensureDir, slotDir } from './paths.js';

/**
 * @typedef {object} PublishResult
 * @property {'ok'|'vendor-infra-failed'|'format-failed'|'prepush-failed'|'push-failed'|'pr-failed'} status
 * @property {string} [error]
 * @property {boolean} [vendorRepaired]
 * @property {string} [prepushLog]
 * @property {boolean} [pushed]
 * @property {boolean} [timedOut]
 * @property {number|null} [prNumber]
 */

/** Rector under nice -n 19 plus Pint and Prettier. Five minutes kills a cold run mid-diff. */
export const FORMAT_TIMEOUT_MS = 20 * 60 * 1000;

/** @typedef {{ cwd?: string, timeout?: number, env?: NodeJS.ProcessEnv }} PublishRunOpts */

/**
 * @param {string} worktree
 */
export function prepushFailurePath(worktree) {
  return path.join(slotDir(worktree), 'prepush-failure.md');
}

/**
 * @param {{
 *   worktree: string,
 *   issue: number,
 *   title?: string,
 *   root?: string,
 *   run?: (cmd: string, args: string[], opts?: PublishRunOpts) => { status: number|null, stdout: string, stderr: string, signal?: NodeJS.Signals|null, timedOut?: boolean },
 *   ghFn?: typeof gh,
 *   ghJsonFn?: typeof ghJson,
 * }} opts
 * @returns {PublishResult}
 */
export function publishSlot(opts) {
  const worktree = opts.worktree;
  const issue = opts.issue;
  const run = opts.run || defaultRun;
  const callGh = opts.ghFn || gh;
  const callGhJson = opts.ghJsonFn || ghJson;

  const hooks = projectHooks(opts.root || worktree);

  if (hooks.composerVendorGate) {
    const vendor = ensureComposerVendorForPublish(
      worktree,
      run,
      opts.root,
      hooks.provisionCommand || 'make setup-worktree',
    );
    if (!vendor.ok) {
      return {
        status: 'vendor-infra-failed',
        vendorRepaired: vendor.repaired,
        error: truncate(vendor.error || 'Composer vendor tree is unusable'),
      };
    }
  }

  // Snapshot before format. SDK agents leave the fix uncommitted; the
  // dispatcher is what commits. A commit-only allowlist would treat that
  // work as stray Rector output and delete it.
  const protectedPaths = hooks.formatCommand ? snapshotDirtyPaths(worktree, run) : null;

  // Machine-side format. Null formatCommand skips it. Agents rely on
  // `.githooks/pre-commit` for Pint/Prettier and must not run the format command.
  if (hooks.formatCommand) {
    const formatArgv = commandArgv(hooks.formatCommand, worktree);
    const format = formatArgv
      ? run(formatArgv.cmd, formatArgv.args, { cwd: worktree, timeout: FORMAT_TIMEOUT_MS })
      : { status: 0, stdout: '', stderr: '', timedOut: false };
    if (format.status !== 0) {
      const output = `${format.stderr}\n${format.stdout}`.trim();
      const timedOut = Boolean(format.timedOut);
      return {
        status: 'format-failed',
        timedOut,
        error: timedOut
          ? truncate(
              [
                `${hooks.formatCommand} timed out after ${FORMAT_TIMEOUT_MS / 1000}s and was killed.`,
                output,
              ]
                .filter(Boolean)
                .join('\n'),
            )
          : truncate(output || `${hooks.formatCommand} failed`),
      };
    }
  }

  if (protectedPaths) {
    restoreFormatChangesOutsideBranch(worktree, run, protectedPaths);
  }

  // Resolve a relative prepush script under the worktree. scripts/prepush.sh
  // cds via dirname($0); a path from another checkout would gate the wrong tree.
  if (hooks.prepushCommand) {
    const prepushArgv = commandArgv(hooks.prepushCommand, worktree);
    const prepush = prepushArgv
      ? run(prepushArgv.cmd, prepushArgv.args, { cwd: worktree, timeout: 600_000 })
      : { status: 0, stdout: '', stderr: '' };
    if (prepush.status !== 0) {
      const log = truncate(
        `${prepush.stderr}\n${prepush.stdout}`.trim() || 'prepush failed',
        16_384,
      );
      return failPrepush(worktree, log);
    }
    clearPrepushFailure(worktree);
  }

  const dirty = isDirty(worktree, run);
  if (dirty) {
    const staged = run('git', ['add', '-A'], { cwd: worktree });
    if (staged.status !== 0) {
      return { status: 'push-failed', error: truncate(staged.stderr || 'git add failed') };
    }
    const subject = `#${issue} ${shortSubject(opts.title || 'dispatch publish')}`;
    // FORMAT=0: make format already ran above; skip the pre-commit re-pass.
    const commit = run('git', ['commit', '-m', subject], {
      cwd: worktree,
      env: { ...process.env, FORMAT: '0' },
    });
    if (commit.status !== 0 && !/nothing to commit/i.test(`${commit.stdout}\n${commit.stderr}`)) {
      return { status: 'push-failed', error: truncate(commit.stderr || 'git commit failed') };
    }
  }

  // Explicit prepush already ran; skip the hook so a worktree gate failure
  // cannot be misclassified as a bare push error.
  const push = run('git', ['push', '-u', 'origin', 'HEAD'], {
    cwd: worktree,
    timeout: 180_000,
    env: { ...process.env, PREPUSH: '0' },
  });
  if (push.status !== 0) {
    const pushLog = truncate(push.stderr || push.stdout || 'git push failed');
    // Fallback when PREPUSH was not skipped (hook still ran) or a mock/test
    // surfaces gate output on the push path.
    if (looksLikePrepushFailure(pushLog)) {
      return failPrepush(worktree, pushLog);
    }
    return { status: 'push-failed', error: pushLog };
  }

  let prNumber = null;
  try {
    prNumber = ensurePullRequest({
      worktree,
      issue,
      title: opts.title || `Fix #${issue}`,
      ghFn: callGh,
      ghJsonFn: callGhJson,
    });
  } catch (err) {
    return {
      status: 'pr-failed',
      error: truncate(err.message || 'pr create failed'),
      pushed: true,
    };
  }

  clearCiFailure(worktree);
  return { status: 'ok', pushed: true, prNumber };
}

/**
 * @param {{ worktree: string, issue: number, title: string, ghFn: typeof gh, ghJsonFn: typeof ghJson }} opts
 * @returns {number|null}
 */
export function ensurePullRequest(opts) {
  let existing = null;
  try {
    existing = opts.ghJsonFn(['pr', 'view', '--json', 'number,state', '-q', '.'], {
      cwd: opts.worktree,
    });
  } catch {
    existing = null;
  }
  if (existing?.number && String(existing.state || '').toUpperCase() === 'OPEN') {
    return existing.number;
  }

  const body = [`Fixes #${opts.issue}`, '', 'Published by the local dispatcher.'].join('\n');
  opts.ghFn(
    ['pr', 'create', '--title', opts.title.slice(0, 200), '--body', body, '--base', 'main'],
    { cwd: opts.worktree, timeout: 120_000 },
  );
  const created = opts.ghJsonFn(['pr', 'view', '--json', 'number', '-q', '.number'], {
    cwd: opts.worktree,
  });
  return typeof created === 'number' ? created : Number(created) || null;
}

/**
 * @param {string} worktree
 * @param {string} log
 */
export function writePrepushFailure(worktree, log) {
  ensureDir(slotDir(worktree));
  fs.writeFileSync(
    prepushFailurePath(worktree),
    [`# Prepush failure`, '', '```', log || '(empty)', '```', ''].join('\n'),
  );
}

/**
 * @param {string} worktree
 */
export function clearPrepushFailure(worktree) {
  const file = prepushFailurePath(worktree);
  if (fs.existsSync(file)) {
    fs.unlinkSync(file);
  }
}

/**
 * Paths already dirty before `make format`, including untracked files.
 * `null` means the snapshot failed and callers must not discard anything.
 *
 * @param {string} worktree
 * @param {(cmd: string, args: string[], opts?: PublishRunOpts) => { status: number|null, stdout: string, stderr: string }} run
 * @returns {Set<string> | null}
 */
export function snapshotDirtyPaths(worktree, run) {
  const diff = run('git', ['diff', '--name-only', '--diff-filter=ACMR', 'HEAD'], { cwd: worktree });
  const untracked = run('git', ['ls-files', '--others', '--exclude-standard'], { cwd: worktree });
  if (diff.status !== 0 || untracked.status !== 0) {
    return null;
  }
  return new Set(
    `${diff.stdout || ''}\n${untracked.stdout || ''}`
      .split('\n')
      .map((line) => line.trim())
      .filter(Boolean),
  );
}

/**
 * After machine-side format, drop Rector/Pint edits on paths outside this
 * branch so prepush jscpd (whole app/) does not see unrelated dirty clones.
 * Paths dirty before format are the branch's uncommitted work and are kept.
 *
 * @param {string} worktree
 * @param {(cmd: string, args: string[], opts?: PublishRunOpts) => { status: number|null, stdout: string, stderr: string }} run
 * @param {Set<string>} [protectedPaths]
 */
export function restoreFormatChangesOutsideBranch(worktree, run, protectedPaths = new Set()) {
  let baseRef = 'origin/main';
  if (run('git', ['rev-parse', '--verify', baseRef], { cwd: worktree }).status !== 0) {
    baseRef = 'main';
    if (run('git', ['rev-parse', '--verify', baseRef], { cwd: worktree }).status !== 0) {
      return;
    }
  }

  const mergeBase = run('git', ['merge-base', 'HEAD', baseRef], { cwd: worktree });
  if (mergeBase.status !== 0) {
    return;
  }

  const mb = mergeBase.stdout.trim();
  if (mb === '') {
    return;
  }

  const branch = run('git', ['diff', '--name-only', '--diff-filter=ACMR', `${mb}...HEAD`], {
    cwd: worktree,
  });
  const branchPaths = new Set(
    branch.stdout
      .split('\n')
      .map((line) => line.trim())
      .filter(Boolean),
  );

  const dirty = run('git', ['diff', '--name-only', '--diff-filter=ACMR', 'HEAD'], {
    cwd: worktree,
  });
  for (const line of dirty.stdout.split('\n')) {
    const filePath = line.trim();
    if (filePath === '' || branchPaths.has(filePath) || protectedPaths.has(filePath)) {
      continue;
    }

    run('git', ['restore', '--staged', '--worktree', '--', filePath], { cwd: worktree });
  }
}

/**
 * @param {string} worktree
 * @param {(cmd: string, args: string[], opts?: PublishRunOpts) => { status: number|null, stdout: string, stderr: string }} run
 */
function isDirty(worktree, run) {
  const status = run('git', ['status', '--porcelain'], { cwd: worktree });
  return Boolean((status.stdout || '').trim());
}

/**
 * @param {string} title
 */
function shortSubject(title) {
  const cleaned = String(title).replace(/\s+/g, ' ').trim() || 'dispatch publish';
  return cleaned.slice(0, 72);
}

/**
 * @param {string} text
 * @param {number} [max]
 */
function truncate(text, max = 4000) {
  const value = String(text || '');
  return value.length > max ? `${value.slice(0, max)}\n…` : value;
}

/**
 * @param {string} worktree
 * @param {string} log
 * @returns {PublishResult}
 */
function failPrepush(worktree, log) {
  writePrepushFailure(worktree, log);
  return { status: 'prepush-failed', error: 'prepush failed', prepushLog: log };
}

/**
 * Git pre-push may still surface the local gate when PREPUSH is not skipped.
 * Treat those as fixable prepush failures instead of parking needs_input.
 * @param {string} log
 */
function looksLikePrepushFailure(log) {
  return /jscpd|prepush:|pre-push:/i.test(String(log || ''));
}

/**
 * @param {string} cmd
 * @param {string[]} args
 * @param {PublishRunOpts} [opts]
 */
function defaultRun(cmd, args, opts = {}) {
  const result = spawnSync(cmd, args, {
    cwd: opts.cwd,
    env: opts.env,
    encoding: 'utf8',
    maxBuffer: 20 * 1024 * 1024,
    timeout: opts.timeout ?? 60_000,
  });
  const runError = /** @type {{ code?: string } | undefined} */ (result.error);
  return {
    status: result.status,
    stdout: result.stdout || '',
    stderr: result.stderr || '',
    signal: result.signal,
    timedOut: runError?.code === 'ETIMEDOUT',
  };
}
