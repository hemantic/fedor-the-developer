import { execFileSync, spawnSync } from 'node:child_process';
import fs from 'node:fs';
import path from 'node:path';
import { finishSlot } from './cleanup.js';
import { DISPATCH_BOT_MARKER } from './comments.js';
import { commentIssue, gh, ghJson, setIssueLabels } from './gh.js';
import {
  analyzeMergeQueueFailure,
  attemptFormatRepair,
  looksFormatFailure,
  writeMergeQueueFailureBrief,
} from './mq-failure.js';
import { spawnMergeQueueSupervisor, tickMergeQueueSupervisor } from './mq-supervisor.js';
import { LABEL_LAND } from './labels.js';
import { withLockAt } from './lock.js';
import { daemonLogPath, dispatchHome, ensureDir, lockPath, worktreesBase } from './paths.js';
import { qualityGateState } from './pr-gate.js';
import { findSlot, loadRegistry, saveRegistry, upsertSlot } from './registry.js';
import { isHollowWorktree, setupWorktree } from './worktree.js';

export const MERGE_QUEUE_BRANCH = 'merge-queue';
export const QUALITY_WORKFLOW = 'Quality';
export const RELEASE_WORKFLOW = 'release.yml';

/** Quiet window after the last `/land` before a train may start (or a release fire). */
export function landQuietMs() {
  const n = Number.parseInt(process.env.DISPATCH_LAND_QUIET_MS ?? '180000', 10);
  return Number.isFinite(n) && n >= 0 ? n : 180_000;
}

/** Cap on how long the oldest queued item may wait for more `/land`s. */
export function landMaxHoldMs() {
  const n = Number.parseInt(process.env.DISPATCH_LAND_MAX_HOLD_MS ?? '1200000', 10);
  return Number.isFinite(n) && n >= 0 ? n : 1_200_000;
}

/** Release the proven tip while the queue stays busy longer than this (default 3h). */
export function landReleaseHoldMs() {
  const n = Number.parseInt(process.env.DISPATCH_LAND_RELEASE_HOLD_MS ?? '10800000', 10);
  return Number.isFinite(n) && n >= 0 ? n : 10_800_000;
}

/**
 * @typedef {'queued'|'building'|'testing'|'done'|'failed'|'conflict'} QueueItemStatus
 *
 * @typedef {object} QueueItem
 * @property {number} issue
 * @property {number|null} [pr]
 * @property {string} branch
 * @property {string} enqueuedAt
 * @property {QueueItemStatus} status
 * @property {string} [error]
 *
 * @typedef {object} ActiveBatch
 * @property {string} candidateSha
 * @property {string[]} branches
 * @property {number[]} issues
 * @property {string} startedAt
 * @property {number} attempt
 * @property {'batch'|'serial'} [mode]
 * @property {number|null} [qualityRunId]
 * @property {'infra'|'inherited'|'own'|null} [failureClass]
 * @property {string[]} [failedChecks]
 * @property {boolean} [formatRepairAttempted]
 * @property {boolean} [formatRepairHadDiff]
 * @property {number|null} [handledFailureRunId]
 *
 * @typedef {object} TrainSupervisorState
 * @property {'running'|'failed'|'blocked'|'needs_input'} status
 * @property {string} candidateSha
 * @property {string|null} [mainSha]
 * @property {number|null} [qualityRunId]
 * @property {number[]} issues
 * @property {string} [startedAt]
 * @property {number} [pid]
 * @property {boolean} [shared]
 * @property {string} [failureSummary]
 *
 * @typedef {object} MainGuard
 * @property {string|null} expectedSha
 * @property {boolean} pausedClaiming
 * @property {string|null} reason
 * @property {string|null} workflowDispatchedSha
 * @property {'absent'|'pending'|'failed'|'green'|null} qualityGate
 *
 * @typedef {object} ReleaseState
 * @property {string|null} requestedSha
 * @property {string|null} [requestedAt]
 *
 * @typedef {object} MergeQueue
 * @property {QueueItem[]} items
 * @property {ActiveBatch|null} active
 * @property {MainGuard} mainGuard
 * @property {string|null} [lastEnqueueAt]
 * @property {string|null} [provenSha]
 * @property {ReleaseState} [release]
 * @property {string|null} [queueNonEmptySince] Busy stretch start (reset after each Release request).
 * @property {number|null} [nextBatchSize] Cap for the next train after a bisect.
 * @property {TrainSupervisorState|null} [trainSupervisor]
 */

/**
 * @returns {MergeQueue}
 */
export function emptyQueue() {
  return {
    items: [],
    active: null,
    mainGuard: {
      expectedSha: null,
      pausedClaiming: false,
      reason: null,
      workflowDispatchedSha: null,
      qualityGate: null,
    },
    lastEnqueueAt: null,
    provenSha: null,
    release: {
      requestedSha: null,
      requestedAt: null,
    },
    queueNonEmptySince: null,
    nextBatchSize: null,
    trainSupervisor: null,
  };
}

/**
 * @param {unknown} raw
 * @returns {MergeQueue}
 */
export function parseQueue(raw) {
  const base = emptyQueue();
  if (!raw || typeof raw !== 'object') {
    return base;
  }
  const data = /** @type {Record<string, any>} */ (raw);
  base.items = Array.isArray(data.items)
    ? data.items
        .filter((item) => item && Number.isInteger(Number(item.issue)) && item.branch)
        .map((item) => ({
          issue: Number(item.issue),
          pr: item.pr == null ? null : Number(item.pr),
          branch: String(item.branch),
          enqueuedAt: String(item.enqueuedAt || new Date().toISOString()),
          status: normalizeItemStatus(item.status),
          error: item.error ? String(item.error) : undefined,
        }))
    : [];
  base.active = normalizeActive(data.active);
  base.mainGuard = {
    expectedSha: data.mainGuard?.expectedSha ? String(data.mainGuard.expectedSha) : null,
    pausedClaiming: Boolean(data.mainGuard?.pausedClaiming),
    reason: data.mainGuard?.reason ? String(data.mainGuard.reason) : null,
    workflowDispatchedSha: data.mainGuard?.workflowDispatchedSha
      ? String(data.mainGuard.workflowDispatchedSha)
      : null,
    qualityGate: normalizeQualityGate(data.mainGuard?.qualityGate),
  };
  base.lastEnqueueAt = data.lastEnqueueAt ? String(data.lastEnqueueAt) : null;
  base.provenSha = data.provenSha ? String(data.provenSha) : null;
  base.release = {
    requestedSha: data.release?.requestedSha ? String(data.release.requestedSha) : null,
    requestedAt: data.release?.requestedAt ? String(data.release.requestedAt) : null,
  };
  base.queueNonEmptySince = data.queueNonEmptySince ? String(data.queueNonEmptySince) : null;
  const nextSize = Number(data.nextBatchSize);
  base.nextBatchSize = Number.isInteger(nextSize) && nextSize > 0 ? nextSize : null;
  base.trainSupervisor = normalizeTrainSupervisor(data.trainSupervisor);
  return base;
}

/**
 * @param {unknown} raw
 * @returns {TrainSupervisorState|null}
 */
function normalizeTrainSupervisor(raw) {
  if (!raw || typeof raw !== 'object') {
    return null;
  }
  const row = /** @type {Record<string, any>} */ (raw);
  const status = String(row.status || '');
  if (!status) {
    return null;
  }
  return {
    status: /** @type {TrainSupervisorState['status']} */ (status),
    candidateSha: String(row.candidateSha || ''),
    mainSha: row.mainSha ? String(row.mainSha) : null,
    qualityRunId: row.qualityRunId == null ? null : Number(row.qualityRunId),
    issues: Array.isArray(row.issues) ? row.issues.map(Number).filter(Number.isInteger) : [],
    startedAt: row.startedAt ? String(row.startedAt) : undefined,
    pid: row.pid == null ? undefined : Number(row.pid),
    shared: Boolean(row.shared),
    failureSummary: row.failureSummary ? String(row.failureSummary) : undefined,
  };
}

