import { readEvents } from './events.js';
import {
  ensureDir,
  metricsDir,
  metricsObservationPath,
  metricsRunsPath,
  metricsTasksPath,
} from './paths.js';
import { safeAppendFile, safeExists, safeReadFile, safeWriteFileAtomic } from './safe-fs.js';
import { renderPrometheus, writePrometheusFile } from './metrics-prom.js';
import { bumpMap, withCounters } from './metrics-counters.js';

export {
  bumpMap,
  emptyCounters,
  loadCounters,
  saveCounters,
  withCounters,
} from './metrics-counters.js';
export {
  promEscapeLabel,
  promLine,
  renderPrometheus,
  writePrometheusFile,
} from './metrics-prom.js';
export { collectSnapshot, probeGitBare } from './metrics-snapshot.js';

/**
 * Persist a tiny observation snapshot for read-only `cli.js health`.
 *
 * @param {string} root
 * @param {{ claimable?: number, at?: string }} observation
 */
export function writeObservation(root, observation) {
  safeWriteFileAtomic(
    root,
    metricsObservationPath(root),
    `${JSON.stringify({ at: observation.at || new Date().toISOString(), claimable: observation.claimable ?? 0 }, null, 2)}\n`,
  );
}

/**
 * @param {string} root
 * @returns {{ at: string, claimable: number } | null}
 */
export function readObservation(root) {
  const file = metricsObservationPath(root);
  if (!safeExists(root, file)) {
    return null;
  }
  try {
    const raw = JSON.parse(safeReadFile(root, file));
    return {
      at: typeof raw.at === 'string' ? raw.at : new Date(0).toISOString(),
      claimable: Number(raw.claimable) || 0,
    };
  } catch {
    return null;
  }
}

/**
 * @param {string} root
 * @param {{ claimable?: number, now?: number }} snap
 * @param {{ healthy?: number }} [extra]
 */
export function writeMetricsSnapshot(root, snap, extra = {}) {
  writePrometheusFile(root, renderPrometheus(snap, extra));
  writeObservation(root, {
    claimable: snap.claimable ?? 0,
    at: new Date(snap.now || Date.now()).toISOString(),
  });
}

/**
 * @param {string} root
 * @param {string} result
 * @param {Record<string, any>} [summary]
 */
export function recordTickCounters(root, result, summary = {}) {
  return withCounters(root, (counters) => {
    bumpMap(counters.ticks, result);
    for (const err of summary.errors || []) {
      bumpMap(counters.tick_errors, String(err.step || 'unknown'));
    }
  });
}

/**
 * @param {string} root
 * @param {string} klass
 */
export function recordCiClass(root, klass) {
  if (!klass) {
    return;
  }
  withCounters(root, (counters) => {
    bumpMap(counters.ci_class, klass);
  });
}

/**
 * @param {string} root
 */
export function recordCiWatchdog(root) {
  withCounters(root, (counters) => {
    counters.ci_watchdog = (Number(counters.ci_watchdog) || 0) + 1;
  });
}

/**
 * @param {string} root
 * @param {string} result
 */
export function recordPublish(root, result) {
  withCounters(root, (counters) => {
    bumpMap(counters.publish, result || 'unknown');
  });
}

/**
 * @param {string} root
 * @param {number|string} issue
 * @param {string} prompt
 */
export function recordLaunch(root, issue, prompt) {
  withCounters(root, (counters) => {
    bumpMap(counters.launches, prompt || 'unknown');
    const rework = new Set(['fix-ci', 'fix-conflict', 'resume', 'follow-up', 'plan-revision']);
    if (rework.has(prompt)) {
      bumpMap(counters.rework, `${issue}:${prompt}`);
    }
  });
}

/**
 * @param {string} root
 * @param {string} kind
 * @param {string} result
 */
export function recordHealLaunch(root, kind, result) {
  withCounters(root, (counters) => {
    bumpMap(counters.heal_launches, `${kind}:${result}`);
  });
}

/**
 * @param {string} root
 * @param {string} verdict
 */
export function recordHealthCheck(root, verdict) {
  withCounters(root, (counters) => {
    bumpMap(counters.health_checks, verdict);
  });
}

/**
 * Append one finished SDK run and bump token / active-second counters.
 *
 * @param {string} root
 * @param {{
 *   issue: number,
 *   stage?: string,
 *   prompt?: string,
 *   model?: string,
 *   startedAt?: string,
 *   finishedAt?: string,
 *   status?: string,
 *   usage?: { input?: number, output?: number, promptTokens?: number, completionTokens?: number } | null,
 * }} run
 */
