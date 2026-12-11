import { inspectRunMeta, readRunMeta } from './agent.js';
import { infraPaused } from './backoff.js';
import { ensureDir, healthStatePath, metricsDir, stallAgeMs, tickIntervalMs } from './paths.js';
import { rateLimitPaused, slotOccupiesCapacity } from './registry.js';
import { qualityWorkflowInFlight } from './pr-gate.js';
import { assertApprovedPath, safeExists, safeReadFile, safeWriteFileAtomic } from './safe-fs.js';

/** @typedef {'progressing'|'idle_done'|'paused'|'degraded'} HealthVerdict */

/**
 * @typedef {object} HealthReason
 * @property {string} code
 * @property {string} message
 * @property {number} [issue]
 */

/**
 * @typedef {object} HealthResult
 * @property {HealthVerdict} verdict
 * @property {HealthReason[]} reasons
 * @property {string} checkedAt
 * @property {boolean} progressing
 */

/**
 * @typedef {object} HealthState
 * @property {HealthVerdict|null} verdict
 * @property {HealthReason[]} reasons
 * @property {string|null} checkedAt
 * @property {number} strikes
 * @property {string|null} lastHealAt
 * @property {number} tickCounter
 * @property {boolean} healInFlight
 * @property {number} infraTransientStreak
 */

/**
 * @returns {HealthState}
 */
export function emptyHealthState() {
  return {
    verdict: null,
    reasons: [],
    checkedAt: null,
    strikes: 0,
    lastHealAt: null,
    tickCounter: 0,
    healInFlight: false,
    infraTransientStreak: 0,
  };
}

/**
 * @param {string} root
 * @returns {HealthState}
 */
export function loadHealthState(root) {
  const file = healthStatePath(root);
  if (!safeExists(root, file)) {
    return emptyHealthState();
  }
  try {
    const raw = JSON.parse(safeReadFile(root, file));
    const base = emptyHealthState();
    if (!raw || typeof raw !== 'object') {
      return base;
    }
    return {
      verdict: raw.verdict ?? null,
      reasons: Array.isArray(raw.reasons) ? raw.reasons : [],
      checkedAt: raw.checkedAt ?? null,
      strikes: Number(raw.strikes) || 0,
      lastHealAt: raw.lastHealAt ?? null,
      tickCounter: Number(raw.tickCounter) || 0,
      healInFlight: Boolean(raw.healInFlight),
      infraTransientStreak: Number(raw.infraTransientStreak) || 0,
    };
  } catch {
    return emptyHealthState();
  }
}

/**
 * @param {string} root
 * @param {HealthState} state
 */
export function saveHealthState(root, state) {
  ensureDir(metricsDir(root));
  safeWriteFileAtomic(root, healthStatePath(root), `${JSON.stringify(state, null, 2)}\n`);
}

/**
 * @param {any} snap
 * @param {number} now
 * @param {number} stallMs
 * @returns {{ progressing: boolean, reasons: HealthReason[] }}
 */