/**
 * @param {unknown} status
 * @returns {QueueItemStatus}
 */
/**
 * @param {unknown} value
 * @returns {'absent'|'pending'|'failed'|'green'|null}
 */
function normalizeQualityGate(value) {
  if (value === 'absent' || value === 'pending' || value === 'failed' || value === 'green') {
    return value;
  }
  return null;
}

function normalizeItemStatus(status) {
  const value = String(status || 'queued');
  if (
    value === 'queued' ||
    value === 'building' ||
    value === 'testing' ||
    value === 'done' ||
    value === 'failed' ||
    value === 'conflict'
  ) {
    return value;
  }
  return 'queued';
}

/**
 * @param {unknown} active
 * @returns {ActiveBatch|null}
 */
function normalizeActive(active) {
  if (!active || typeof active !== 'object') {
    return null;
  }
  const row = /** @type {Record<string, any>} */ (active);
  if (!row.candidateSha || !Array.isArray(row.branches)) {
    return null;
  }
  return {
    candidateSha: String(row.candidateSha),
    branches: row.branches.map(String),
    issues: Array.isArray(row.issues) ? row.issues.map(Number).filter(Number.isInteger) : [],
    startedAt: String(row.startedAt || new Date().toISOString()),
    attempt: Number(row.attempt) || 1,
    mode: row.mode === 'serial' ? 'serial' : 'batch',
    qualityRunId: row.qualityRunId == null ? null : Number(row.qualityRunId),
    failureClass:
      row.failureClass === 'infra' || row.failureClass === 'inherited' || row.failureClass === 'own'
        ? row.failureClass
        : null,
    failedChecks: Array.isArray(row.failedChecks) ? row.failedChecks.map(String) : [],
    formatRepairAttempted: Boolean(row.formatRepairAttempted),
    formatRepairHadDiff: Boolean(row.formatRepairHadDiff),
    handledFailureRunId: row.handledFailureRunId == null ? null : Number(row.handledFailureRunId),
  };
}

/**
 * Queued items in enqueue order. Terminal statuses are excluded.
 *
 * @param {QueueItem[]} items
 * @returns {QueueItem[]}
 */
export function queuedItems(items) {
  return (items || []).filter((item) => item.status === 'queued');
}

/**
 * @param {MergeQueue|undefined|null} queue
 * @returns {boolean}
 */
export function hasPendingQueueItems(queue) {
  return (queue?.items || []).some(
    (item) => item.status === 'queued' || item.status === 'building' || item.status === 'testing',
  );
}

/**
 * @param {MergeQueue|undefined|null} queue
 * @returns {boolean}
 */
export function isMergeQueueNonEmpty(queue) {
  return Boolean(queue?.active) || hasPendingQueueItems(queue);
}

/**
 * Start or clear the busy-since timestamp when the queue gains or loses work.
 *
 * @param {MergeQueue} queue
 * @param {{ now?: number }} [opts]
 */
export function refreshQueueNonEmptySince(queue, opts = {}) {
  if (!queue) {
    return;
  }
  const now = opts.now ?? Date.now();
  if (!isMergeQueueNonEmpty(queue)) {
    queue.queueNonEmptySince = null;
    return;
  }
  if (queue.queueNonEmptySince) {
    return;
  }
  let sinceMs = now;
  const pending = (queue.items || []).filter(
    (item) => item.status === 'queued' || item.status === 'building' || item.status === 'testing',
  );
  if (pending.length) {
    sinceMs = Math.min(...pending.map((item) => Date.parse(item.enqueuedAt) || now));
  } else if (queue.active?.startedAt) {
    sinceMs = Date.parse(queue.active.startedAt) || now;
  }
  queue.queueNonEmptySince = new Date(sinceMs).toISOString();
}

/**
 * Pick the next batch to merge. Optional maxSize caps the train.
 *
 * @param {QueueItem[]} items
 * @param {{ maxSize?: number }} [opts]
 * @returns {QueueItem[]}
 */
export function selectBatch(items, opts = {}) {
  const queued = queuedItems(items);
  if (!queued.length) {
    return [];
  }
  const maxSize = opts.maxSize && opts.maxSize > 0 ? opts.maxSize : queued.length;
  return queued.slice(0, maxSize);
}

/**
 * Split a failing multi-item batch for sequential isolation (first half / rest).
 *
 * @param {QueueItem[]} items
 * @returns {{ left: QueueItem[], right: QueueItem[] }}
 */
export function splitBatch(items) {
  const list = items || [];
  if (list.length <= 1) {
    return { left: list.slice(), right: [] };
  }
  const mid = Math.ceil(list.length / 2);
  return { left: list.slice(0, mid), right: list.slice(mid) };
}

/**
 * Whether the queue may start a new merge-queue train now.
 *
 * @param {MergeQueue} queue
 * @param {{ now?: number, quietMs?: number, maxHoldMs?: number }} [opts]
 * @returns {boolean}
 */
export function shouldStartBatch(queue, opts = {}) {
  if (!queue || queue.active) {
    return false;
  }
  if (queue.mainGuard?.pausedClaiming) {
    return false;
  }
  if (queue.trainSupervisor?.status === 'running') {
    return false;
  }
  const queued = queuedItems(queue.items);
  if (!queued.length) {
    return false;
  }
  const now = opts.now ?? Date.now();
  const quietMs = opts.quietMs ?? landQuietMs();
  const maxHoldMs = opts.maxHoldMs ?? landMaxHoldMs();
  const oldestMs = Math.min(...queued.map((item) => Date.parse(item.enqueuedAt) || now));
  const lastEnqueueMs = queue.lastEnqueueAt
    ? Date.parse(queue.lastEnqueueAt) || oldestMs
    : oldestMs;
  if (now - lastEnqueueMs >= quietMs) {
    return true;
  }
  if (now - oldestMs >= maxHoldMs) {
    return true;
  }
  return false;
}

/**
 * Shared Release gates (proven tip, main-guard, dedupe by SHA).
 *
 * @param {MergeQueue} queue
 * @returns {boolean}
 */
function releaseTipEligible(queue) {
  const proven = queue.provenSha;
  if (!proven) {
    return false;
  }
  if (queue.release?.requestedSha === proven) {
    return false;
  }
  if (queue.mainGuard?.expectedSha && queue.mainGuard.expectedSha !== proven) {
    return false;
  }
  return true;
}

/**
 * Whether the dispatcher should request one Release for the proven tip.
 *
 * @param {MergeQueue} queue
 * @param {{ now?: number, quietMs?: number, releaseHoldMs?: number }} [opts]
 * @returns {boolean}
 */
export function shouldRequestRelease(queue, opts = {}) {
  if (!queue || queue.active) {
    return false;
  }
  if (queue.mainGuard?.pausedClaiming) {
    return false;
  }
  if (!releaseTipEligible(queue)) {
    return false;
  }
  const now = opts.now ?? Date.now();
  const pending = hasPendingQueueItems(queue);
  if (pending) {
    const releaseHoldMs = opts.releaseHoldMs ?? landReleaseHoldMs();
    const sinceMs = queue.queueNonEmptySince ? Date.parse(queue.queueNonEmptySince) : NaN;
    if (!Number.isFinite(sinceMs) || now - sinceMs < releaseHoldMs) {
      return false;
    }
    return true;
  }
  const quietMs = opts.quietMs ?? landQuietMs();
  if (queue.lastEnqueueAt) {
    const lastEnqueueMs = Date.parse(queue.lastEnqueueAt);
    if (Number.isFinite(lastEnqueueMs) && now - lastEnqueueMs < quietMs) {
      return false;
    }
  }
  return true;
}

