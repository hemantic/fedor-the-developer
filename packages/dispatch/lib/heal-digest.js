import { inspectRunMeta, readRunMeta } from './agent.js';
import { isFalseNeedsInput, mergeQueueByIssue } from './metrics-snapshot.js';
import { isResumeBudgetPark } from './park-reason.js';
import { healStrikes, stallAgeMs } from './paths.js';
import { slotWaiting } from './status.js';
import { buildStatus } from './status.js';
import { assertApprovedPath, safeExists } from './safe-fs.js';
import { quietReviewOrLanding } from './health.js';

/**
 * @typedef {{ code: string, message: string, issue?: number }} HealHint
 */

/**
 * Soft control-plane signals that heuristics may treat as healthy waits.
 *
 * @param {any} snap
 * @param {{ now?: number, stallMs?: number }} [opts]
 * @returns {HealHint[]}
 */
export function collectSoftHints(snap, opts = {}) {
  const now = opts.now ?? snap.now ?? Date.now();
  const stallMs = opts.stallMs ?? stallAgeMs();
  const mqByIssue = mergeQueueByIssue(snap.mergeQueue);
  /** @type {HealHint[]} */
  const hints = [];

  for (const slot of snap.registry?.slots || []) {
    if (slot.phase === 'blocked') {
      const detail = isResumeBudgetPark(slot)
        ? 'resume_budget_exhausted'
        : slot.parkClass || 'blocked';
      hints.push({
        code: isResumeBudgetPark(slot) ? 'blocked_operator_wait' : 'blocked_slot',
        issue: slot.issue,
        message: `#${slot.issue} blocked (${detail}); operator /retry may be required`,
      });
    }

    if (slot.phase === 'awaiting_ci' || (slot.phase === 'implement' && slot.ciPendingSince)) {
      const gate = slot.lastGate || 'unknown';
      if (gate === 'absent' || gate === 'unknown') {
        const since = Date.parse(slot.awaitingCiSince || slot.ciPendingSince || '') || now;
        const ageSec = Math.max(0, Math.round((now - since) / 1000));
        if (now - since < stallMs) {
          hints.push({
            code: 'ci_gate_absent',
            issue: slot.issue,
            message: `#${slot.issue} CI gate ${gate} for ${ageSec}s (under stall threshold)`,
          });
        }
      }
    }

    if (slot.phase === 'needs_input' && isFalseNeedsInput(slot, mqByIssue)) {
      hints.push({
        code: 'stale_needs_input',
        issue: slot.issue,
        message: `#${slot.issue} needs_input with green Quality (heuristic false park)`,
      });
    }
  }

  if ((snap.runStale || 0) > 0) {
    hints.push({
      code: 'run_stale',
      message: `${snap.runStale} SDK run(s) report a stale heartbeat`,
    });
  }

  if ((snap.outcomeInvalid || 0) > 0) {
    hints.push({
      code: 'outcome_invalid',
      message: `${snap.outcomeInvalid} outcome.json file(s) are unreadable`,
    });
  }

  return hints;
}

/**
 * @param {{
 *   health: import('./health.js').HealthResult,
 *   snap: any,
 *   softHints: HealHint[],
 *   playbookRemaining: import('./health.js').HealthReason[],
 *   strikes?: number,
 * }} input
 */
/** Health reasons that should spawn heal on the first degraded strike. */
const IMMEDIATE_HEAL_REASON_CODES = new Set([
  'daemon_down',
  'git_bare',
  'false_needs_input',
  'run_stale',
  'outcome_invalid',
]);

/**
 * @param {import('./health.js').HealthReason[]} reasons
 */
function hasImmediateHealReason(reasons) {
  return reasons.some((r) => IMMEDIATE_HEAL_REASON_CODES.has(r.code));
}

/**
 * @param {number} strikes
 */
function degradedStrikesMet(strikes) {
  return strikes >= healStrikes();
}

/** Soft hints that may need a heal judge; young CI waits and operator parks are not actionable. */
const ACTIONABLE_SOFT_HINT_CODES = new Set([
  'blocked_slot',
  'stale_needs_input',
  'run_stale',
  'outcome_invalid',
]);

/**
 * @param {HealHint[]} softHints
 */
function actionableSoftHints(softHints) {
  return (softHints || []).filter((h) => ACTIONABLE_SOFT_HINT_CODES.has(h.code));
}

export function shouldSpawnHealJudge(input) {
  const { health, snap, softHints, playbookRemaining } = input;
  const strikes = Number(input.strikes) || 0;
  if (ciMainGuardHealGated(health, snap, strikes)) {
    return false;
  }
  const hardReasons = [...(health.reasons || []), ...playbookRemaining];
  if (playbookRemaining.length > 0) {
    return hasImmediateHealReason(playbookRemaining) || degradedStrikesMet(strikes);
  }
  if (health.verdict === 'degraded') {
    return hasImmediateHealReason(hardReasons) || degradedStrikesMet(strikes);
  }
  if (health.verdict === 'paused') {
    return false;
  }
  if (actionableSoftHints(softHints).length > 0) {
    return true;
  }
  if (health.verdict === 'idle_done' && quietReviewOrLanding(snap)) {
    return false;
  }
  return false;
}