function collectProgressAndReasons(snap, now, stallMs) {
  /** @type {HealthReason[]} */
  const reasons = [];
  let progressing = false;
  const registry = snap.registry || { slots: [], infra: {} };
  const summary = snap.summary || {};

  if ((summary.claimed || []).length || (summary.updated || []).length) {
    progressing = true;
  }
  if (summary.mergeQueue?.started || (summary.mergeQueue?.landed || []).length) {
    progressing = true;
  }

  if (!snap.daemonAlive) {
    reasons.push({ code: 'daemon_down', message: 'dispatch daemon pid is not alive' });
  }

  if (snap.gitBare) {
    reasons.push({ code: 'git_bare', message: 'main or merge-queue worktree has core.bare=true' });
  }

  if (snap.falseNeedsInput > 0) {
    reasons.push({
      code: 'false_needs_input',
      message: `${snap.falseNeedsInput} needs_input slot(s) with green Quality`,
    });
  }

  if (snap.runStale > 0) {
    reasons.push({
      code: 'run_stale',
      message: `${snap.runStale} SDK run(s) have a stale heartbeat`,
    });
  }

  if (snap.outcomeInvalid > 0) {
    reasons.push({
      code: 'outcome_invalid',
      message: `${snap.outcomeInvalid} outcome.json file(s) are unreadable`,
    });
  }

  const mqActive = snap.mergeQueue?.active;
  const mqBusy = (snap.mqDepth || 0) > 0 || Boolean(mqActive);
  const activeBatchAge =
    mqActive?.startedAt != null ? now - (Date.parse(mqActive.startedAt) || now) : null;
  if ((snap.mqOldestAge || 0) * 1000 >= stallMs && mqBusy) {
    if (activeBatchAge != null && activeBatchAge < stallMs) {
      progressing = true;
    } else {
      reasons.push({
        code: 'merge_queue_stall',
        message: `merge queue unfinished for ${Math.round(snap.mqOldestAge)}s`,
      });
    }
  } else if (activeBatchAge != null && activeBatchAge < stallMs) {
    progressing = true;
  }

  for (const slot of registry.slots || []) {
    let run = null;
    if (slot.worktree) {
      try {
        const root = snap.root || process.cwd();
        assertApprovedPath(root, slot.worktree);
        run = inspectRunMeta(readRunMeta(slot.worktree), now);
      } catch {
        run = null;
      }
    }
    if (run?.status === 'running') {
      progressing = true;
    }
    if (
      slot.phase === 'publishing' ||
      (slot.phase === 'provisioning' && slot.provision?.status === 'running')
    ) {
      progressing = true;
    }

    if (slot.phase === 'awaiting_ci' || (slot.phase === 'implement' && slot.ciPendingSince)) {
      const since = Date.parse(slot.awaitingCiSince || slot.ciPendingSince || '') || now;
      const age = now - since;
      const gate = slot.lastGate || 'unknown';
      const runStatus = slot.qualityRunStatus;
      const ciInFlight = gate === 'pending' && qualityWorkflowInFlight(runStatus);
      if (ciInFlight) {
        progressing = true;
      } else if (age < stallMs && (gate === 'pending' || gate === 'absent' || gate === 'unknown')) {
        progressing = true;
      } else if (age >= stallMs) {
        reasons.push({
          code: 'awaiting_ci_stall',
          message: `#${slot.issue} awaiting CI for ${Math.round(age / 1000)}s (gate=${gate})`,
          issue: slot.issue,
        });
      }
      continue;
    }

    if (
      slotOccupiesCapacity(slot) &&
      run?.status !== 'running' &&
      slot.phase !== 'publishing' &&
      !(slot.phase === 'provisioning' && slot.provision?.status === 'running')
    ) {
      const claimed = Date.parse(slot.claimedAt || '') || now;
      if (now - claimed >= stallMs) {
        reasons.push({
          code: 'slot_idle',
          message: `#${slot.issue} in ${slot.phase} without progress for ${Math.round((now - claimed) / 1000)}s`,
          issue: slot.issue,
        });
      }
    }
  }

  const freeCapacity = (snap.inFlightMax || 0) - (snap.inFlight || 0);
  const pausedClaim =
    rateLimitPaused(registry.infra, now) ||
    infraPaused(registry.infra, now) ||
    Boolean(snap.mainGuard);
  const deferred = new Set(summary.deferred || []);
  const immediatelyClaimable = Math.max(0, (snap.claimable || 0) - deferred.size);
  if (
    immediatelyClaimable > 0 &&
    freeCapacity > 0 &&
    !(summary.claimed || []).length &&
    !pausedClaim
  ) {
    reasons.push({
      code: 'claim_stall',
      message: `${immediatelyClaimable} claimable go issue(s) with free capacity and no claim this tick`,
    });
  }

  return { progressing, reasons };
}

const GITHUB_CONNECTIVITY_RE =
  /error connecting to api\.github\.com|ECONNRESET|ECONNREFUSED|ENOTFOUND|EAI_AGAIN|ETIMEDOUT|ECONNABORTED|fetch failed|network socket|socket hang up|Client network socket disconnected|getaddrinfo/i;

/**
 * GitHub API blips on the tick fetch. These are infra, not a registry fault.
 *
 * @param {{ step?: string, error?: string, message?: string }|null|undefined} err
 */
export function isInfraTransientTickError(err) {
  if (!err || typeof err !== 'object' || err.step !== 'fetch') {
    return false;
  }
  return GITHUB_CONNECTIVITY_RE.test(String(err.error || err.message || ''));
}

/**
 * The claim step records a main-guard pause. That is not a tick failure.
 *
 * @param {{ step?: string, error?: string, message?: string }|null|undefined} err
 */
export function isMainGuardClaimPause(err) {
  if (!err || typeof err !== 'object' || err.step !== 'claim') {
    return false;
  }
  return /main guard|claiming paused|without merge queue|failed Quality/i.test(
    String(err.error || err.message || ''),
  );
}

/**
 * @param {Array<{ step?: string, error?: string, message?: string }>|undefined|null} errors
 */
export function classifyTickErrors(errors) {
  const list = Array.isArray(errors) ? errors : [];
  /** @type {typeof list} */
  const transient = [];
  /** @type {typeof list} */
  const mainGuard = [];
  /** @type {typeof list} */
  const actionable = [];
  for (const err of list) {
    if (isInfraTransientTickError(err)) {
      transient.push(err);
    } else if (isMainGuardClaimPause(err)) {
      mainGuard.push(err);
    } else if (err && (err.step || err.error || err.message)) {
      actionable.push(err);
    }
  }
  return { transient, mainGuard, actionable };
}

/**
 * Nothing to claim, and every slot is waiting on review or the merge queue.
 *
 * @param {any} snap
 */
export function quietReviewOrLanding(snap) {
  if ((snap.claimable || 0) !== 0 || (snap.inFlight || 0) !== 0) {
    return false;
  }
  const slots = snap.registry?.slots || [];
  return slots.every((slot) => slot.phase === 'review' || slot.phase === 'landing');
}