/**
 * @param {string} [root]
 */
export function mergeQueuePath(root) {
  return path.join(dispatchHome(root), 'merge-queue.json');
}

/**
 * @param {string} [root]
 */
export function mergeQueueWorktree(root) {
  return path.join(worktreesBase(root), '.merge-queue');
}

/**
 * @param {string} root
 * @returns {MergeQueue}
 */
export function listQueue(root) {
  return loadQueue(root);
}

/**
 * @param {string} root
 * @returns {MergeQueue}
 */
export function loadQueue(root) {
  const file = mergeQueuePath(root);
  if (!fs.existsSync(file)) {
    return emptyQueue();
  }
  try {
    return parseQueue(JSON.parse(fs.readFileSync(file, 'utf8')));
  } catch {
    return emptyQueue();
  }
}

/**
 * @param {string} root
 * @param {MergeQueue} queue
 */
export function saveQueue(root, queue) {
  const file = mergeQueuePath(root);
  ensureDir(path.dirname(file));
  fs.writeFileSync(file, `${JSON.stringify(queue, null, 2)}\n`);
}

/**
 * Enqueue a land request. Takes the dispatch lock.
 *
 * @param {{ root: string, issue?: number, branch?: string, prNumber?: number }} opts
 */
export async function enqueueLand(opts) {
  return withLockAt(lockPath(opts.root), () => enqueueLandUnlocked(opts.root, opts), {
    waitMs: 60_000,
  });
}

/**
 * Caller already holds the dispatch lock (tick / nested intake paths).
 *
 * @param {string} root
 * @param {{ issue?: number, branch?: string, prNumber?: number }} opts
 */
export function enqueueLandUnlocked(root, opts) {
  const resolved = resolveLandTarget(root, opts);
  const queue = loadQueue(root);
  clearMergeQueueDrop(root, resolved.issue);
  const existing = queue.items.find(
    (item) =>
      item.issue === resolved.issue &&
      (item.status === 'queued' || item.status === 'building' || item.status === 'testing'),
  );
  if (existing) {
    if (resolved.pr && !existing.pr) {
      existing.pr = resolved.pr;
    }
    saveQueue(root, queue);
    markSlotLanding(root, resolved.issue, resolved.branch);
    return { enqueued: false, item: existing, queue };
  }

  /** @type {QueueItem} */
  const item = {
    issue: resolved.issue,
    pr: resolved.pr,
    branch: resolved.branch,
    enqueuedAt: new Date().toISOString(),
    status: 'queued',
  };
  queue.items.push(item);
  queue.lastEnqueueAt = item.enqueuedAt;
  refreshQueueNonEmptySince(queue);
  saveQueue(root, queue);
  markSlotLanding(root, resolved.issue, resolved.branch);
  return { enqueued: true, item, queue };
}

/**
 * @param {string} root
 * @param {{ issue?: number, branch?: string, prNumber?: number }} opts
 */
function resolveLandTarget(root, opts) {
  if (opts.prNumber) {
    const view = ghJson(
      ['pr', 'view', String(opts.prNumber), '--json', 'number,headRefName,state'],
      { cwd: root },
    );
    if (!view?.headRefName) {
      throw new Error(`Pull request #${opts.prNumber} not found`);
    }
    const issue = opts.issue || issueFromBranch(view.headRefName) || 0;
    if (!issue) {
      throw new Error(
        `Could not derive issue number from PR #${opts.prNumber} (${view.headRefName})`,
      );
    }
    return { issue, branch: view.headRefName, pr: Number(view.number) };
  }

  if (opts.branch) {
    const issue = opts.issue || issueFromBranch(opts.branch);
    if (!issue) {
      throw new Error(`Could not derive issue number from branch ${opts.branch}`);
    }
    const pr = findOpenPrNumber(root, opts.branch);
    return { issue, branch: opts.branch, pr };
  }

  if (!opts.issue) {
    throw new Error('land needs an issue, --branch, or --pr');
  }

  const registry = loadRegistry(root);
  const slot = findSlot(registry, opts.issue);
  let branch = slot?.branch;
  if (!branch) {
    const prs = ghJson(
      ['pr', 'list', '--state', 'open', '--json', 'number,headRefName', '--limit', '50'],
      { cwd: root },
    );
    const match = (prs || []).find((pr) => {
      const head = String(pr.headRefName || '');
      return head === `${opts.issue}-` || head.startsWith(`${opts.issue}-`);
    });
    branch = match?.headRefName;
  }
  if (!branch) {
    throw new Error(`No branch found for #${opts.issue}`);
  }
  const pr = findOpenPrNumber(root, branch);
  return { issue: opts.issue, branch, pr };
}

/**
 * @param {string} branch
 * @returns {number|null}
 */
export function issueFromBranch(branch) {
  const name = String(branch || '');
  if (/^\d{4}-\d{2}-\d{2}-/.test(name)) {
    return null;
  }
  const match = name.match(/^(\d+)-/);
  return match ? Number(match[1]) : null;
}

/**
 * @param {string} output
 */
export function isNonFastForward(output) {
  const text = String(output || '');
  if (/non-fast-forward/i.test(text)) {
    return true;
  }
  return /Updates were rejected because the tip of your current branch is behind/i.test(text);
}

/**
 * @param {string} root
 * @param {string} branch
 * @returns {number|null}
 */
function findOpenPrNumber(root, branch) {
  try {
    const prs = ghJson(
      ['pr', 'list', '--head', branch, '--state', 'open', '--json', 'number', '--limit', '5'],
      { cwd: root },
    );
    return Array.isArray(prs) && prs[0]?.number ? Number(prs[0].number) : null;
  } catch {
    return null;
  }
}

/**
 * @param {string} root
 * @param {number} issue
 * @param {string} branch
 */
function markSlotLanding(root, issue, branch) {
  const registry = loadRegistry(root);
  const slot = findSlot(registry, issue);
  if (slot) {
    slot.phase = 'landing';
    if (branch) {
      slot.branch = branch;
    }
    upsertSlot(registry, slot);
    saveRegistry(registry, root);
  }
}

/**
 * Advance the merge queue one step. Caller holds the dispatch lock.
 *
 * @param {string} root
 * @param {import('./registry.js').Registry} registry
 */
