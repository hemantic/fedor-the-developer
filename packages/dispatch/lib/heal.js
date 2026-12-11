import { execFileSync } from 'node:child_process';
import { dispatchCliInvocation } from './cli-command.js';
import { inspectRunMeta, spawnAgentRun } from './agent.js';
import { buildOperationalDigest, collectSoftHints, shouldSpawnHealJudge } from './heal-digest.js';
import {
  classifyTickErrors,
  evaluateHealth,
  formatHealth,
  loadHealthState,
  saveHealthState,
} from './health.js';
import {
  MERGE_QUEUE_BRANCH,
  ensureMergeQueueTooling,
  fetchQualityRun,
  loadQueue,
  mergeQueueWorktree,
  repairHollowMergeQueueWorktree,
} from './land.js';
import { qualityWorkflowInFlight } from './pr-gate.js';
import {
  collectSnapshot,
  readObservation,
  recordHealLaunch,
  recordHealthCheck,
  recordTickCounters,
  writeMetricsSnapshot,
} from './metrics.js';
import { consumeImproveOutcome } from './improve.js';
import { notifyOperator } from './notify.js';
import {
  daemonLogPath,
  ensureDir,
  healBriefPath,
  healCooldownMs,
  healDir,
  healEveryTicks,
  healLaunchesPath,
  healOutcomePath,
  healPromptPath,
  healRunMetaPath,
  modelId,
} from './paths.js';
import {
  assertApprovedPath,
  safeAppendFile,
  safeExists,
  safeReadFile,
  safeRename,
  safeUnlink,
  safeWriteFileAtomic,
} from './safe-fs.js';

/**
 * @param {string} root
 * @param {string} dir
 * @returns {{ fixed: boolean, before: string|null, after: string|null, error?: string }}
 */
export function clearBareIfSet(root, dir) {
  if (!dir) {
    return { fixed: false, before: null, after: null };
  }
  let cwd;
  try {
    cwd = assertApprovedPath(root, dir);
  } catch {
    return { fixed: false, before: null, after: null, error: 'path outside approved roots' };
  }
  if (!safeExists(root, cwd, 'approved')) {
    return { fixed: false, before: null, after: null };
  }
  let before = null;
  try {
    before = execFileSync('git', ['config', '--get', 'core.bare'], {
      cwd,
      encoding: 'utf8',
      stdio: ['ignore', 'pipe', 'ignore'],
    }).trim();
  } catch {
    before = null;
  }
  if (before !== 'true') {
    return { fixed: false, before, after: before };
  }
  try {
    execFileSync('git', ['config', 'core.bare', 'false'], {
      cwd,
      encoding: 'utf8',
      stdio: ['ignore', 'pipe', 'ignore'],
    });
    let after = null;
    try {
      after = execFileSync('git', ['config', '--get', 'core.bare'], {
        cwd,
        encoding: 'utf8',
        stdio: ['ignore', 'pipe', 'ignore'],
      }).trim();
    } catch {
      after = null;
    }
    return { fixed: after !== 'true', before, after };
  } catch (err) {
    return { fixed: false, before, after: before, error: err.message };
  }
}

/**
 * Safe local playbook before spawning a heal agent.
 *
 * @param {string} root
 * @param {import('./health.js').HealthReason[]} reasons
 * @param {{
 *   clearBare?: typeof clearBareIfSet,
 *   mainGuard?: import('./land.js').MainGuard|null,
 *   ensureTooling?: typeof ensureMergeQueueTooling,
 *   repairHollow?: typeof repairHollowMergeQueueWorktree,
 *   fetchQuality?: typeof fetchQualityRun,
 * }} [opts]
 */
