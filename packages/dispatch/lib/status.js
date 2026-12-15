import fs from 'node:fs';
import { inspectRunMeta, readRunMeta } from './agent.js';
import { infraPaused } from './backoff.js';
import { ghJson } from './gh.js';
import { loadQueue, queuedItems } from './land.js';
import { pidAlive } from './lock.js';
import { heartbeatPath, maxSlots } from './paths.js';
import { isResumeBudgetPark } from './park-reason.js';
import { slotWaitingWithMergeQueue } from './merge-queue-status.js';
import { activeSlotCount, loadRegistry, rateLimitPaused } from './registry.js';

/**
 * @param {string} root
 */
export function readHeartbeat(root) {
  const file = heartbeatPath(root);
  if (!fs.existsSync(file)) {
    return null;
  }
  try {
    return JSON.parse(fs.readFileSync(file, 'utf8'));
  } catch {
    return null;
  }
}

/**
 * @param {import('./registry.js').Slot} slot
 * @param {{ status?: string } | null} run
 * @param {import('./merge-queue-status.js').IssueMergeQueueView|null} [mqView]
 */
export function slotWaiting(slot, run, mqView) {
  const mqWaiting = slotWaitingWithMergeQueue(slot, run, mqView);
  if (mqWaiting) {
    return mqWaiting;
  }
  if (slot.owner === 'chat') {
    return 'you, in the worktree';
  }
  switch (slot.phase) {
    case 'provisioning':
      if (slot.provision?.status === 'running') {
        return 'setup';
      }
      if (slot.provision?.nextAttemptAt) {
        return `retry at ${slot.provision.nextAttemptAt}`;
      }
      return 'setup';
    case 'plan':
      return run?.status === 'running' ? 'the agent' : 'the agent to post a plan';
    case 'awaiting_approve':
      return 'you, to approve the plan';
    case 'implement':
      return run?.status === 'running' ? 'the agent' : 'CI or the next resume';
    case 'awaiting_ci':
      return 'CI';
    case 'review':
      return 'you, to land / merge';
    case 'publishing':
      return 'the dispatcher publishing';
    case 'landing':
      return 'the merge queue';
    case 'needs_input':
      return 'you, reply on the issue';
    case 'awaiting_series':
      return slot.seriesDependsOn
        ? `issue #${slot.seriesDependsOn} to land`
        : 'a dependency issue to land';
    case 'blocked':
      return isResumeBudgetPark(slot) ? 'you, /retry or /new batch' : 'you, /retry or add go';
    case 'cleanup':
      return 'cleanup';
    default:
      return slot.phase;
  }
}

/**
 * @param {ReturnType<typeof buildStatus>} report
 */
export function formatStatus(report) {
  const lines = [];
  const beat = report.heartbeat;
  if (beat?.pid && report.daemonAlive) {
    const ageSec = beat.lastTickAt
      ? Math.max(0, Math.round((Date.now() - Date.parse(beat.lastTickAt)) / 1000))
      : null;
    lines.push(
      `Daemon: running (pid ${beat.pid}${ageSec == null ? '' : `, last tick ${ageSec}s ago`})`,
    );
  } else if (beat?.pid) {
    lines.push(`Daemon: stopped (stale pid ${beat.pid})`);
  } else {
    lines.push('Daemon: not running');
  }
  if (report.pausedUntil) {
    lines.push(`SDK starts paused until ${report.pausedUntil}`);
  }
  if (report.rateLimitedUntil) {
    lines.push(
      `GitHub rate-limited until ${report.rateLimitedUntil}${
        report.rateLimitReason ? ` (${report.rateLimitReason})` : ''
      }`,
    );
  }
  if (report.rateLimitRemaining != null) {
    lines.push(`GitHub API remaining: ${report.rateLimitRemaining}`);
  }
  lines.push(`Active ${report.active}/${report.maxSlots}`);

  const guard = report.mainGuard;
  if (guard?.pausedClaiming) {
    const sha = guard.expectedSha ? guard.expectedSha.slice(0, 7) : '?';
    lines.push(
      `Main health: paused claiming (expected ${sha}${guard.reason ? `; ${guard.reason}` : ''})`,
    );
  } else if (guard?.expectedSha) {
    lines.push(`Main health: ok (watching ${guard.expectedSha.slice(0, 7)})`);
  } else {
    lines.push('Main health: ok');
  }

  const mq = report.mergeQueue;
  if (mq) {
    const depth = queuedItems(mq.items || []).length;
    const active = mq.active
      ? `active ${mq.active.mode || 'batch'} (${(mq.active.issues || []).map((n) => `#${n}`).join(', ') || mq.active.candidateSha?.slice(0, 7)})`
      : 'idle';
    lines.push(`Merge queue: depth ${depth}, ${active}`);
  }

  if (!report.slots.length) {
    lines.push('Slots: none');
  }
  for (const slot of report.slots) {
    lines.push(`#${slot.issue}  ${slot.phase}  ${slot.owner}  waiting on ${slot.waiting}`);
  }

  if (report.needsYou?.length) {
    lines.push('Needs you:');
    for (const row of report.needsYou) {
      lines.push(`  #${row.issue}  ${row.phase}  ${row.waiting}`);
    }
  } else {
    lines.push('Needs you: none');
  }

  if (report.queueError) {
    lines.push(`Queue: unavailable (${report.queueError})`);
  } else if (report.queue) {
    const items = report.queue.length
      ? report.queue
          .map((issue) => `#${issue.number}${issue.hold ? ` (hold ${issue.hold})` : ''}`)
          .join(', ')
      : 'empty';
    lines.push(`Go queue: ${items}`);
  }
  return lines.join('\n');
}