export async function tickMergeQueue(root, registry) {
  const queue = loadQueue(root);
  refreshQueueNonEmptySince(queue);
  const summary = {
    mainGuard: queue.mainGuard,
    started: false,
    polled: false,
    landed: /** @type {number[]} */ ([]),
    failed: /** @type {number[]} */ ([]),
    conflicts: /** @type {number[]} */ ([]),
    errors: /** @type {string[]} */ ([]),
    releaseRequested: /** @type {string|null} */ (null),
  };

  try {
    const guardDecision = await refreshMainGuard(root, queue);
    if (guardDecision.adopted) {
      summary.mainGuardAdopted = true;
    }
    if (guardDecision.qualityGate === 'green' && !guardDecision.pausedClaiming) {
      summary.mainGuardQualityGreen = true;
    }
  } catch (err) {
    summary.errors.push(`main-guard: ${err.message || err}`);
    appendDaemonLog(root, `merge-queue main-guard error: ${err.message || err}`);
  }

  try {
    const tooling = ensureMergeQueueTooling(root);
    if (tooling.ranSetup || tooling.repairedHollow) {
      summary.mergeQueueTooling = tooling;
    }
  } catch (err) {
    summary.errors.push(`tooling: ${err.message || err}`);
  }

  if (queue.active) {
    let stale = { cleared: false, issues: /** @type {number[]} */ ([]) };
    try {
      stale = await clearStaleActiveBatch(root, registry, queue);
    } catch (err) {
      summary.errors.push(`stale-active: ${err.message || err}`);
    }
    if (stale.cleared) {
      summary.staleCleared = stale.issues;
      summary.landed.push(...stale.issues);
      summary.mainGuard = queue.mainGuard;
      saveQueue(root, queue);
      return summary;
    }
    summary.polled = true;
    try {
      tickMergeQueueSupervisor(root, queue, queue.active, summary, appendDaemonLog);
      await pollActiveBatch(root, registry, queue, summary);
    } catch (err) {
      summary.errors.push(`poll: ${err.message || err}`);
    }
    tickMergeQueueSupervisor(root, queue, queue.active, summary, appendDaemonLog);
    saveQueue(root, queue);
    summary.mainGuard = queue.mainGuard;
    return summary;
  }

  // Adopt landing-phase slots that are not yet queued (decide → landing).
  for (const slot of registry.slots) {
    if (slot.phase !== 'landing') {
      continue;
    }
    const pending = queue.items.find(
      (item) =>
        item.issue === slot.issue &&
        (item.status === 'queued' || item.status === 'building' || item.status === 'testing'),
    );
    if (!pending) {
      try {
        enqueueLandUnlocked(root, { issue: slot.issue, branch: slot.branch });
        Object.assign(queue, loadQueue(root));
      } catch (err) {
        summary.errors.push(`#${slot.issue} enqueue: ${err.message || err}`);
      }
    }
  }

  if (shouldStartBatch(queue)) {
    const maxSize = queue.nextBatchSize || undefined;
    const batch = selectBatch(queue.items, { maxSize });
    if (batch.length) {
      summary.started = true;
      try {
        await startBatch(root, registry, queue, batch, summary);
        if (queue.active) {
          queue.nextBatchSize = null;
        }
      } catch (err) {
        summary.errors.push(`build: ${err.message || err}`);
        for (const item of batch) {
          if (item.status === 'building' || item.status === 'testing') {
            item.status = 'queued';
          }
        }
        queue.active = null;
      }
    }
  } else if (shouldRequestRelease(queue)) {
    try {
      requestRelease(root, queue, summary);
    } catch (err) {
      summary.errors.push(`release: ${err.message || err}`);
    }
  }

  saveQueue(root, queue);
  summary.mainGuard = queue.mainGuard;
  return summary;
}

/**
 * Decide whether an unexpected `origin/main` SHA is adopted, left paused, or
 * given a single Quality `workflow_dispatch`. Failed Quality never adopts.
 *
 * @param {{
 *   expectedSha?: string|null,
 *   remoteSha?: string|null,
 *   pausedClaiming?: boolean,
 *   reason?: string|null,
 *   workflowDispatchedSha?: string|null,
 *   gate?: 'absent'|'pending'|'failed'|'green'|null,
 * }} input
 */
export function decideMainGuard(input) {
  const remoteSha = input.remoteSha || '';
  const expectedSha = input.expectedSha || null;
  const workflowDispatchedSha = input.workflowDispatchedSha || null;
  const reason = input.reason || null;
  const pausedClaiming = Boolean(input.pausedClaiming);
  const gate = input.gate || 'absent';

  if (!remoteSha) {
    return {
      expectedSha,
      pausedClaiming,
      reason,
      workflowDispatchedSha,
      qualityGate: normalizeQualityGate(input.gate) || null,
      dispatch: false,
      adopted: false,
      pending: false,
    };
  }
  if (!expectedSha || expectedSha === remoteSha) {
    return {
      expectedSha: remoteSha,
      pausedClaiming: false,
      reason: null,
      workflowDispatchedSha: null,
      qualityGate: null,
      dispatch: false,
      adopted: !expectedSha || pausedClaiming,
      pending: false,
    };
  }

  const shortRemote = remoteSha.slice(0, 7);
  const shortExpected = expectedSha.slice(0, 7);
  if (gate === 'green') {
    return {
      expectedSha: remoteSha,
      pausedClaiming: false,
      reason: null,
      workflowDispatchedSha: null,
      qualityGate: /** @type {'green'} */ ('green'),
      dispatch: false,
      adopted: true,
      pending: false,
    };
  }
  if (gate === 'failed') {
    return {
      expectedSha,
      pausedClaiming: true,
      reason: `main at ${shortRemote} failed Quality; claiming paused until needs_input`,
      workflowDispatchedSha: remoteSha,
      qualityGate: /** @type {'failed'} */ ('failed'),
      dispatch: false,
      adopted: false,
      pending: false,
    };
  }

  const dispatch = gate === 'absent' && workflowDispatchedSha !== remoteSha;
  return {
    expectedSha,
    pausedClaiming: true,
    reason: `main moved to ${shortRemote} without merge queue (expected ${shortExpected})`,
    // Only an actual dispatch consumes the one-shot for this SHA. A pending
    // push-triggered run must not, so a later cancelled run can still be
    // replaced once.
    workflowDispatchedSha: dispatch ? remoteSha : workflowDispatchedSha,
    qualityGate:
      gate === 'pending'
        ? /** @type {'pending'} */ ('pending')
        : /** @type {'absent'} */ ('absent'),
    dispatch,
    adopted: false,
    pending: gate === 'pending',
  };
}

/**
 * @param {string} root
 * @param {MergeQueue} queue
 * @param {{
 *   remoteMainSha?: (root: string) => string|null,
 *   fetchQualityRun?: (root: string, sha: string, branch: string) => { status?: string|null, conclusion?: string|null }|null,
 *   dispatchWorkflow?: (root: string) => void,
 * }} [deps]
 */
export async function refreshMainGuard(root, queue, deps = {}) {
  const remoteSha = deps.remoteMainSha ? deps.remoteMainSha(root) : remoteMainSha(root);
  if (!remoteSha) {
    return decideMainGuard({ expectedSha: queue.mainGuard.expectedSha, remoteSha: null });
  }
  /** @type {'absent'|'pending'|'failed'|'green'} */
  let gate = 'absent';
  if (queue.mainGuard.expectedSha && queue.mainGuard.expectedSha !== remoteSha) {
    const fetchRun = deps.fetchQualityRun || fetchQualityRun;
    const run = fetchRun(root, remoteSha, 'main');
    gate = qualityGateForRun(run);
  }
  const previousReason = queue.mainGuard.reason;
  const decision = decideMainGuard({
    expectedSha: queue.mainGuard.expectedSha,
    remoteSha,
    pausedClaiming: queue.mainGuard.pausedClaiming,
    reason: queue.mainGuard.reason,
    workflowDispatchedSha: queue.mainGuard.workflowDispatchedSha,
    gate,
  });
  const changed =
    decision.expectedSha !== queue.mainGuard.expectedSha ||
    decision.pausedClaiming !== queue.mainGuard.pausedClaiming ||
    decision.reason !== queue.mainGuard.reason ||
    (decision.workflowDispatchedSha || null) !== (queue.mainGuard.workflowDispatchedSha || null) ||
    (decision.qualityGate || null) !== (queue.mainGuard.qualityGate || null);

  queue.mainGuard.expectedSha = decision.expectedSha;
  queue.mainGuard.pausedClaiming = decision.pausedClaiming;
  queue.mainGuard.reason = decision.reason;
  queue.mainGuard.workflowDispatchedSha = decision.workflowDispatchedSha;
  queue.mainGuard.qualityGate = decision.qualityGate;

  if (decision.pausedClaiming && decision.reason && decision.reason !== previousReason) {
    appendDaemonLog(root, `merge-queue: ${decision.reason}`);
  }
  if (decision.adopted && decision.qualityGate === 'green') {
    queue.provenSha = remoteSha;
    appendDaemonLog(
      root,
      `merge-queue: adopted unexpected main ${remoteSha.slice(0, 7)} after green Quality`,
    );
  }
  // Persist the dispatched SHA before the API call so a crash cannot re-fire
  // workflow_dispatch on the next tick for the same unexpected main.
  if (changed) {
    saveQueue(root, queue);
  }
  if (decision.dispatch) {
    const dispatch = deps.dispatchWorkflow || dispatchQualityOnMain;
    try {
      dispatch(root);
    } catch {
      // workflow_dispatch may be missing; the recorded SHA still blocks a retry.
    }
  }
  return decision;
}