export function recordFinishedRun(root, run) {
  ensureDir(metricsDir(root));
  const started = Date.parse(run.startedAt || '') || Date.now();
  const finished = Date.parse(run.finishedAt || '') || Date.now();
  const activeSeconds = Math.max(0, (finished - started) / 1000);
  const stage = run.stage || run.prompt || 'unknown';
  const model = run.model || 'unknown';
  const line = {
    at: new Date().toISOString(),
    issue: Number(run.issue) || 0,
    stage,
    prompt: run.prompt || null,
    model,
    startedAt: run.startedAt || null,
    finishedAt: run.finishedAt || null,
    activeSeconds,
    status: run.status || null,
    usage: run.usage || null,
  };
  // Append under the same lock as counter bumps so a failed lock does not leave
  // an orphan JSONL row that gets retried while metricsRecorded stays false.
  return withCounters(root, (counters) => {
    bumpMap(counters.run_active_seconds, `${stage}:${model}`, activeSeconds);
    const usage = run.usage || {};
    const input = Number(usage.input ?? usage.promptTokens);
    const output = Number(usage.output ?? usage.completionTokens);
    if (Number.isFinite(input) && input > 0) {
      bumpMap(counters.tokens, `${line.issue}:${stage}:${model}:input`, input);
    }
    if (Number.isFinite(output) && output > 0) {
      bumpMap(counters.tokens, `${line.issue}:${stage}:${model}:output`, output);
    }
    safeAppendFile(root, metricsRunsPath(root), `${JSON.stringify(line)}\n`);
    return line;
  });
}

/**
 * @param {string} root
 * @param {{
 *   issue: number,
 *   from: string|null,
 *   to: string,
 *   claimedAt?: string|null,
 *   worktree?: string|null,
 * }} opts
 */
export function recordStageComplete(root, opts) {
  const issue = Number(opts.issue);
  if (!Number.isInteger(issue) || issue <= 0) {
    return null;
  }
  const stage = opts.from || 'claimed';
  const events = readEvents(root, issue, {
    worktree: opts.worktree || null,
    limit: 500,
  });
  let stageStarted = null;
  for (let i = events.length - 1; i >= 0; i -= 1) {
    const event = events[i];
    if (event.type === 'phase' && event.to === stage) {
      stageStarted = event.at;
      break;
    }
    if (stage === 'claimed' && event.type === 'claimed') {
      stageStarted = event.at;
      break;
    }
  }
  if (!stageStarted && opts.claimedAt) {
    stageStarted = opts.claimedAt;
  }
  const now = Date.now();
  const wallSeconds = stageStarted
    ? Math.max(0, (now - Date.parse(String(stageStarted))) / 1000)
    : 0;
  const taskWallSeconds = opts.claimedAt
    ? Math.max(0, (now - Date.parse(String(opts.claimedAt))) / 1000)
    : wallSeconds;

  let activeSeconds = 0;
  let tokens = null;
  const runsFile = metricsRunsPath(root);
  if (safeExists(root, runsFile)) {
    const input = { input: 0, output: 0 };
    let sawTokens = false;
    for (const line of safeReadFile(root, runsFile).split('\n')) {
      if (!line.trim()) {
        continue;
      }
      try {
        const row = JSON.parse(line);
        if (Number(row.issue) !== issue) {
          continue;
        }
        if (row.stage && row.stage !== stage && row.prompt !== stage) {
          continue;
        }
        if (
          stageStarted &&
          row.finishedAt &&
          Date.parse(String(row.finishedAt)) < Date.parse(String(stageStarted))
        ) {
          continue;
        }
        activeSeconds += Number(row.activeSeconds) || 0;
        if (row.usage) {
          const inTok = Number(row.usage.input ?? row.usage.promptTokens);
          const outTok = Number(row.usage.output ?? row.usage.completionTokens);
          if (Number.isFinite(inTok)) {
            input.input += inTok;
            sawTokens = true;
          }
          if (Number.isFinite(outTok)) {
            input.output += outTok;
            sawTokens = true;
          }
        }
      } catch {
        // skip bad lines
      }
    }
    if (sawTokens) {
      tokens = input;
    }
  }

  const record = {
    at: new Date().toISOString(),
    issue,
    stage,
    to: opts.to,
    wallSeconds,
    activeSeconds,
    taskWallSeconds,
    tokens,
  };
  ensureDir(metricsDir(root));
  safeAppendFile(root, metricsTasksPath(root), `${JSON.stringify(record)}\n`);
  return record;
}
