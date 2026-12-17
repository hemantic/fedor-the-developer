import { execFileSync } from 'node:child_process';
import { inspectRunMeta, readRunMeta } from './agent.js';
import { infraPaused } from './backoff.js';
import { loadQueue, mergeQueueWorktree, queuedItems } from './land.js';
import { pidAlive } from './lock.js';
import { outcomePath, readOutcome } from './outcome.js';
import { maxSlots, stallAgeMs } from './paths.js';
import {
  activeSlotCount,
  loadRegistry,
  rateLimitPaused,
  slotOccupiesCapacity,
} from './registry.js';
import { assertApprovedPath, safeExists } from './safe-fs.js';
import { readHeartbeat } from './status.js';
import { loadCounters } from './metrics-counters.js';

/**
 * @param {string} root
 * @param {string} dir
 * @returns {0|1}
 */
export function probeGitBare(root, dir) {
  if (!dir) {
    return 0;
  }
  let cwd;
  try {
    cwd = assertApprovedPath(root, dir);
  } catch {
    return 0;
  }
  if (!safeExists(root, cwd, 'approved')) {
    return 0;
  }
  try {
    const out = execFileSync('git', ['rev-parse', '--is-bare-repository'], {
      cwd,
      encoding: 'utf8',
      stdio: ['ignore', 'pipe', 'ignore'],
    }).trim();
    return out === 'true' ? 1 : 0;
  } catch {
    try {
      const out = execFileSync('git', ['config', '--get', 'core.bare'], {
        cwd,
        encoding: 'utf8',
        stdio: ['ignore', 'pipe', 'ignore'],
      }).trim();
      return out === 'true' ? 1 : 0;
    } catch {
      return 0;
    }
  }
}

const REAL_WAIT_PARK = new Set([
  'agent_question',
  'series_dependency',
  'operator',
  'worktree_dirty',
]);

/**
 * A green gate with a budget or legacy CI reason is a stale park. Agent
 * questions, series waits, operator waits, and base-branch conflicts are not.
 *
 * @param {{ parkClass?: string, needsInputReason?: string }} slot
 */
export function isStaleCiNeedsInput(slot) {
  if (REAL_WAIT_PARK.has(slot?.parkClass || '')) {
    return false;
  }
  const reason = String(slot?.needsInputReason || '');
  if (/conflicts with the base branch/i.test(reason) || /asked a question/i.test(reason)) {
    return false;
  }
  if (slot?.parkClass === 'infra') {
    return true;
  }
  const budget =
    slot?.parkClass === 'resume_budget_exhausted' || slot?.parkClass === 'quality_exhausted';
  const legacy = !slot?.parkClass;
  if (!budget && !legacy) {
    return false;
  }
  const text = reason.trim();
  if (!text) {
    return true;
  }
  return /quality|prepush|resume budget|ci budget|checks failed|gate failed|still fails/i.test(
    text,
  );
}

/**
 * @param {{ items?: Array<{ issue?: number, status?: string }> }} [mergeQueue]
 * @returns {Map<number, { status?: string }>}
 */
export function mergeQueueByIssue(mergeQueue) {
  /** @type {Map<number, { status?: string }>} */
  const map = new Map();
  for (const item of mergeQueue?.items || []) {
    if (item?.issue != null) {
      map.set(item.issue, item);
    }
  }
  return map;
}

/**
 * Green Quality plus needs_input is a false alarm when the park reason is a
 * stale CI or resume-budget message. A base-branch conflict still has a green
 * gate: that wait is real.
 *
 * @param {{ phase?: string, lastGate?: string, needsInputReason?: string, parkClass?: string, issue?: number, prConflicting?: boolean }} slot
 * @param {Map<number, { status?: string }>|null} [mqByIssue]
 */
export function isFalseNeedsInput(slot, mqByIssue = null) {
  if (slot?.phase !== 'needs_input' || slot?.lastGate !== 'green') {
    return false;
  }
  if (slot.prConflicting) {
    return false;
  }
  if (mqByIssue && slot.issue != null) {
    const item = mqByIssue.get(slot.issue);
    if (item?.status === 'conflict') {
      return false;
    }
  }
  if (slot.parkClass === 'operator' && slot.parkDetail === 'push-failed') {
    return true;
  }
  return isStaleCiNeedsInput(slot);
}

/**
 * @param {string} root
 * @param {{
 *   tickResult?: string,
 *   summary?: Record<string, any>,
 *   durationMs?: number,
 *   claimable?: number,
 *   graphqlNodes?: number|null,
 *   now?: number,
 * }} [opts]
 */