/**
 * @param {string} root
 */
function dispatchQualityOnMain(root) {
  gh(['workflow', 'run', QUALITY_WORKFLOW, '--ref', 'main'], { cwd: root, timeout: 60_000 });
}

/**
 * In-flight Quality is pending. A cancelled run is not a verdict. Completed
 * success or failure goes through the shared gate helper.
 *
 * @param {{ status?: string|null, conclusion?: string|null }|null|undefined} run
 * @returns {'absent'|'pending'|'failed'|'green'}
 */
function qualityGateForRun(run) {
  if (!run) {
    return 'absent';
  }
  const status = String(run.status || '').toLowerCase();
  const conclusion = String(run.conclusion || '').toLowerCase();
  if (status === 'completed' && conclusion === 'cancelled') {
    return 'absent';
  }
  if (
    status === 'in_progress' ||
    status === 'queued' ||
    status === 'pending' ||
    status === 'waiting' ||
    status === 'requested'
  ) {
    return 'pending';
  }
  const gate = qualityGateState([], {
    runStatus: run.status || null,
    runConclusion: run.conclusion || null,
  });
  if (gate === 'green' || gate === 'failed' || gate === 'pending') {
    return gate;
  }
  return 'absent';
}

/**
 * @param {string} root
 * @returns {string|null}
 */
function remoteMainSha(root) {
  try {
    const out = execFileSync('git', ['ls-remote', 'origin', 'refs/heads/main'], {
      cwd: root,
      encoding: 'utf8',
      timeout: 60_000,
    }).trim();
    const sha = out.split(/\s+/)[0];
    return sha || null;
  } catch {
    return null;
  }
}

/**
 * @param {string} root
 * @param {import('./registry.js').Registry} registry
 * @param {MergeQueue} queue
 * @param {QueueItem[]} batch
 * @param {Record<string, any>} summary
 */
async function startBatch(root, registry, queue, batch, summary) {
  for (const item of batch) {
    item.status = 'building';
  }
  saveQueue(root, queue);

  ensureMergeQueueTooling(root);
  const worktree = ensureMergeQueueWorktree(root);
  git(worktree, ['fetch', 'origin']);
  resetMergeQueueBranch(worktree);

  /** @type {QueueItem[]} */
  const merged = [];
  for (const item of batch) {
    const result = mergeBranchIntoQueue(worktree, item);
    if (result.ok) {
      item.status = 'testing';
      merged.push(item);
    } else {
      item.status = 'conflict';
      item.error = result.error;
      summary.conflicts.push(item.issue);
      handleConflict(root, registry, item);
    }
  }

  if (!merged.length) {
    queue.active = null;
    return;
  }

  const push = spawnSync(
    'git',
    ['push', '--force-with-lease', 'origin', `HEAD:refs/heads/${MERGE_QUEUE_BRANCH}`],
    {
      cwd: worktree,
      encoding: 'utf8',
      env: { ...process.env, ALLOW_MAIN_PUSH: '0' },
      timeout: 120_000,
    },
  );
  if (push.status !== 0) {
    throw new Error(
      `push ${MERGE_QUEUE_BRANCH} failed: ${push.stderr || push.stdout || ''}`.trim(),
    );
  }

  const sha = git(worktree, ['rev-parse', 'HEAD']).trim();
  queue.active = {
    candidateSha: sha,
    branches: merged.map((item) => item.branch),
    issues: merged.map((item) => item.issue),
    startedAt: new Date().toISOString(),
    attempt: (queue.active?.attempt || 0) + 1,
    mode: merged.length === 1 ? 'serial' : 'batch',
  };
}

/**
 * @param {string} worktree
 */
export function mergeQueueToolingMissing(worktree) {
  if (!worktree || !fs.existsSync(worktree)) {
    return { missingPint: true, missingRector: true };
  }
  return {
    missingPint: !fs.existsSync(path.join(worktree, 'vendor', 'bin', 'pint')),
    missingRector: !fs.existsSync(path.join(worktree, 'vendor', 'bin', 'rector')),
  };
}

/**
 * Idempotent setup for the merge-queue worktree before land pushes (pint/rector).
 *
 * @param {string} root
 * @param {{ setup?: typeof setupWorktree, ensureWorktree?: typeof ensureMergeQueueWorktree }} [opts]
 */
export function ensureMergeQueueTooling(root, opts = {}) {
  const setup = opts.setup || setupWorktree;
  const ensureWorktree = opts.ensureWorktree || ensureMergeQueueWorktree;
  /** @type {{ ranSetup: boolean, repairedHollow: boolean, ok: boolean }} */
  const result = { ranSetup: false, repairedHollow: false, ok: true };
  let worktree = mergeQueueWorktree(root);
  if (isHollowWorktree(worktree)) {
    repairHollowMergeQueueWorktree(root, opts);
    result.repairedHollow = true;
    worktree = ensureWorktree(root);
  }
  if (!fs.existsSync(worktree)) {
    worktree = ensureWorktree(root);
  }
  const missing = mergeQueueToolingMissing(worktree);
  if (missing.missingPint || missing.missingRector) {
    setup(worktree, root);
    result.ranSetup = true;
    const after = mergeQueueToolingMissing(worktree);
    result.ok = !after.missingPint && !after.missingRector;
  }
  return result;
}

/**
 * @param {string} root
 * @param {{ ensureWorktree?: typeof ensureMergeQueueWorktree }} [opts]
 */
export function repairHollowMergeQueueWorktree(root, opts = {}) {
  const worktree = mergeQueueWorktree(root);
  if (!isHollowWorktree(worktree)) {
    return { repaired: false };
  }
  if (fs.existsSync(worktree)) {
    fs.rmSync(worktree, { recursive: true, force: true });
  }
  spawnSync('git', ['worktree', 'prune'], { cwd: root, encoding: 'utf8' });
  const ensureWorktree = opts.ensureWorktree || ensureMergeQueueWorktree;
  ensureWorktree(root);
  return { repaired: true };
}

/**
 * @param {string} root
 * @returns {string}
 */
function ensureMergeQueueWorktree(root) {
  const worktree = mergeQueueWorktree(root);
  if (fs.existsSync(worktree)) {
    return worktree;
  }
  ensureDir(path.dirname(worktree));
  try {
    execFileSync('git', ['worktree', 'add', '--detach', worktree, 'origin/main'], {
      cwd: root,
      stdio: 'pipe',
      timeout: 120_000,
    });
  } catch {
    // If detach failed because origin/main is missing locally, fetch then retry.
    execFileSync('git', ['fetch', 'origin', 'main'], {
      cwd: root,
      stdio: 'pipe',
      timeout: 120_000,
    });
    if (!fs.existsSync(worktree)) {
      execFileSync('git', ['worktree', 'add', '--detach', worktree, 'origin/main'], {
        cwd: root,
        stdio: 'pipe',
        timeout: 120_000,
      });
    }
  }
  return worktree;
}

/**
 * @param {string} worktree
 */