/**
 * @param {string} root
 * @param {{ queue?: boolean, rateLimit?: boolean }} [opts]
 */
export function buildStatus(root, opts = {}) {
  const registry = loadRegistry(root);
  const heartbeat = readHeartbeat(root);
  const mergeQueue = loadQueue(root);
  const slots = registry.slots.map((slot) => {
    let run = null;
    if (slot.worktree && fs.existsSync(slot.worktree)) {
      run = inspectRunMeta(readRunMeta(slot.worktree));
    }
    return {
      issue: slot.issue,
      phase: slot.phase,
      owner: slot.owner,
      branch: slot.branch,
      worktree: slot.worktree,
      appUrl: slot.appUrl || null,
      waiting: slotWaiting(slot, run),
      resumesUsed: slot.resumesUsed || 0,
      provision: slot.provision?.status || null,
    };
  });
  const needsYou = slots.filter((slot) =>
    ['awaiting_approve', 'needs_input', 'awaiting_series', 'review', 'blocked'].includes(
      slot.phase,
    ),
  );
  let queue = null;
  let queueError = null;
  if (opts.queue !== false) {
    try {
      const open = ghJson(
        [
          'issue',
          'list',
          '--label',
          'go',
          '--state',
          'open',
          '--limit',
          '50',
          '--json',
          'number,title,createdAt',
        ],
        { cwd: root },
      );
      const taken = new Set(registry.slots.map((slot) => slot.issue));
      queue = (Array.isArray(open) ? open : [])
        .filter((issue) => !taken.has(issue.number))
        .map((issue) => {
          const hold = registry.claims?.[String(issue.number)];
          return {
            number: issue.number,
            title: issue.title,
            hold: hold?.nextAttemptAt || (hold?.blocked ? 'blocked' : null),
          };
        });
    } catch (err) {
      queueError = err.message;
    }
  }

  let rateLimitRemaining = null;
  if (opts.rateLimit) {
    rateLimitRemaining = fetchRateLimitRemaining(root);
  }

  return {
    heartbeat,
    daemonAlive: Boolean(heartbeat?.pid && pidAlive(heartbeat.pid)),
    pausedUntil: infraPaused(registry.infra) ? registry.infra.pausedUntil : null,
    rateLimitedUntil: rateLimitPaused(registry.infra) ? registry.infra.rateLimitedUntil : null,
    rateLimitReason: rateLimitPaused(registry.infra) ? registry.infra.rateLimitReason : null,
    rateLimitRemaining,
    active: activeSlotCount(registry),
    maxSlots: maxSlots(root),
    slots,
    needsYou,
    mainGuard: mergeQueue.mainGuard,
    mergeQueue,
    queue,
    queueError,
    registry,
  };
}

/**
 * Optional one-shot GitHub rate_limit read. Returns null on failure.
 *
 * @param {string} root
 * @returns {number|null}
 */
function fetchRateLimitRemaining(root) {
  try {
    const data = ghJson(['api', 'rate_limit', '-q', '.resources.core.remaining'], { cwd: root });
    const n = Number(data);
    return Number.isFinite(n) ? n : null;
  } catch {
    return null;
  }
}