export function runHealPlaybook(root, reasons, opts = {}) {
  const clearBare = opts.clearBare || clearBareIfSet;
  const ensureTooling = opts.ensureTooling || ensureMergeQueueTooling;
  const repairHollow = opts.repairHollow || repairHollowMergeQueueWorktree;
  const fetchQuality = opts.fetchQuality || fetchQualityRun;
  const actions = [];
  const remaining = [...reasons];
  absorbMainGuard(remaining, actions, opts.mainGuard || null);
  absorbMergeQueueStall(root, remaining, actions, { ensureTooling, repairHollow, fetchQuality });
  if (reasons.some((r) => r.code === 'git_bare')) {
    const home = clearBare(root, root);
    actions.push({ action: 'clear_bare', target: 'main', ...home });
    const mq = clearBare(root, mergeQueueWorktree(root));
    actions.push({ action: 'clear_bare', target: 'merge-queue', ...mq });
    // Only drop git_bare when neither approved checkout remains bare.
    const homeOk = home.before !== 'true' || home.fixed;
    const mqOk = mq.before !== 'true' || mq.fixed;
    if (homeOk && mqOk) {
      for (let i = remaining.length - 1; i >= 0; i -= 1) {
        if (remaining[i].code === 'git_bare') {
          remaining.splice(i, 1);
        }
      }
    }
  }
  return { actions, remaining };
}

/**
 * A paused main-guard with a recorded Quality gate is the tick's job.
 * Drop it before heal strikes so an SDK agent is not spawned to adopt main.
 *
 * @param {import('./health.js').HealthReason[]} remaining
 * @param {Array<Record<string, unknown>>} actions
 * @param {import('./land.js').MainGuard|null} guard
 */
/**
 * @param {string} root
 * @param {import('./health.js').HealthReason[]} remaining
 * @param {Array<Record<string, unknown>>} actions
 * @param {{
 *   ensureTooling: typeof ensureMergeQueueTooling,
 *   repairHollow: typeof repairHollowMergeQueueWorktree,
 *   fetchQuality: typeof fetchQualityRun,
 * }} deps
 */
function absorbMergeQueueStall(root, remaining, actions, deps) {
  if (!remaining.some((r) => r.code === 'merge_queue_stall')) {
    return;
  }
  const tooling = deps.ensureTooling(root);
  actions.push({ action: 'ensure_merge_queue_tooling', ...tooling });
  const hollow = deps.repairHollow(root);
  if (hollow.repaired) {
    actions.push({ action: 'repair_hollow_merge_queue', ...hollow });
  }
  const queue = loadQueue(root);
  const active = queue.active;
  if (!active?.candidateSha) {
    return;
  }
  const run = deps.fetchQuality(root, active.candidateSha, MERGE_QUEUE_BRANCH);
  if (run && qualityWorkflowInFlight(run.status)) {
    for (let i = remaining.length - 1; i >= 0; i -= 1) {
      if (remaining[i].code === 'merge_queue_stall') {
        remaining.splice(i, 1);
      }
    }
    actions.push({
      action: 'heal_avoided',
      reason: 'merge_queue_quality_in_flight',
      runId: run.id,
      status: run.status,
    });
  }
}

function absorbMainGuard(remaining, actions, guard) {
  if (!guard?.pausedClaiming && guard?.qualityGate !== 'green') {
    return;
  }
  const gate = guard?.qualityGate;
  if (gate !== 'pending' && gate !== 'green' && gate !== 'failed' && gate !== 'absent') {
    return;
  }
  let touched = false;
  for (let i = remaining.length - 1; i >= 0; i -= 1) {
    const code = remaining[i].code;
    const message = remaining[i].message || '';
    if (code === 'main_guard' || code === 'mainGuard') {
      remaining.splice(i, 1);
      touched = true;
      continue;
    }
    if (code === 'tick_errors' && /claim|main[-_ ]?guard|infra_transient/i.test(message)) {
      remaining.splice(i, 1);
      touched = true;
    }
  }
  if (!touched) {
    return;
  }
  actions.push({
    action: 'refresh_main_guard',
    fixed: true,
    qualityGate: gate,
    adopted: gate === 'green' && !guard.pausedClaiming,
    pending: gate === 'pending',
  });
}

/**
 * @param {string} root
 * @param {ReturnType<typeof buildOperationalDigest>} digest
 */
export function writeHealBrief(root, digest) {
  ensureDir(healDir(root));
  const file = healBriefPath(root);
  const payload = {
    ...digest,
    daemonLogTail: readDaemonLogTail(root, 80),
  };
  safeWriteFileAtomic(root, file, `${JSON.stringify(payload, null, 2)}\n`);
  return payload;
}

/**
 * @param {string} root
 * @param {number} lines
 */