function resetMergeQueueBranch(worktree) {
  git(worktree, ['fetch', 'origin', 'main']);
  // Create or reset local merge-queue onto origin/main.
  const hasLocal =
    spawnSync('git', ['show-ref', '--verify', '--quiet', `refs/heads/${MERGE_QUEUE_BRANCH}`], {
      cwd: worktree,
    }).status === 0;
  if (hasLocal) {
    git(worktree, ['checkout', MERGE_QUEUE_BRANCH]);
    git(worktree, ['reset', '--hard', 'origin/main']);
  } else {
    git(worktree, ['checkout', '-B', MERGE_QUEUE_BRANCH, 'origin/main']);
  }
}

/**
 * @param {string} worktree
 * @param {QueueItem} item
 */
function mergeBranchIntoQueue(worktree, item) {
  spawnSync(
    'git',
    ['fetch', 'origin', `+refs/heads/${item.branch}:refs/remotes/origin/${item.branch}`],
    {
      cwd: worktree,
      stdio: 'pipe',
      timeout: 120_000,
    },
  );
  const merge = spawnSync(
    'git',
    [
      'merge',
      '--no-ff',
      `origin/${item.branch}`,
      '-m',
      `#${item.issue} merge-queue: ${item.branch}`,
    ],
    { cwd: worktree, encoding: 'utf8', timeout: 120_000 },
  );
  if (merge.status === 0) {
    return { ok: true };
  }
  spawnSync('git', ['merge', '--abort'], { cwd: worktree, stdio: 'pipe' });
  return {
    ok: false,
    error: String(merge.stderr || merge.stdout || 'merge conflict').slice(0, 500),
  };
}

/**
 * GitHub already merged every PR in the active batch, but the queue file
 * still has `active`. Reset the merge-queue worktree, drop `active`, and
 * point main-guard at current `origin/main`. Does not fast-forward main.
 *
 * @param {string} root
 * @param {import('./registry.js').Registry} registry
 * @param {MergeQueue} queue
 * @param {{
 *   isPrMerged?: (root: string, item: QueueItem) => boolean|Promise<boolean>,
 *   resetWorktree?: (root: string) => void,
 *   remoteMainSha?: (root: string) => string|null,
 *   finalizeItem?: (root: string, registry: import('./registry.js').Registry, item: QueueItem, sha: string) => Promise<void>|void,
 * }} [deps]
 * @returns {Promise<{ cleared: boolean, issues: number[] }>}
 */
export async function clearStaleActiveBatch(root, registry, queue, deps = {}) {
  const active = queue.active;
  if (!active?.issues?.length) {
    return { cleared: false, issues: [] };
  }
  const isMerged = deps.isPrMerged || issuePrMerged;
  /** @type {QueueItem[]} */
  const mergedItems = [];
  for (const issue of active.issues) {
    const branch = active.branches[active.issues.indexOf(issue)] || '';
    const item = queue.items.find((row) => row.issue === issue) || {
      issue,
      branch,
      pr: null,
      enqueuedAt: active.startedAt,
      status: /** @type {QueueItemStatus} */ ('testing'),
    };
    let merged = false;
    try {
      merged = Boolean(await isMerged(root, item));
    } catch {
      merged = false;
    }
    if (!merged) {
      return { cleared: false, issues: [] };
    }
    mergedItems.push(item);
  }

  const reset = deps.resetWorktree || resetMergeQueueWorktreeToMain;
  try {
    reset(root);
  } catch {
    // The queue file still has to drop the stale active batch.
  }
  const sha = deps.remoteMainSha ? deps.remoteMainSha(root) : remoteMainSha(root);
  if (sha) {
    queue.mainGuard.expectedSha = sha;
    queue.mainGuard.pausedClaiming = false;
    queue.mainGuard.reason = null;
    queue.mainGuard.workflowDispatchedSha = null;
    queue.mainGuard.qualityGate = null;
  }
  const finalize = deps.finalizeItem || finalizeLandedItem;
  for (const item of mergedItems) {
    item.status = 'done';
    try {
      await finalize(root, registry, item, sha || active.candidateSha);
    } catch {
      // Slot cleanup is best-effort; active must still clear.
    }
  }
  queue.items = queue.items.filter(
    (item) => item.status === 'queued' || item.status === 'building' || item.status === 'testing',
  );
  const issues = [...active.issues];
  queue.active = null;
  appendDaemonLog(
    root,
    `merge-queue: cleared stale active batch for merged PR(s) #${issues.join(', #')}`,
  );
  saveQueue(root, queue);
  return { cleared: true, issues };
}

/**
 * @param {string} root
 * @param {QueueItem} item
 */
function issuePrMerged(root, item) {
  if (item.pr) {
    try {
      const view = ghJson(['pr', 'view', String(item.pr), '--json', 'state,mergedAt'], {
        cwd: root,
      });
      return view?.state === 'MERGED' || Boolean(view?.mergedAt);
    } catch {
      return false;
    }
  }
  if (!item.branch) {
    return false;
  }
  try {
    const prs = ghJson(
      [
        'pr',
        'list',
        '--head',
        item.branch,
        '--state',
        'merged',
        '--json',
        'number',
        '--limit',
        '1',
      ],
      { cwd: root },
    );
    return Array.isArray(prs) && prs.length > 0;
  } catch {
    return false;
  }
}

/**
 * @param {string} root
 */
function resetMergeQueueWorktreeToMain(root) {
  const worktree = mergeQueueWorktree(root);
  if (!fs.existsSync(worktree)) {
    return;
  }
  resetMergeQueueBranch(worktree);
}

/**
 * @param {string} root
 * @param {import('./registry.js').Registry} registry
 * @param {MergeQueue} queue
 * @param {Record<string, any>} summary
 */
async function pollActiveBatch(root, registry, queue, summary) {
  const active = queue.active;
  if (!active) {
    return;
  }
  if (queue.trainSupervisor?.status === 'running') {
    return;
  }

  const run = fetchQualityRun(root, active.candidateSha, MERGE_QUEUE_BRANCH);
  if (!run) {
    // No jobs yet — treat as pending (infra may still be starting).
    return;
  }

  const gate = qualityGateState([], {
    runStatus: run.status,
    runConclusion: run.conclusion,
  });

  if (gate === 'pending' || gate === 'absent') {
    if (isInfraStartupFailure(run)) {
      // Keep waiting a few ticks; classify only when the run completed with no jobs.
      if (run.status === 'completed' && !run.conclusion) {
        appendDaemonLog(
          root,
          `merge-queue: infra startup failure on ${active.candidateSha.slice(0, 7)}`,
        );
      }
    }
    return;
  }

  if (gate === 'green') {
    await landGreenBatch(root, registry, queue, active, summary);
    return;
  }

  // failed
  await handleFailedBatch(root, registry, queue, active, summary, run);
}

/**
 * @param {{ status?: string, conclusion?: string|null, jobs?: number }} run
 */
export function isInfraStartupFailure(run) {
  if (!run) {
    return true;
  }
  if (run.status === 'completed' && (run.jobs === 0 || run.jobs == null) && !run.conclusion) {
    return true;
  }
  return false;
}

const QUALITY_RUN_OK = new Set(['success', 'neutral', 'skipped']);

/**
 * Prefer an in-flight or successful run over newer cancelled workflow_dispatch retries.
 *
 * @param {Array<{ status?: string, conclusion?: string | null, databaseId?: number }>} rows
 */
export function pickQualityWorkflowRun(rows) {
  /** @param {typeof rows[number]} run */
  const rank = (run) => {
    const status = String(run.status || '').toLowerCase();
    const conclusion = String(run.conclusion || '').toLowerCase();
    if (status === 'in_progress' || status === 'queued') {
      return 50;
    }
    if (status === 'pending' || status === 'waiting') {
      return 40;
    }
    if (status === 'completed' && QUALITY_RUN_OK.has(conclusion)) {
      return 60;
    }
    if (status === 'completed' && conclusion === 'cancelled') {
      return 0;
    }
    if (status === 'completed' && conclusion) {
      return 10;
    }
    return 20;
  };
  const sorted = [...rows].sort((a, b) => {
    const byRank = rank(b) - rank(a);
    if (byRank !== 0) {
      return byRank;
    }
    return (b.databaseId || 0) - (a.databaseId || 0);
  });
  return sorted[0] || null;
}

