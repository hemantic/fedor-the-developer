import fs from 'node:fs';
import path from 'node:path';
import { ensureDir, slotDir } from './paths.js';

/** @typedef {'done'|'needs_input'|'no_change'|'blocked'} OutcomeStatus */

/**
 * @typedef {object} Outcome
 * @property {OutcomeStatus} status
 * @property {string} [summary]
 * @property {string} [question]
 * @property {string} at
 */

const STATUSES = new Set(['done', 'needs_input', 'no_change', 'blocked']);

/** Older issue-worker text told agents to write this. It means done. */
const STATUS_ALIASES = { ready_for_publish: 'done' };

/**
 * @param {unknown} status
 * @returns {OutcomeStatus | null}
 */
function normalizeStatus(status) {
  if (typeof status !== 'string') {
    return null;
  }
  if (STATUSES.has(status)) {
    return /** @type {OutcomeStatus} */ (status);
  }
  return STATUS_ALIASES[status] || null;
}

/**
 * @param {string} worktree
 */
export function outcomePath(worktree) {
  return path.join(slotDir(worktree), 'outcome.json');
}

/**
 * @param {string} worktree
 * @returns {Outcome | null}
 */
export function readOutcome(worktree) {
  if (!worktree) {
    return null;
  }
  const file = outcomePath(worktree);
  if (!fs.existsSync(file)) {
    return null;
  }
  try {
    const raw = JSON.parse(fs.readFileSync(file, 'utf8'));
    const status = normalizeStatus(raw?.status);
    if (!status) {
      return null;
    }
    return {
      status,
      summary: typeof raw.summary === 'string' ? raw.summary : undefined,
      question: typeof raw.question === 'string' ? raw.question : undefined,
      at: typeof raw.at === 'string' ? raw.at : new Date(0).toISOString(),
    };
  } catch {
    return null;
  }
}

/**
 * @param {string} worktree
 * @param {Omit<Outcome, 'at'> & { at?: string }} outcome
 */
export function writeOutcome(worktree, outcome) {
  if (!STATUSES.has(outcome.status)) {
    throw new Error(`invalid outcome status: ${outcome.status}`);
  }
  ensureDir(slotDir(worktree));
  const payload = {
    status: outcome.status,
    ...(outcome.summary ? { summary: outcome.summary } : {}),
    ...(outcome.question ? { question: outcome.question } : {}),
    at: outcome.at || new Date().toISOString(),
  };
  const file = outcomePath(worktree);
  const tmp = `${file}.tmp-${process.pid}`;
  fs.writeFileSync(tmp, `${JSON.stringify(payload, null, 2)}\n`);
  fs.renameSync(tmp, file);
  return payload;
}

/**
 * @param {string} worktree
 */
export function clearOutcome(worktree) {
  if (!worktree) {
    return;
  }
  const file = outcomePath(worktree);
  if (fs.existsSync(file)) {
    fs.unlinkSync(file);
  }
}