export function collectSnapshot(root, opts = {}) {
  const now = opts.now ?? Date.now();
  const registry = loadRegistry(root);
  const heartbeat = readHeartbeat(root);
  const mergeQueue = loadQueue(root);
  const mqByIssue = mergeQueueByIssue(mergeQueue);
  const counters = loadCounters(root);
  const stallMs = stallAgeMs();

  const phaseCounts = {};
  const gateCounts = { absent: 0, pending: 0, failed: 0, green: 0, unknown: 0 };
  let falseNeedsInput = 0;
  let runStale = 0;
  let outcomeInvalid = 0;
  let stallSlots = 0;
  const awaitingAges = [];
  let tokensAvailable = 0;

  for (const [, value] of Object.entries(counters.tokens)) {
    if (Number(value) > 0) {
      tokensAvailable = 1;
      break;
    }
  }

  for (const slot of registry.slots) {
    const phase = slot.phase || 'unknown';
    const owner = slot.owner || 'sdk';
    const key = `${phase}|${owner}`;
    phaseCounts[key] = (phaseCounts[key] || 0) + 1;

    const gate = slot.lastGate || 'unknown';
    if (gateCounts[gate] == null) {
      gateCounts[gate] = 0;
    }
    gateCounts[gate] += 1;

    if (isFalseNeedsInput(slot, mqByIssue)) {
      falseNeedsInput += 1;
    }

    let run = null;
    if (slot.worktree) {
      let worktreeOk = false;
      try {
        worktreeOk = safeExists(root, slot.worktree, 'approved');
      } catch {
        worktreeOk = false;
      }
      if (worktreeOk) {
        run = inspectRunMeta(readRunMeta(slot.worktree), now);
        if (run.error === 'run heartbeat is stale') {
          runStale += 1;
        }
        const outcomeFile = outcomePath(slot.worktree);
        try {
          if (safeExists(root, outcomeFile, 'approved') && !readOutcome(slot.worktree)) {
            outcomeInvalid += 1;
          }
        } catch {
          // ignore path/outcome probe failures
        }
      }
    }

    if (slot.phase === 'awaiting_ci') {
      const since = Date.parse(slot.awaitingCiSince || '') || now;
      const ageSec = Math.max(0, (now - since) / 1000);
      awaitingAges.push({
        issue: slot.issue,
        gate,
        class: slot.lastFailureClass || 'none',
        ageSec,
      });
      if (ageSec * 1000 >= stallMs && run?.status !== 'running') {
        stallSlots += 1;
      }
    } else if (slotOccupiesCapacity(slot)) {
      const progressing =
        run?.status === 'running' ||
        slot.phase === 'publishing' ||
        slot.phase === 'provisioning' ||
        (slot.phase === 'implement' && slot.ciPendingSince);
      if (!progressing) {
        const claimed = Date.parse(slot.claimedAt || '') || now;
        if (now - claimed >= stallMs) {
          stallSlots += 1;
        }
      }
    }
  }

  const claimable =
    opts.claimable != null ? opts.claimable : Math.max(0, (opts.summary?.deferred || []).length);

  const mqStatus = {};
  for (const item of mergeQueue.items || []) {
    const status = item.status || 'unknown';
    mqStatus[status] = (mqStatus[status] || 0) + 1;
  }

  let mqOldestAge = 0;
  for (const item of mergeQueue.items || []) {
    if (item.status === 'done') {
      continue;
    }
    const enqueued = Date.parse(item.enqueuedAt || '') || now;
    mqOldestAge = Math.max(mqOldestAge, (now - enqueued) / 1000);
  }
  if (mergeQueue.active?.startedAt) {
    const started = Date.parse(mergeQueue.active.startedAt) || now;
    mqOldestAge = Math.max(mqOldestAge, (now - started) / 1000);
  }

  const tickAge = heartbeat?.lastTickAt
    ? Math.max(0, (now - Date.parse(heartbeat.lastTickAt)) / 1000)
    : Number.POSITIVE_INFINITY;

  const homeBare = probeGitBare(root, root);
  const mqBare = probeGitBare(root, mergeQueueWorktree(root));

  const needsOperator = registry.slots.filter((slot) =>
    ['awaiting_approve', 'needs_input', 'awaiting_series', 'review', 'blocked'].includes(
      slot.phase,
    ),
  ).length;
  const awaitingCi = registry.slots.filter((slot) => slot.phase === 'awaiting_ci').length;
  const landing = registry.slots.filter((slot) => slot.phase === 'landing').length;
  const inFlight = activeSlotCount(registry);

  return {
    root,
    now,
    counters,
    heartbeat,
    daemonAlive: Boolean(heartbeat?.pid && pidAlive(heartbeat.pid)),
    tickAgeSeconds: Number.isFinite(tickAge) ? tickAge : 0,
    tickDurationSeconds: (opts.durationMs ?? heartbeat?.lastDurationMs ?? 0) / 1000,
    tickResult: opts.tickResult || 'ok',
    summary: opts.summary || {},
    registry,
    mergeQueue,
    phaseCounts,
    gateCounts,
    falseNeedsInput,
    runStale,
    outcomeInvalid,
    stallSlots,
    awaitingAges,
    claimable,
    mqStatus,
    mqOldestAge,
    mqDepth: queuedItems(mergeQueue.items || []).length,
    homeBare,
    mqBare,
    gitBare: homeBare || mqBare ? 1 : 0,
    tokensAvailable,
    needsOperator,
    awaitingCi,
    landing,
    inFlight,
    inFlightMax: maxSlots(),
    rateLimited: rateLimitPaused(registry.infra, now) ? 1 : 0,
    sdkPaused: infraPaused(registry.infra, now) ? 1 : 0,
    mainGuard: mergeQueue.mainGuard?.pausedClaiming ? 1 : 0,
    graphqlNodes: opts.graphqlNodes ?? null,
    healthy: null,
  };
}