/**
 * @param {string} root
 * @param {string} sha
 * @param {string} branch
 */
export function listQualityWorkflowRuns(root, sha, branch) {
  try {
    const rows = ghJson(
      [
        'run',
        'list',
        '--branch',
        branch,
        '--commit',
        sha,
        '--workflow',
        QUALITY_WORKFLOW,
        '--limit',
        '20',
        '--json',
        'databaseId,status,conclusion,headSha,event',
      ],
      { cwd: root },
    );
    return Array.isArray(rows) ? rows : [];
  } catch {
    return [];
  }
}

/**
 * @param {string} root
 * @param {string} sha
 * @param {string} branch
 */
export function fetchQualityRun(root, sha, branch) {
  try {
    const rows = listQualityWorkflowRuns(root, sha, branch);
    if (!rows.length) {
      return null;
    }
    const run = pickQualityWorkflowRun(rows);
    if (!run) {
      return null;
    }
    let jobs = null;
    try {
      const detail = ghJson(['run', 'view', String(run.databaseId), '--json', 'jobs'], {
        cwd: root,
      });
      jobs = Array.isArray(detail?.jobs) ? detail.jobs.length : 0;
    } catch {
      jobs = null;
    }
    return {
      status: run.status || null,
      conclusion: run.conclusion || null,
      jobs,
      id: run.databaseId,
    };
  } catch {
    return null;
  }
}

/**
 * @param {string} root
 * @param {import('./registry.js').Registry} registry
 * @param {MergeQueue} queue
 * @param {ActiveBatch} active
 * @param {Record<string, any>} summary
 */
async function landGreenBatch(root, registry, queue, active, summary) {
  const worktree = ensureMergeQueueWorktree(root);
  git(worktree, ['fetch', 'origin', MERGE_QUEUE_BRANCH]);

  const push = spawnSync('git', ['push', 'origin', `${active.candidateSha}:refs/heads/main`], {
    cwd: worktree,
    encoding: 'utf8',
    env: { ...process.env, ALLOW_MAIN_PUSH: '1' },
    timeout: 120_000,
  });
  if (push.status !== 0) {
    const output = `${push.stderr || ''}\n${push.stdout || ''}`;
    if (isNonFastForward(output)) {
      requeueStaleGreenCandidate(root, queue, active, summary);
      return;
    }
    throw new Error(`fast-forward main failed: ${output}`.trim());
  }

  queue.mainGuard.expectedSha = active.candidateSha;
  queue.mainGuard.pausedClaiming = false;
  queue.mainGuard.reason = null;
  queue.provenSha = active.candidateSha;

  for (const issue of active.issues) {
    const item = queue.items.find((row) => row.issue === issue);
    if (item) {
      item.status = 'done';
    }
    await finalizeLandedItem(
      root,
      registry,
      item || { issue, branch: '', pr: null, enqueuedAt: '', status: 'done' },
      active.candidateSha,
    );
    summary.landed.push(issue);
    removeLandLabel(root, issue);
  }

  // Drop finished items from the live queue to keep the file small.
  queue.items = queue.items.filter(
    (item) => item.status === 'queued' || item.status === 'building' || item.status === 'testing',
  );
  queue.active = null;
}

/**
 * @param {string} root
 * @param {MergeQueue} queue
 * @param {ActiveBatch} active
 * @param {Record<string, any>} summary
 */
export function requeueStaleGreenCandidate(root, queue, active, summary) {
  try {
    resetMergeQueueWorktreeToMain(root);
  } catch {
    // Queue file must still drop the stale active batch.
  }
  for (const issue of active.issues) {
    const item = queue.items.find((row) => row.issue === issue);
    if (item && (item.status === 'building' || item.status === 'testing')) {
      item.status = 'queued';
      item.error = undefined;
    }
  }
  queue.active = null;
  appendDaemonLog(
    root,
    `merge-queue: requeued stale green candidate ${active.candidateSha.slice(0, 7)} (main not fast-forward)`,
  );
  if (!Array.isArray(summary.requeued)) {
    summary.requeued = [];
  }
  summary.requeued.push(...active.issues);
}

/**
 * @param {string} root
 * @param {import('./registry.js').Registry} registry
 * @param {QueueItem} item
 * @param {string} sha
 * @param {{ commentIssue?: typeof commentIssue, finishSlot?: typeof finishSlot, setIssueLabels?: typeof setIssueLabels }} [deps]
 */
export async function finalizeLandedItem(root, registry, item, sha, deps = {}) {
  const comment = deps.commentIssue ?? commentIssue;
  const finish = deps.finishSlot ?? finishSlot;
  const setLabels = deps.setIssueLabels ?? setIssueLabels;
  const prNumber = item.pr || findOpenPrNumber(root, item.branch);
  if (prNumber) {
    try {
      const view = ghJson(['pr', 'view', String(prNumber), '--json', 'state,mergedAt'], {
        cwd: root,
      });
      if (view?.state === 'OPEN') {
        try {
          gh(['pr', 'close', String(prNumber), '--comment', `Landed via merge queue on ${sha}`], {
            cwd: root,
            timeout: 60_000,
          });
        } catch {
          // already closed/merged
        }
      }
    } catch {
      // ignore PR close failures; finishSlot still cleans the slot
    }
  }

  try {
    comment(
      item.issue,
      [DISPATCH_BOT_MARKER, `Landed via merge queue on \`${sha.slice(0, 7)}\`.`].join('\n'),
      root,
    );
  } catch {
    // Land comment is best-effort; slot cleanup still runs.
  }

  const slot = findSlot(registry, item.issue);
  if (slot) {
    slot.mergeQueueDrop = undefined;
    upsertSlot(registry, slot);
    saveRegistry(registry, root);
    finish(root, registry, slot, { markReady: true });
  } else {
    setLabels(item.issue, [], [LABEL_LAND], root);
  }
}

/**
 * @param {string} root
 * @param {import('./registry.js').Registry} registry
 * @param {MergeQueue} queue
 * @param {ActiveBatch} active
 * @param {Record<string, any>} summary
 * @param {{ status?: string, conclusion?: string|null, id?: number }} run
 */