function readDaemonLogTail(root, lines) {
  const file = daemonLogPath(root);
  if (!safeExists(root, file)) {
    return [];
  }
  try {
    const all = safeReadFile(root, file, 'utf8').trim().split('\n');
    return all.slice(-lines);
  } catch {
    return [];
  }
}

/**
 * @param {string} root
 * @param {ReturnType<typeof buildOperationalDigest>} digest
 */
export function buildHealPrompt(root, digest) {
  const heuristicLines = (digest.heuristicVerdict?.reasons || [])
    .map((r) => `- ${r.code}: ${r.message}`)
    .join('\n');
  const hintLines = (digest.softHints || []).map((h) => `- ${h.code}: ${h.message}`).join('\n');
  const briefAbs = healBriefPath(root);
  const outcomeAbs = healOutcomePath(root);
  return [
    'You are the dispatch self-heal judge for the target checkout.',
    'You receive a full operational digest each heal cadence. Decide whether the control plane needs a fix or is operating normally.',
    '',
    'Hard rules:',
    '- Work only on dispatch infrastructure: the fedor-the-developer checkout (packages/dispatch), local dispatch state under the worktrees home, the launchd or systemd unit, and merge-queue worktree setup.',
    '- Keep edits small. Prefer uncommitted local state fixes over committing on the main checkout.',
    '- Do not edit application product code under app/, resources/, or tests/ unless a dispatch script test requires it.',
    '- Do not merge to main, do not force-push, do not close GitHub issues, do not push unless the brief says push is required to unblock CI.',
    '- Prefer the smallest safe fix that restores progress (claiming, publish, CI park, merge queue).',
    '- A needs_input slot whose reason is a pull request conflict with the base branch is a real wait. Do not move it back to review.',
    '- Operator waits (review, blocked resume budgets, real agent questions) are often healthy — use `no_change` when nothing is stuck.',
    '',
    `Read the operational digest at: ${briefAbs}`,
    `Also use: ${dispatchCliInvocation()} status, health --json, why <issue>, and the daemon log.`,
    '',
    'Heuristic verdict (hints only — not authoritative):',
    `- verdict=${digest.heuristicVerdict?.verdict || 'unknown'}`,
    heuristicLines || '- (no heuristic reasons)',
    '',
    'Soft hints (stalls heuristics may miss):',
    hintLines || '- (none)',
    '',
    `When finished, write ${outcomeAbs} with:`,
    '{ "status": "done"|"no_change"|"needs_input"|"blocked", "summary": "...", "at": "<ISO>" }',
    'Use no_change when the digest is healthy. Use needs_input only when an operator decision is required.',
  ].join('\n');
}

/**
 * @param {string} root
 * @param {{ spawn?: typeof spawnAgentRun }} [opts]
 * @returns {{ spawned: boolean, pid?: number, skipped?: string }}
 */
export function spawnHealAgent(root, opts = {}) {
  ensureDir(healDir(root));
  const metaFile = healRunMetaPath(root);
  const existing = readRunMetaFromFile(root, metaFile);
  const inspected = inspectRunMeta(existing);
  if (inspected.status === 'running') {
    return { spawned: false, skipped: 'heal_running' };
  }

  const outcome = healOutcomePath(root);
  if (safeExists(root, outcome)) {
    safeUnlink(root, outcome);
  }

  const briefFile = healBriefPath(root);
  let digest = null;
  if (safeExists(root, briefFile)) {
    try {
      digest = JSON.parse(safeReadFile(root, briefFile, 'utf8'));
    } catch {
      digest = null;
    }
  }
  if (!digest) {
    const state = loadHealthState(root);
    digest = {
      heuristicVerdict: {
        verdict: state.verdict,
        reasons: state.reasons || [],
        progressing: state.verdict === 'progressing',
        checkedAt: state.checkedAt,
      },
      softHints: [],
    };
  }
  const prompt = buildHealPrompt(root, digest);
  const spawn = opts.spawn || spawnAgentRun;
  const launched = spawn({
    worktree: root,
    prompt,
    model: modelId(),
    promptKind: 'heal',
    stage: 'heal',
    promptFile: healPromptPath(root),
    metaFile,
    clearSlotOutcome: false,
  });
  appendHealLaunch(root, { kind: 'agent', result: 'spawned', pid: launched.pid });
  recordHealLaunch(root, 'agent', 'spawned');
  return { spawned: true, pid: launched.pid };
}