/**
 * Pure health verdict from a metrics snapshot.
 *
 * @param {any} snap
 * @param {{ now?: number, stallMs?: number, tickInterval?: number, infraTransientStreak?: number }} [opts]
 * @returns {HealthResult}
 */
export function evaluateHealth(snap, opts = {}) {
  const now = opts.now ?? snap.now ?? Date.now();
  const stallMs = opts.stallMs ?? stallAgeMs();
  const tickInterval = opts.tickInterval ?? tickIntervalMs();
  const checkedAt = new Date(now).toISOString();
  const tickStaleMs = Math.max(tickInterval * 3, 3 * 60 * 1000);

  const { progressing, reasons } = collectProgressAndReasons(snap, now, stallMs);

  if (snap.daemonAlive && (snap.tickAgeSeconds || 0) * 1000 > tickStaleMs) {
    reasons.push({
      code: 'tick_stale',
      message: `last tick was ${Math.round(snap.tickAgeSeconds)}s ago`,
    });
  }

  const classified = classifyTickErrors(snap.summary?.errors);
  const transientStreak = opts.infraTransientStreak ?? snap.infraTransientStreak ?? 0;
  if (classified.actionable.length && !progressing) {
    const steps = [...new Set(classified.actionable.map((err) => err.step).filter(Boolean))];
    reasons.push({
      code: 'tick_errors',
      message: `tick reported errors (${steps.join(', ') || 'unknown'}) with no progress`,
    });
  } else if (
    classified.transient.length &&
    !progressing &&
    !quietReviewOrLanding(snap) &&
    transientStreak >= 3
  ) {
    reasons.push({
      code: 'tick_errors',
      message: `infra_transient GitHub fetch errors for ${transientStreak} consecutive ticks with no slot progress`,
    });
  }

  // Hard infra failures always win over pause/progress.
  const hardCodes = new Set(['daemon_down', 'git_bare', 'tick_stale']);
  const stallCodes = new Set([
    'awaiting_ci_stall',
    'merge_queue_stall',
    'slot_idle',
    'false_needs_input',
  ]);
  const hardReasons = reasons.filter((r) => hardCodes.has(r.code));
  const softReasons = reasons.filter((r) => !hardCodes.has(r.code));
  const stallReasons = softReasons.filter((r) => stallCodes.has(r.code));

  if (hardReasons.length > 0) {
    return {
      verdict: 'degraded',
      reasons: hardReasons,
      checkedAt,
      progressing,
    };
  }

  if (progressing && stallReasons.length > 0) {
    return {
      verdict: 'degraded',
      reasons: stallReasons,
      checkedAt,
      progressing: true,
    };
  }

  if (progressing) {
    return { verdict: 'progressing', reasons: [], checkedAt, progressing: true };
  }

  const systemIdle =
    (snap.claimable || 0) === 0 &&
    (snap.inFlight || 0) === 0 &&
    (snap.awaitingCi || 0) === 0 &&
    (snap.landing || 0) === 0 &&
    (snap.mqDepth || 0) === 0 &&
    !snap.mergeQueue?.active &&
    snap.falseNeedsInput === 0 &&
    !snap.mainGuard &&
    !snap.gitBare &&
    snap.daemonAlive &&
    (snap.tickAgeSeconds || 0) * 1000 <= tickStaleMs;

  if (systemIdle && softReasons.length === 0) {
    return { verdict: 'idle_done', reasons: [], checkedAt, progressing: false };
  }

  if (snap.rateLimited) {
    return {
      verdict: 'paused',
      reasons: [{ code: 'rate_limited', message: 'GitHub rate limit pause' }],
      checkedAt,
      progressing: false,
    };
  }

  if (
    snap.sdkPaused &&
    (snap.claimable || 0) > 0 &&
    softReasons.every((r) => r.code === 'claim_stall')
  ) {
    return {
      verdict: 'paused',
      reasons: [{ code: 'sdk_paused', message: 'SDK starts paused after infra failures' }],
      checkedAt,
      progressing: false,
    };
  }

  if (snap.mainGuard && (snap.inFlight || 0) === 0) {
    const onlyClaim = softReasons.every((r) => r.code === 'claim_stall');
    if (onlyClaim || softReasons.length === 0) {
      const guardReason = snap.mergeQueue?.mainGuard?.reason;
      return {
        verdict: 'paused',
        reasons: [
          {
            code: 'main_guard',
            message: guardReason || 'main-guard paused claiming',
          },
        ],
        checkedAt,
        progressing: false,
      };
    }
  }

  if (reasons.length === 0) {
    return { verdict: 'idle_done', reasons: [], checkedAt, progressing: false };
  }

  return { verdict: 'degraded', reasons, checkedAt, progressing: false };
}

/**
 * @param {HealthResult} result
 */
export function formatHealth(result) {
  const lines = [`Health: ${result.verdict} (at ${result.checkedAt})`];
  if (!result.reasons.length) {
    lines.push('Reasons: none');
  } else {
    lines.push('Reasons:');
    for (const reason of result.reasons) {
      lines.push(`  - ${reason.code}: ${reason.message}`);
    }
  }
  return lines.join('\n');
}
