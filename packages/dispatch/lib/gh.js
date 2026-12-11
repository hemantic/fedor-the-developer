import fs from 'node:fs';
import path from 'node:path';
import { spawnSync } from 'node:child_process';
import {
  LABEL_APPROVED,
  LABEL_BLOCKED,
  LABEL_CLAIMED,
  LABEL_GO,
  LABEL_DISPATCH_IMPROVE,
  LABEL_LAND,
  LABEL_MQ_DROPPED,
  LABEL_NEEDS_INPUT,
  LABEL_PLAN_REQUIRED,
  LABEL_PLAN,
  LABEL_READY,
  LABEL_RENAMES,
  LABEL_REVIEW,
} from './labels.js';
import { sleepSync } from './lock.js';
import { dispatchHome, ensureDir, ghCommand } from './paths.js';

/** Bump when the label set changes so the next tick recreates labels once. */
export const LABELS_STAMP_VERSION = '5';

/**
 * Transient GitHub / network failures are retried. A 4xx (other than rate
 * limit) is permanent.
 *
 * @param {{ status?: number | null, signal?: string | null, stderr?: string, stdout?: string, errorCode?: string }} result
 */
export function ghFailureIsRetryable(result) {
  if (result.errorCode === 'ETIMEDOUT' || result.signal === 'SIGTERM') {
    return true;
  }
  const text = `${result.stderr || ''}\n${result.stdout || ''}`;
  if (/rate limit|HTTP 429|ETIMEDOUT|ECONNRESET|EAI_AGAIN|ENOTFOUND|timed out/i.test(text)) {
    return true;
  }
  if (/HTTP[/.\s]*5\d\d/.test(text)) {
    return true;
  }
  return false;
}

/**
 * @param {string[]} args
 * `keepStdoutOnFailure` returns the response body instead of throwing when the
 * command fails but still wrote one — GraphQL reports a field-level error that
 * way, alongside usable data.
 *
 * @param {{ cwd?: string, input?: string, timeout?: number, attempts?: number, keepStdoutOnFailure?: boolean, command?: string }} [opts]
 */
export function gh(args, opts = {}) {
  const timeout = opts.timeout ?? 60_000;
  const attempts = opts.attempts ?? 3;
  let last = /** @type {import('node:child_process').SpawnSyncReturns<string> | null} */ (null);
  for (let attempt = 1; attempt <= attempts; attempt++) {
    const bin = opts.command || ghCommand(opts.cwd);
    const result = spawnSync(bin, args, {
      cwd: opts.cwd,
      input: opts.input,
      encoding: 'utf8',
      maxBuffer: 10 * 1024 * 1024,
      timeout,
    });
    if (result.status === 0) {
      return (result.stdout || '').trim();
    }
    last = result;
    const retryable = ghFailureIsRetryable({
      status: result.status,
      signal: result.signal,
      stderr: result.stderr || '',
      stdout: result.stdout || '',
      errorCode: /** @type {NodeJS.ErrnoException | undefined} */ (result.error)?.code,
    });
    if (!retryable || attempt === attempts) {
      break;
    }
    sleepSync(250 * 2 ** (attempt - 1));
  }
  if (opts.keepStdoutOnFailure && (last?.stdout || '').trim()) {
    return (last?.stdout || '').trim();
  }
  const err =
    (last?.stderr || last?.stdout || last?.error?.message || '').trim() ||
    `gh ${args.join(' ')} failed`;
  throw new Error(err);
}

/**
 * @param {string[]} args
 * @param {{ cwd?: string }} [opts]
 */
export function ghJson(args, opts = {}) {
  const out = gh(args, opts);
  if (!out) {
    return null;
  }
  return JSON.parse(out);
}

export function repoSlug(cwd) {
  return gh(['repo', 'view', '--json', 'nameWithOwner', '-q', '.nameWithOwner'], { cwd });
}

/**
 * @param {string} name
 * @param {string} color
 * @param {string} description
 * @param {string} [cwd]
 */
export function ensureLabel(name, color, description, cwd) {
  try {
    gh(['label', 'create', name, '--color', color, '--description', description, '--force'], {
      cwd,
    });
  } catch (err) {
    // --force updates existing; ignore race on create
    if (!String(err.message).includes('already exists')) {
      // Some gh versions error differently; try list
      const listed = gh(['label', 'list', '--json', 'name', '-q', '.[].name'], { cwd });
      if (!listed.split('\n').includes(name)) {
        throw err;
      }
    }
  }
}

function renameLabel(from, to, cwd) {
  try {
    gh(['label', 'edit', from, '--name', to], { cwd });
  } catch (err) {
    const message = String(err.message);
    // Source label is already gone, or the numbered name already exists.
    // GitHub sometimes answers 500 for a missing label; confirm with a direct read.
    if (
      message.includes('404') ||
      message.includes('already_exists') ||
      message.includes('already exists') ||
      (message.includes('HTTP 5') && !labelExists(from, cwd))
    ) {
      return;
    }
    throw err;
  }
}

function labelExists(name, cwd) {
  const result = spawnSync(
    ghCommand(cwd),
    ['label', 'list', '--search', name, '--limit', '50', '--json', 'name', '-q', '.[].name'],
    { cwd, encoding: 'utf8' },
  );
  if (result.status !== 0) {
    return true;
  }
  return (result.stdout || '')
    .split('\n')
    .map((line) => line.trim())
    .includes(name);
}

