import fs from 'node:fs';
import path from 'node:path';
import { spawnSync } from 'node:child_process';
import { INTAKE_LABELS } from './labels.js';
import { ghCommand } from '../../dispatch/lib/paths.js';
import { ensureDir, intakeHome } from './paths.js';

/** Bump when the intake label set changes. */
export const LABELS_STAMP_VERSION = '1';

/**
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

function sleepSync(ms) {
  if (ms <= 0) {
    return;
  }
  const view = new Int32Array(new SharedArrayBuffer(4));
  Atomics.wait(view, 0, 0, ms);
}

/**
 * @param {string[]} args
 * @param {{ cwd?: string, input?: string, timeout?: number, attempts?: number, command?: string }} [opts]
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
    if (!String(err.message).includes('already exists')) {
      const listed = gh(['label', 'list', '--json', 'name', '-q', '.[].name'], { cwd });
      if (!listed.split('\n').includes(name)) {
        throw err;
      }
    }
  }
}

/**
 * @param {string} [cwd]
 */
export function ensureIntakeLabels(cwd) {
  for (const label of INTAKE_LABELS) {
    ensureLabel(label.name, label.color, label.description, cwd);
  }
}

/**
 * @param {string} cwd
 */
export function ensureIntakeLabelsOnce(cwd) {
  const dir = intakeHome(cwd);
  const stamp = path.join(dir, 'labels-version');
  if (fs.existsSync(stamp) && fs.readFileSync(stamp, 'utf8').trim() === LABELS_STAMP_VERSION) {
    return;
  }
  ensureIntakeLabels(cwd);
  ensureDir(dir);
  fs.writeFileSync(stamp, `${LABELS_STAMP_VERSION}\n`);
}

/**
 * @param {number} issue
 * @param {string} body
 * @param {string} [cwd]
 * @returns {{ id: number, url?: string } | null}
 */
export function commentIssue(issue, body, cwd) {
  const out = gh(
    ['api', `repos/{owner}/{repo}/issues/${issue}/comments`, '--method', 'POST', '--input', '-'],
    { cwd, input: JSON.stringify({ body }) },
  );
  if (!out) {
    return null;
  }
  try {
    const parsed = JSON.parse(out);
    return { id: Number(parsed.id), url: parsed.html_url || parsed.url };
  } catch {
    return null;
  }
}

/**
 * Replace the body of an existing issue comment (dedupe of "signal seen again").
 *
 * @param {number} commentId
 * @param {string} body
 * @param {string} [cwd]
 */
export function updateIssueComment(commentId, body, cwd) {
  gh(
    [
      'api',
      `repos/{owner}/{repo}/issues/comments/${commentId}`,
      '--method',
      'PATCH',
      '--input',
      '-',
    ],
    {
      cwd,
      input: JSON.stringify({ body }),
    },
  );
}

/**
 * @param {number} issue
 * @param {string[]} add
 * @param {string[]} remove
 * @param {string} [cwd]
 */
export function setIssueLabels(issue, add, remove, cwd) {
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

/**
 * @param {string} title
 * @param {string} body
 * @param {string[]} labels
 * @param {string} [cwd]
 * @returns {number}
 */
export function createIssue(title, body, labels, cwd) {
  const args = ['issue', 'create', '--title', title, '--body', body];
  for (const label of labels) {
    args.push('--label', label);
  }
  const url = gh(args, { cwd });
  const match = url.match(/\/issues\/(\d+)/);
  if (!match) {
    throw new Error(`Could not parse issue number from: ${url}`);
  }
  return Number(match[1]);
}