/**
 * Defer heal when main-guard pressure stacks with a false CI stall until two
 * consecutive degraded ticks without slot progress.
 *
 * @param {import('./health.js').HealthResult} health
 * @param {any} snap
 * @param {number} strikes
 */
function ciMainGuardHealGated(health, snap, strikes) {
  const codes = new Set((health.reasons || []).map((r) => r.code));
  if (!codes.has('awaiting_ci_stall')) {
    return false;
  }
  const mainGuard =
    codes.has('main_guard') ||
    Boolean(snap.mainGuard) ||
    Boolean(snap.mergeQueue?.mainGuard?.pausedClaiming);
  if (!mainGuard) {
    return false;
  }
  if (health.progressing) {
    return true;
  }
  return strikes < 2;
}

/**
 * @param {any} slot
 * @param {string} root
 * @param {number} now
 */
function slotRow(slot, root, now, mqByIssue) {
  let run = null;
  if (slot.worktree) {
    try {
      assertApprovedPath(root, slot.worktree);
      if (safeExists(root, slot.worktree, 'approved')) {
        run = inspectRunMeta(readRunMeta(slot.worktree), now);
      }
    } catch {
      run = null;
    }
  }
  return {
    issue: slot.issue,
    phase: slot.phase,
    owner: slot.owner,
    branch: slot.branch,
    lastGate: slot.lastGate || null,
    parkClass: slot.parkClass || null,
    needsInputReason: slot.needsInputReason || null,
    resumesUsed: slot.resumesUsed || 0,
    claimedAt: slot.claimedAt || null,
    awaitingCiSince: slot.awaitingCiSince || null,
    ciPendingSince: slot.ciPendingSince || null,
    falseNeedsInput: isFalseNeedsInput(slot, mqByIssue),
    runStatus: run?.status || null,
    runError: run?.error || null,
    waiting: slotWaiting(slot, run),
    provision: slot.provision?.status || null,
  };
}

/**
 * Full operational digest for the heal judge agent.
 *
 * @param {string} root
 * @param {{
 *   snap: any,
 *   health: import('./health.js').HealthResult,
 *   softHints: HealHint[],
 *   playbookActions: Array<Record<string, unknown>>,
 *   playbookRemaining: import('./health.js').HealthReason[],
 *   infraTransientStreak?: number,
 * }} input
 */
export function buildOperationalDigest(root, input) {
  const { snap, health, softHints, playbookActions, playbookRemaining } = input;
  const now = snap.now ?? Date.now();
  const status = buildStatus(root, { queue: false, rateLimit: false });
  const mqByIssue = mergeQueueByIssue(snap.mergeQueue);
  const slots = (snap.registry?.slots || []).map((slot) => slotRow(slot, root, now, mqByIssue));

  return {
    at: new Date(now).toISOString(),
    pipeline: 'observe-judge-act',
    heuristicVerdict: {
      verdict: health.verdict,
      progressing: health.progressing,
      reasons: health.reasons,
      checkedAt: health.checkedAt,
    },
    softHints,
    playbook: {
      actions: playbookActions,
      remaining: playbookRemaining,
    },
    daemon: {
      alive: Boolean(status.daemonAlive),
      heartbeat: status.heartbeat,
      pausedUntil: status.pausedUntil,
      rateLimitedUntil: status.rateLimitedUntil,
    },
    capacity: {
      active: status.active,
      maxSlots: status.maxSlots,
      claimable: snap.claimable,
      inFlight: snap.inFlight,
    },
    mainGuard: status.mainGuard,
    mergeQueue: {
      depth: snap.mqDepth,
      mqStatus: snap.mqStatus,
      mqOldestAgeSec: snap.mqOldestAge,
      active: snap.mergeQueue?.active || null,
      itemsPending: (snap.mergeQueue?.items || []).filter((item) => item.status !== 'done').length,
    },
    metrics: {
      stallSlots: snap.stallSlots,
      falseNeedsInput: snap.falseNeedsInput,
      gitBare: snap.gitBare,
      tickAgeSeconds: snap.tickAgeSeconds,
      tickResult: snap.tickResult,
      tickErrors: snap.summary?.errors || [],
      infraTransientStreak: input.infraTransientStreak ?? 0,
      phaseCounts: snap.phaseCounts,
      gateCounts: snap.gateCounts,
      awaitingCiAges: snap.awaitingAges,
    },
    slots,
    needsYou: status.needsYou,
    registryInfra: snap.registry?.infra || {},
  };
}