function deleteLabel(name, cwd) {
  try {
    gh(['label', 'delete', name, '--yes'], { cwd });
  } catch (err) {
    const message = String(err.message);
    if (message.includes('404') || (message.includes('HTTP 5') && !labelExists(name, cwd))) {
      return;
    }
    throw err;
  }
}

export function ensureDispatchLabels(cwd) {
  for (const [from, to] of LABEL_RENAMES) {
    renameLabel(from, to, cwd);
  }
  deleteLabel('fast', cwd);
  ensureLabel(LABEL_GO, '0E8A16', 'Ready for local dispatch', cwd);
  ensureLabel(LABEL_PLAN_REQUIRED, 'F9D0C4', 'Write a plan and wait for approval', cwd);
  ensureLabel(LABEL_APPROVED, 'C2E0C6', 'Plan approved for implementation', cwd);
  ensureLabel(LABEL_CLAIMED, 'FBCA04', 'Slot claimed', cwd);
  ensureLabel(LABEL_PLAN, '5319E7', 'Awaiting plan approval', cwd);
  ensureLabel(LABEL_REVIEW, '1D76DB', 'Pull request open; awaiting merge', cwd);
  ensureLabel(LABEL_READY, '2DA44E', 'Pull request merged; queued for release', cwd);
  ensureLabel(LABEL_NEEDS_INPUT, 'D93F0B', 'Dispatcher is waiting for an operator reply', cwd);
  ensureLabel(LABEL_BLOCKED, 'B60205', 'Dispatcher stopped on an infrastructure error', cwd);
  ensureLabel(LABEL_LAND, '0E8A16', 'Enqueue on the merge queue when Quality is green', cwd);
  ensureLabel(
    LABEL_MQ_DROPPED,
    'D93F0B',
    'Merge queue dropped this issue (conflict or Quality); re-land after fix',
    cwd,
  );
  ensureLabel(
    LABEL_DISPATCH_IMPROVE,
    '5319E7',
    'Dispatch self-improve proposal (review before adding go)',
    cwd,
  );
}

/**
 * Create labels once per stamp version. Later ticks only read the stamp.
 *
 * @param {string} cwd
 */
export function ensureDispatchLabelsOnce(cwd) {
  const dir = dispatchHome(cwd);
  const stamp = path.join(dir, 'labels-version');
  if (fs.existsSync(stamp) && fs.readFileSync(stamp, 'utf8').trim() === LABELS_STAMP_VERSION) {
    return;
  }
  ensureDispatchLabels(cwd);
  ensureDir(dir);
  fs.writeFileSync(stamp, `${LABELS_STAMP_VERSION}\n`);
}

/**
 * @param {number} issue
 * @param {string} body
 * @param {string} [cwd]
 */
export function commentIssue(issue, body, cwd) {
  return gh(['issue', 'comment', String(issue), '--body', body], { cwd });
}

/**
 * @param {number} issue
 * @param {string[]} add
 * @param {string[]} remove
 * @param {string} [cwd]
 */
export function setIssueLabels(issue, add, remove, cwd) {
  if (!add.length && !remove.length) {
    return;
  }
  const args = ['issue', 'edit', String(issue), ...labelEditArgs(add, remove)];
  try {
    gh(args, { cwd });
  } catch (err) {
    // The batch has already spent its retries, so replaying the transition
    // per label during an outage only hammers GitHub — and the fallback
    // swallows every remove failure, which would report a transition that
    // never happened. Retry one by one only for the case the batch cannot
    // handle: a label this repository does not have.
    if (!labelIsMissingError(err?.message)) {
      throw err;
    }
    // One edit covers the whole transition, but a label the repository does
    // not have fails the batch. Fall back to per-label edits, where a bad
    // remove is skipped and only a bad add is fatal.
    setIssueLabelsOneByOne(issue, add, remove, cwd);
  }
}

/**
 * A label name `gh` could not resolve, as opposed to a transport failure.
 *
 * @param {string} [message]
 */
export function labelIsMissingError(message) {
  return /not found|no label|could not resolve|'[^']*' not found/i.test(message || '');
}

/**
 * @param {string[]} add
 * @param {string[]} remove
 * @returns {string[]}
 */
export function labelEditArgs(add, remove) {
  const args = [];
  if (add.length) {
    args.push('--add-label', add.join(','));
  }
  if (remove.length) {
    args.push('--remove-label', remove.join(','));
  }
  return args;
}

/**
 * @param {number} issue
 * @param {string[]} add
 * @param {string[]} remove
 * @param {string} [cwd]
 */
function setIssueLabelsOneByOne(issue, add, remove, cwd) {
  for (const label of remove) {
    try {
      gh(['issue', 'edit', String(issue), '--remove-label', label], { cwd });
    } catch {
      // label may already be absent
    }
  }
  for (const label of add) {
    try {
      gh(['issue', 'edit', String(issue), '--add-label', label], { cwd });
    } catch (err) {
      throw new Error(`Failed to add label ${label} on #${issue}: ${err.message}`);
    }
  }
}