async function handleFailedBatch(root, registry, queue, active, summary, run) {
  if (run.id && active.handledFailureRunId === run.id) {
    return;
  }
  const worktree = mergeQueueWorktree(root);
  const mainSha = remoteMainSha(root);
  const analysis = analyzeMergeQueueFailure(root, {
    run: { id: run.id, status: run.status, conclusion: run.conclusion },
    worktree,
    mainSha,
  });
  active.qualityRunId = run.id ?? null;
  active.failureClass = analysis.classification.class;
  active.failedChecks = analysis.classification.failedChecks;

  writeMergeQueueFailureBrief(worktree, {
    candidateSha: active.candidateSha,
    mainSha,
    qualityRunId: run.id,
    failureClass: analysis.classification.class,
    failureSummary: analysis.classification.summary,
    signature: analysis.signature,
    shared: analysis.shared,
    batchFiles: analysis.batchDiff.files,
    logExcerpt: analysis.logExcerpt,
    advisoryFailure: analysis.advisoryFailure,
  });

  if (
    !active.formatRepairAttempted &&
    !analysis.advisoryFailure &&
    analysis.classification.class === 'own' &&
    looksFormatFailure(analysis)
  ) {
    ensureMergeQueueTooling(root);
    const repair = attemptFormatRepair(worktree, root, active.issues);
    active.formatRepairAttempted = true;
    active.formatRepairHadDiff = Boolean(repair.hadDiff);
    if (repair.error) {
      appendDaemonLog(root, `merge-queue: format repair error: ${repair.error}`);
    }
    if (repair.hadDiff && repair.newSha) {
      active.candidateSha = repair.newSha;
      appendDaemonLog(
        root,
        `merge-queue: format repair pushed candidate ${repair.newSha.slice(0, 7)}; waiting for Quality`,
      );
      return;
    }
  }

  const skipBisectForFormat =
    !analysis.advisoryFailure &&
    active.formatRepairAttempted &&
    (active.formatRepairHadDiff || looksFormatFailure(analysis));

  if (analysis.shared || skipBisectForFormat || analysis.classification.class === 'inherited') {
    queue.mainGuard.pausedClaiming = true;
    queue.mainGuard.reason =
      analysis.classification.summary || 'merge-queue failure shared with main';
    summary.mergeQueueSupervised = true;
    spawnMergeQueueSupervisor(root, worktree, queue, active, analysis, appendDaemonLog);
    if (run.id) {
      active.handledFailureRunId = run.id;
    }
    appendDaemonLog(
      root,
      `merge-queue: pausing bisect for candidate ${active.candidateSha.slice(0, 7)} (${analysis.classification.class})`,
    );
    return;
  }

  const items = active.issues
    .map((issue) => queue.items.find((row) => row.issue === issue))
    .filter(Boolean);

  if (run.id) {
    active.handledFailureRunId = run.id;
  }

  if (items.length <= 1) {
    const item = items[0];
    if (item) {
      item.status = 'failed';
      item.error = `Quality ${run.conclusion || 'failed'} on ${active.candidateSha.slice(0, 7)}`;
      summary.failed.push(item.issue);
      handleCiFailure(root, registry, item, active.candidateSha, run);
      removeLandLabel(root, item.issue);
    }
    queue.items = queue.items.filter(
      (row) => row.status === 'queued' || row.status === 'building' || row.status === 'testing',
    );
    queue.active = null;
    return;
  }

  // Multi-item failure: bisect — re-queue the first half next, the rest after.
  const { left, right } = splitBatch(items);
  appendDaemonLog(
    root,
    `merge-queue: batch of ${items.length} failed on ${active.candidateSha.slice(0, 7)}; bisecting to ${left.length}+${right.length}`,
  );
  for (const item of items) {
    item.status = 'queued';
    item.error = undefined;
  }
  const survivors = queue.items.filter(
    (row) =>
      !items.includes(row) &&
      (row.status === 'queued' || row.status === 'building' || row.status === 'testing'),
  );
  // First half retries before the rest; arrivals during the failed train wait after.
  queue.items = [...left, ...right, ...survivors];
  queue.nextBatchSize = left.length;
  queue.active = null;
}

/**
 * Ask GitHub Actions to cut one Release for the proven tip. Caller saves the queue.
 *
 * @param {string} root
 * @param {MergeQueue} queue
 * @param {Record<string, any>} summary
 */
function requestRelease(root, queue, summary) {
  const sha = queue.provenSha;
  if (!sha) {
    return;
  }
  gh(
    [
      'workflow',
      'run',
      RELEASE_WORKFLOW,
      '--ref',
      'main',
      '-f',
      'bump=auto',
      '-f',
      'dry_run=false',
      '-f',
      'wait_for_quality=false',
    ],
    { cwd: root, timeout: 60_000 },
  );
  queue.release = {
    requestedSha: sha,
    requestedAt: new Date().toISOString(),
  };
  queue.queueNonEmptySince = null;
  refreshQueueNonEmptySince(queue);
  summary.releaseRequested = sha;
  appendDaemonLog(root, `merge-queue: requested Release for ${sha.slice(0, 7)}`);
}

/**
 * @param {string} root
 * @param {import('./registry.js').Registry} registry
 * @param {QueueItem} item
 */
function handleConflict(root, registry, item) {
  removeLandLabel(root, item.issue);
  commentIssue(
    item.issue,
    [
      DISPATCH_BOT_MARKER,
      `Merge queue could not merge \`${item.branch}\` into \`${MERGE_QUEUE_BRANCH}\` (conflict).`,
      '',
      item.error || 'Resolve the conflict on the branch and re-request land.',
      '',
      'The slot is back in implement so the agent can resume with a conflict prompt.',
    ].join('\n'),
    root,
  );
  const slot = findSlot(registry, item.issue);
  if (slot) {
    slot.mergeQueueDrop = {
      kind: 'conflict',
      detail: item.error || 'Could not merge this branch into the merge-queue train.',
      at: new Date().toISOString(),
    };
    slot.phase = 'implement';
    upsertSlot(registry, slot);
    saveRegistry(registry, root);
  }
}

/**
 * @param {string} root
 * @param {import('./registry.js').Registry} registry
 * @param {QueueItem} item
 * @param {string} sha
 * @param {{ conclusion?: string|null, id?: number }} run
 */
function handleCiFailure(root, registry, item, sha, run) {
  const slot = findSlot(registry, item.issue);
  if (slot?.worktree && fs.existsSync(slot.worktree)) {
    const dir = path.join(slot.worktree, '.dispatch');
    ensureDir(dir);
    fs.writeFileSync(
      path.join(dir, 'ci-failure.md'),
      [
        `# Merge-queue CI failure`,
        '',
        `- Issue: #${item.issue}`,
        `- Branch: ${item.branch}`,
        `- Candidate SHA: ${sha}`,
        `- Quality conclusion: ${run.conclusion || 'failure'}`,
        run.id ? `- Run id: ${run.id}` : null,
        '',
        'Fix the failing Quality checks, push, and re-request land (`land` label or `/land`).',
        '',
      ]
        .filter((line) => line != null)
        .join('\n'),
    );
  }

  commentIssue(
    item.issue,
    [
      DISPATCH_BOT_MARKER,
      `Merge queue Quality failed for \`${item.branch}\` on \`${sha.slice(0, 7)}\`.`,
      '',
      'The slot is back in review/implement so the agent can resume against the failed checks.',
    ].join('\n'),
    root,
  );

  if (slot) {
    slot.mergeQueueDrop = {
      kind: 'quality',
      detail: item.error || `Quality ${run.conclusion || 'failed'} on ${sha.slice(0, 7)}.`,
      at: new Date().toISOString(),
    };
    slot.phase = 'review';
    upsertSlot(registry, slot);
    saveRegistry(registry, root);
  }
}

/**
 * @param {string} root
 * @param {number} issue
 */
function clearMergeQueueDrop(root, issue) {
  const registry = loadRegistry(root);
  const slot = findSlot(registry, issue);
  if (slot?.mergeQueueDrop) {
    slot.mergeQueueDrop = undefined;
    upsertSlot(registry, slot);
    saveRegistry(registry, root);
  }
}

/**
 * @param {string} root
 * @param {number} issue
 */
function removeLandLabel(root, issue) {
  try {
    setIssueLabels(issue, [], [LABEL_LAND], root);
  } catch {
    // label may already be gone
  }
}

/**
 * @param {string} cwd
 * @param {string[]} args
 */
function git(cwd, args) {
  return execFileSync('git', args, { cwd, encoding: 'utf8', timeout: 120_000 }).trimEnd();
}

/**
 * @param {string} root
 * @param {string} message
 */
export function appendDaemonLog(root, message) {
  try {
    const file = daemonLogPath(root);
    ensureDir(path.dirname(file));
    fs.appendFileSync(file, `${new Date().toISOString()} ${message}\n`);
  } catch {
    // best-effort
  }
}