/**
 * @param {string} root
 * @param {string} file
 */
function readRunMetaFromFile(root, file) {
  if (!safeExists(root, file)) {
    return null;
  }
  try {
    return JSON.parse(safeReadFile(root, file, 'utf8'));
  } catch {
    return null;
  }
}

/**
 * @param {string} root
 * @param {Record<string, unknown>} row
 */
/**
 * @param {string} root
 * @param {Array<Record<string, unknown>>} actions
 */
function recordPlaybookOk(root, actions) {
  appendHealLaunch(root, { kind: 'playbook', result: 'ok', actions });
  recordHealLaunch(root, 'playbook', 'ok');
}

function appendHealLaunch(root, row) {
  ensureDir(healDir(root));
  safeAppendFile(
    root,
    healLaunchesPath(root),
    `${JSON.stringify({ at: new Date().toISOString(), ...row })}\n`,
  );
}

/**
 * @param {string} root
 */
function consumeHealOutcome(root) {
  const file = healOutcomePath(root);
  if (!safeExists(root, file)) {
    return null;
  }
  try {
    const raw = JSON.parse(safeReadFile(root, file, 'utf8'));
    if (!raw || typeof raw !== 'object') {
      return null;
    }
    const status = String(raw.status || '');
    if (!['done', 'no_change', 'needs_input', 'blocked'].includes(status)) {
      return null;
    }
    const summary = typeof raw.summary === 'string' ? raw.summary : status;
    appendHealLaunch(root, { kind: 'agent', result: status, summary });
    if (status === 'needs_input' || status === 'blocked') {
      notifyOperator(root, `Dispatch heal ${status}: ${summary}`);
    }
    safeRename(root, file, `${file}.consumed-${Date.now()}`);
    return raw;
  } catch {
    return null;
  }
}

/**
 * After each daemon tick: write metrics, and every N ticks evaluate health / heal.
 *
 * @param {string} root
 * @param {{
 *   tickResult: 'ok'|'error'|'lock_skip'|'rate_limited',
 *   summary?: Record<string, any>,
 *   durationMs?: number,
 *   claimable?: number,
 *   graphqlNodes?: number|null,
 *   forceHealth?: boolean,
 *   now?: number,
 *   spawnHeal?: typeof spawnAgentRun,
 * }} opts
 */
export function observeAfterTick(root, opts) {
  const now = opts.now ?? Date.now();
  recordTickCounters(root, opts.tickResult, opts.summary || {});
  consumeHealOutcome(root);
  try {
    consumeImproveOutcome(root);
  } catch (err) {
    console.error(`dispatch improve consume: ${err?.message || err}`);
  }

  const claimable =
    opts.claimable != null
      ? opts.claimable
      : Math.max(0, Number(opts.summary?.goRemaining ?? opts.summary?.claimable ?? 0));

  const snap = collectSnapshot(root, {
    tickResult: opts.tickResult,
    summary: opts.summary || {},
    durationMs: opts.durationMs,
    claimable,
    graphqlNodes: opts.graphqlNodes,
    now,
  });

  const state = loadHealthState(root);
  state.tickCounter = (Number(state.tickCounter) || 0) + 1;
  const transientHit = classifyTickErrors(opts.summary?.errors).transient.length > 0;
  if (transientHit) {
    state.infraTransientStreak = (Number(state.infraTransientStreak) || 0) + 1;
    if (state.infraTransientStreak === 3) {
      notifyOperator(
        root,
        'Dispatch GitHub API unreachable for 3 consecutive ticks (infra_transient).',
      );
    }
  } else if (opts.tickResult !== 'lock_skip') {
    state.infraTransientStreak = 0;
  }

  const every = healEveryTicks();
  const shouldCheck = opts.forceHealth || state.tickCounter % every === 0;
  /** @type {import('./health.js').HealthResult | null} */
  let health = null;

  if (shouldCheck) {
    health = evaluateHealth(snap, { now, infraTransientStreak: state.infraTransientStreak });
    recordHealthCheck(root, health.verdict);
    state.verdict = health.verdict;
    state.reasons = health.reasons;
    state.checkedAt = health.checkedAt;

    /** @type {{ actions: Array<Record<string, unknown>>, remaining: import('./health.js').HealthReason[] }} */
    let playbook = { actions: [], remaining: [] };
    if (health.verdict === 'degraded') {
      playbook = runHealPlaybook(root, health.reasons, {
        mainGuard: loadQueue(root).mainGuard,
      });
      if (playbook.remaining.length === 0 && playbook.actions.some((action) => action.fixed)) {
        recordPlaybookOk(root, playbook.actions);
        health = {
          verdict: 'progressing',
          reasons: [],
          checkedAt: health.checkedAt,
          progressing: true,
        };
        state.verdict = 'progressing';
        state.reasons = [];
      }
    }

    if (
      opts.summary?.mergeQueue?.mainGuardAdopted ||
      opts.summary?.mergeQueue?.mainGuardQualityGreen
    ) {
      state.strikes = 0;
    } else if (health.verdict === 'degraded') {
      state.strikes = (Number(state.strikes) || 0) + 1;
    } else {
      state.strikes = 0;
    }

    const softHints = collectSoftHints(snap, { now });
    const digest = buildOperationalDigest(root, {
      snap,
      health,
      softHints,
      playbookActions: playbook.actions,
      playbookRemaining: playbook.remaining,
      infraTransientStreak: state.infraTransientStreak,
    });
    writeHealBrief(root, digest);

    const meta = readRunMetaFromFile(root, healRunMetaPath(root));
    const healRun = inspectRunMeta(meta, now);
    state.healInFlight = healRun.status === 'running';

    const cooldownMs = healCooldownMs();
    const lastHeal = Date.parse(state.lastHealAt || '') || 0;
    const cooled = now - lastHeal >= cooldownMs;
    const judgeWanted = shouldSpawnHealJudge({
      health,
      snap,
      softHints,
      playbookRemaining: playbook.remaining,
      strikes: state.strikes,
    });

    if (judgeWanted && cooled && !state.healInFlight) {
      if (playbook.actions.some((action) => action.fixed)) {
        recordPlaybookOk(root, playbook.actions);
      }

      try {
        const launched = spawnHealAgent(root, { spawn: opts.spawnHeal });
        state.lastHealAt = new Date(now).toISOString();
        state.healInFlight = launched.spawned;
        if (!launched.spawned) {
          appendHealLaunch(root, { kind: 'agent', result: launched.skipped || 'skipped' });
          recordHealLaunch(root, 'agent', launched.skipped || 'skipped');
        }
      } catch (err) {
        appendHealLaunch(root, { kind: 'agent', result: 'error', error: err.message });
        recordHealLaunch(root, 'agent', 'error');
      }
    }
  }

  // After a check, healthy is 1 for non-degraded; before first check leave unset.
  const healthyGauge = state.verdict == null ? null : state.verdict === 'degraded' ? 0 : 1;
  snap.healthy = healthyGauge;
  writeMetricsSnapshot(root, snap, { healthy: healthyGauge ?? undefined });
  saveHealthState(root, state);

  return {
    snap,
    health,
    state,
    checked: shouldCheck,
  };
}

/**
 * One-shot health check for `cli.js health` (does not spawn a heal agent and
 * does not rewrite shared Prometheus counters / current.prom).
 *
 * @param {string} root
 * @param {{ json?: boolean }} [opts]
 */
export function runHealthCommand(root, opts = {}) {
  const state = loadHealthState(root);
  const observation = readObservation(root);
  const claimable = observation?.claimable != null ? Number(observation.claimable) || 0 : 0;
  const snap = collectSnapshot(root, {
    tickResult: 'ok',
    summary: {},
    claimable,
    now: Date.now(),
  });
  const health = evaluateHealth(snap);
  if (opts.json) {
    return {
      ...health,
      strikes: state.strikes,
      healInFlight: state.healInFlight,
      lastHealAt: state.lastHealAt,
      note: 'Read-only check; does not launch heal or rewrite current.prom',
      metrics: {
        inFlight: snap.inFlight,
        claimable: snap.claimable,
        stallSlots: snap.stallSlots,
        gitBare: snap.gitBare,
        falseNeedsInput: snap.falseNeedsInput,
      },
    };
  }
  return `${formatHealth(health)}\n(Read-only: does not launch heal or rewrite metrics.)`;
}
