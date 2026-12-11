import fs from 'node:fs';
import path from 'node:path';
import {
  dispatchHome,
  improveBriefPath,
  metricsCountersPath,
  metricsRunsPath,
  metricsTasksPath,
} from './paths.js';
import { isQualityOrBudgetParkClass } from './park-reason.js';
import { seriesFollowUpCountFromEvents } from './series-dependency.js';

/** @typedef {'manual_interventions'|'ci_iterations_to_green'|'tokens_per_task'} ImprovePriority */
/** @typedef {'harness'|'project'} ImproveOwner */

/**
 * Where a bottleneck's fix lands. Harness fixes are the dispatcher checkout.
 * Project fixes are that repo's process docs and skills. History is not mixed.
 *
 * @param {string} id
 * @returns {ImproveOwner}
 */
export function improveOwner(id) {
  if (id === 'ci_iteration_cost') {
    return 'project';
  }
  return 'harness';
}

export const DEFAULT_PRIORITIES = /** @type {ImprovePriority[]} */ ([
  'manual_interventions',
  'ci_iterations_to_green',
  'tokens_per_task',
]);

/**
 * @param {unknown} value
 * @returns {ImprovePriority[]}
 */
export function normalizePriorities(value) {
  const allowed = new Set(DEFAULT_PRIORITIES);
  const list = Array.isArray(value) ? value : DEFAULT_PRIORITIES;
  /** @type {ImprovePriority[]} */
  const out = [];
  for (const item of list) {
    const key = String(item);
    if (
      allowed.has(/** @type {ImprovePriority} */ (key)) &&
      !out.includes(/** @type {ImprovePriority} */ (key))
    ) {
      out.push(/** @type {ImprovePriority} */ (key));
    }
  }
  return out.length ? out : [...DEFAULT_PRIORITIES];
}

/** Prompts that count as rework in the follow-up share. */
const WINDOW_REWORK_PROMPTS = new Set([
  'follow-up',
  'fix-ci',
  'fix-prepush',
  'resume',
  'fix-conflict',
]);

/**
 * @param {Record<string, unknown>} row
 */
function runTimestamp(row) {
  const t = Date.parse(String(row.finishedAt || row.at || ''));
  return Number.isFinite(t) ? t : NaN;
}

/**
 * Finished SDK runs in the rolling window. Lifetime counters stay beside
 * these figures; candidacy for follow-up share uses this window only.
 *
 * @param {Array<Record<string, unknown>>} runs
 * @param {number} sinceMs
 */
function windowReworkFromRuns(runs, sinceMs) {
  let followUp = 0;
  let fixCi = 0;
  let fixPrepush = 0;
  let resume = 0;
  let fixConflict = 0;
  const issuesWithFollowUp = new Set();
  const reworkIssues = new Set();
  /** @type {Record<string, number>} */
  const followUpByIssue = {};
  for (const row of runs) {
    const at = runTimestamp(row);
    if (!Number.isFinite(at) || at < sinceMs) {
      continue;
    }
    const prompt = String(row.prompt || row.stage || '');
    if (!WINDOW_REWORK_PROMPTS.has(prompt)) {
      continue;
    }
    const issue = String(row.issue ?? '');
    if (issue && issue !== '0') {
      reworkIssues.add(issue);
    }
    if (prompt === 'follow-up') {
      followUp += 1;
      if (issue && issue !== '0') {
        issuesWithFollowUp.add(issue);
        followUpByIssue[issue] = (followUpByIssue[issue] || 0) + 1;
      }
    } else if (prompt === 'fix-ci') {
      fixCi += 1;
    } else if (prompt === 'fix-prepush') {
      fixPrepush += 1;
    } else if (prompt === 'resume') {
      resume += 1;
    } else if (prompt === 'fix-conflict') {
      fixConflict += 1;
    }
  }
  const autoRework = fixCi + fixPrepush + resume + fixConflict;
  return {
    followUp,
    autoRework,
    reworkTotal: autoRework + followUp,
    issuesWithFollowUp,
    reworkIssues,
    followUpByIssue,
  };
}

/**
 * @param {Record<string, number>} followUpByIssue
 */
function topFollowUpRows(followUpByIssue) {
  return Object.entries(followUpByIssue)
    .map(([issue, count]) => ({ issue: Number(issue), count }))
    .filter((row) => Number.isFinite(row.issue))
    .sort((a, b) => b.count - a.count)
    .slice(0, 8);
}

/**
 * @param {string} root
 * @param {{ windowDays?: number, now?: Date, priorities?: ImprovePriority[] }} [opts]
 */
export function analyzeDispatchImprove(root, opts = {}) {
  const now = opts.now || new Date();
  const windowDays =
    Number.isFinite(opts.windowDays) && (opts.windowDays || 0) > 0 ? opts.windowDays : 7;
  const sinceMs = now.getTime() - windowDays * 24 * 60 * 60 * 1000;
  const priorities = normalizePriorities(opts.priorities);

  const counters = readJson(metricsCountersPath(root)) || {};
  const events = readAllEvents(root);
  const inWindow = events.filter((e) => Date.parse(String(e.at || '')) >= sinceMs);
  const heal = readHealLaunches(root).filter((e) => Date.parse(String(e.at || '')) >= sinceMs);
  const tasks = readJsonl(metricsTasksPath(root));
  const runs = readJsonl(metricsRunsPath(root));

  const launches = counters.launches || {};
  const followUpLifetime = Number(launches['follow-up'] || 0);
  const fixCi = Number(launches['fix-ci'] || 0);
  const fixPrepush = Number(launches['fix-prepush'] || 0);
  const resume = Number(launches.resume || 0);
  const fixConflict = Number(launches['fix-conflict'] || 0);
  const autoReworkLifetime = fixCi + fixPrepush + resume + fixConflict;
  const reworkTotalLifetime = autoReworkLifetime + followUpLifetime;

  const rework = counters.rework || {};
  const issuesWithFollowUpLifetime = new Set();
  const issuesWithFixCi = new Set();
  for (const key of Object.keys(rework)) {
    const [issue, kind] = key.split(':');
    if (kind === 'follow-up') {
      issuesWithFollowUpLifetime.add(issue);
    }
    if (kind === 'fix-ci') {
      issuesWithFixCi.add(issue);
    }
  }
  const reworkIssuesLifetime = new Set(Object.keys(rework).map((k) => k.split(':')[0]));
  const windowRework = windowReworkFromRuns(runs, sinceMs);

  const publish = counters.publish || {};
  const publishOk = Number(publish.ok || 0);
  const publishFail =
    Number(publish['prepush-failed'] || 0) +
    Number(publish['vendor-infra-failed'] || 0) +
    Number(publish['format-failed'] || 0) +
    Number(publish['push-failed'] || 0);
  const publishAttempts = publishOk + publishFail;

  const needsInputEvents = inWindow.filter((e) => e.type === 'needs_input');
  const classifiedParks = needsInputEvents.filter((e) => e.park_class);
  const qualityParks = classifiedParks.filter((e) =>
    isQualityOrBudgetParkClass(String(e.park_class || '')),
  );
  const qualityExhaustedParks = [
    ...needsInputEvents.filter((e) => e.park_class === 'quality_exhausted'),
    ...inWindow.filter((e) => e.type === 'blocked' && e.park_class === 'quality_exhausted'),
  ];
  const unclassifiedQualityParks = needsInputEvents.filter(
    (e) =>
      !e.park_class &&
      /Quality failed|prepush still fails|Resume budget/i.test(String(e.reason || '')),
  );

  /** @type {Record<string, number>} */
  const followUpByIssueLifetime = {};
  for (const key of Object.keys(rework)) {
    const [issue, kind] = key.split(':');
    if (kind === 'follow-up' && issue) {
      followUpByIssueLifetime[issue] =
        (followUpByIssueLifetime[issue] || 0) + (Number(rework[key]) || 0);
    }
  }
  const topFollowUpIssues = topFollowUpRows(followUpByIssueLifetime);
  const topFollowUpIssuesInWindow = topFollowUpRows(windowRework.followUpByIssue);

  const tokens = counters.tokens || {};
  /** @type {Record<string, { input: number, output: number }>} */
  const tokensByIssue = {};
  for (const [key, value] of Object.entries(tokens)) {
    const [issue, , , io] = key.split(':');
    if (!issue || !io) {
      continue;
    }
    tokensByIssue[issue] = tokensByIssue[issue] || { input: 0, output: 0 };
    if (io === 'input') {
      tokensByIssue[issue].input += Number(value) || 0;
    }
    if (io === 'output') {
      tokensByIssue[issue].output += Number(value) || 0;
    }
  }
  const tokenRows = Object.entries(tokensByIssue)
    .map(([issue, t]) => ({
      issue: Number(issue),
      input: t.input,
      output: t.output,
      total: t.input + t.output,
    }))
    .sort((a, b) => b.total - a.total);
  const avgTokens =
    tokenRows.length > 0 ? tokenRows.reduce((s, r) => s + r.total, 0) / tokenRows.length : 0;

  const seriesFollowUpCount = seriesFollowUpCountFromEvents(root, rework);
  // Gate on the rolling window. Lifetime totals stay in the brief so a short
  // window cannot hide a regression without the side-by-side figures.
  const followUpShare =
    windowRework.reworkTotal > 0 ? windowRework.followUp / windowRework.reworkTotal : 0;
  const followUpIssueShare =
    windowRework.reworkIssues.size > 0
      ? windowRework.issuesWithFollowUp.size / windowRework.reworkIssues.size
      : 0;
  const followUpShareLifetime =
    reworkTotalLifetime > 0 ? followUpLifetime / reworkTotalLifetime : 0;
  const followUpIssueShareLifetime =
    reworkIssuesLifetime.size > 0 ? issuesWithFollowUpLifetime.size / reworkIssuesLifetime.size : 0;
  const publishFailRate = publishAttempts > 0 ? publishFail / publishAttempts : 0;
  const avgFixCi =
    issuesWithFixCi.size > 0
      ? [...issuesWithFixCi].reduce((s, issue) => s + Number(rework[`${issue}:fix-ci`] || 0), 0) /
        issuesWithFixCi.size
      : 0;

  /** @type {Array<{ id: string, owner: ImproveOwner, priority: ImprovePriority, score: number, title: string, evidence: string[] }>} */
  const candidates = [];

  const terminalBudgetBlockedInWindow = inWindow.filter(
    (e) => e.type === 'blocked' && isQualityOrBudgetParkClass(String(e.park_class || '')),
  );
  const needsInputBudgetParkSignal = qualityParks.length + unclassifiedQualityParks.length;
  const manualNudgeGate =
    followUpIssueShare >= 0.35 ||
    followUpShare >= 0.12 ||
    needsInputBudgetParkSignal >= 3 ||
    unclassifiedQualityParks.length >= 2;
  if (manualNudgeGate) {
    const classifiedShare =
      needsInputEvents.length > 0 ? classifiedParks.length / needsInputEvents.length : 0;
    candidates.push({
      id: 'manual_nudge_rate',
      owner: improveOwner('manual_nudge_rate'),
      priority: 'manual_interventions',
      score:
        Math.max(followUpIssueShare, followUpShare) +
        needsInputBudgetParkSignal * 0.05 +
        terminalBudgetBlockedInWindow.length * 0.02,
      title: 'Too many operator nudges (follow-up / needs_input parks)',
      evidence: [
        `follow_up_in_window=${windowRework.followUp} (${(followUpShare * 100).toFixed(0)}% of window rework launches; windowDays=${windowDays})`,
        `follow_up_lifetime=${followUpLifetime} (${(followUpShareLifetime * 100).toFixed(0)}% of lifetime rework launches)`,
        `issues with follow-up in window=${windowRework.issuesWithFollowUp.size}/${windowRework.reworkIssues.size || 0}`,
        `issues with follow-up lifetime=${issuesWithFollowUpLifetime.size}/${reworkIssuesLifetime.size || 0}`,
        `needs_input events in window=${needsInputEvents.length} (classified park_class=${classifiedParks.length}, ${(classifiedShare * 100).toFixed(0)}%)`,
        `quality/budget parks in needs_input (classified=${qualityParks.length}, legacy-unclassified=${unclassifiedQualityParks.length})`,
        `terminal budget blocked in window=${terminalBudgetBlockedInWindow.length} (context; does not alone gate candidacy)`,
        `quality_exhausted_parks_in_window=${qualityExhaustedParks.length}`,
        `unclassified_quality_parks=${unclassifiedQualityParks.length}`,
        `series_follow_up_count=${seriesFollowUpCount}`,
        topFollowUpIssuesInWindow.length
          ? `top follow-up in window: ${topFollowUpIssuesInWindow.map((r) => `#${r.issue}=${r.count}`).join(', ')}`
          : 'top follow-up in window: (none)',
        topFollowUpIssues.length
          ? `top follow-up lifetime: ${topFollowUpIssues.map((r) => `#${r.issue}=${r.count}`).join(', ')}`
          : 'top follow-up lifetime: (none)',
      ],
    });
  }

  if (avgFixCi >= 2 || fixCi >= 10 || publishFailRate >= 0.4) {
    candidates.push({
      id: 'ci_iteration_cost',
      owner: improveOwner('ci_iteration_cost'),
      priority: 'ci_iterations_to_green',
      score: avgFixCi / 5 + publishFailRate + fixCi / 50,
      title: 'High iterations before green Quality / publish',
      evidence: [
        `fix-ci launches lifetime=${fixCi}; avg fix-ci per issue with any=${avgFixCi.toFixed(2)}`,
        `fix-prepush launches lifetime=${fixPrepush}`,
        `publish fail rate lifetime=${(publishFailRate * 100).toFixed(0)}% (ok=${publishOk}, fail=${publishFail})`,
      ],
    });
  }

  if (avgTokens >= 8_000_000 || (tokenRows[0] && tokenRows[0].total >= 20_000_000)) {
    candidates.push({
      id: 'token_spend',
      owner: improveOwner('token_spend'),
      priority: 'tokens_per_task',
      score: avgTokens / 50_000_000 + (tokenRows[0]?.total || 0) / 100_000_000,
      title: 'High token spend per dispatch issue',
      evidence: [
        `avg tokens/issue (lifetime ledger)=${(avgTokens / 1e6).toFixed(1)}M across ${tokenRows.length} issues`,
        tokenRows[0]
          ? `top issue #${tokenRows[0].issue}=${(tokenRows[0].total / 1e6).toFixed(1)}M`
          : 'no token rows',
        `runs.jsonl lines=${runs.length}; tasks.jsonl lines=${tasks.length}`,
      ],
    });
  }

  const healFinished = heal.filter(
    (h) =>
      h.kind === 'agent' && ['done', 'needs_input', 'blocked'].includes(String(h.result || '')),
  );
  const healThemes = summarizeHealThemes(healFinished);
  const prevHealThemes = readPreviousHealThemeBreakdown(root);
  const healThemeDelta = healThemeBreakdownDelta(healThemes.counts, prevHealThemes);
  // Soft signal only — spawn/done pairs inflate raw launch rows.
  if (healFinished.length >= 4) {
    candidates.push({
      id: 'heal_churn',
      owner: improveOwner('heal_churn'),
      priority: 'manual_interventions',
      score: Math.min(0.45, healFinished.length / 40),
      title: 'Frequent self-heal launches (control-plane churn)',
      evidence: [
        `heal agent outcomes in window=${healFinished.length} (raw launch rows=${heal.length})`,
        `heal_theme_breakdown=${formatThemeCounts(healThemes.counts)}`,
        `heal_theme_breakdown_delta=${formatThemeCounts(healThemeDelta)}`,
        `heal_transient_tick_errors=${healThemes.transientTickErrors}`,
        'Often correlates with out-of-band main moves or false needs_input.',
      ],
    });
  }

  const ranked = rankCandidates(candidates, priorities);

  return {
    at: now.toISOString(),
    windowDays,
    priorities,
    stats: {
      launches,
      publish,
      followUp: followUpLifetime,
      follow_up_in_window: windowRework.followUp,
      follow_up_lifetime: followUpLifetime,
      autoRework: windowRework.autoRework,
      autoReworkLifetime,
      followUpShare,
      followUpIssueShare,
      followUpShareLifetime,
      followUpIssueShareLifetime,
      reworkIssueCount: windowRework.reworkIssues.size,
      reworkIssueCountLifetime: reworkIssuesLifetime.size,
      followUpIssueCount: windowRework.issuesWithFollowUp.size,
      followUpIssueCountLifetime: issuesWithFollowUpLifetime.size,
      quality_exhausted_parks_in_window: qualityExhaustedParks.length,
      topFollowUpIssuesInWindow,
      fixCi,
      fixPrepush,
      avgFixCi,
      publishFailRate,
      needsInputInWindow: needsInputEvents.length,
      classifiedNeedsInputInWindow: classifiedParks.length,
      needsInputClassifiedShare:
        needsInputEvents.length > 0 ? classifiedParks.length / needsInputEvents.length : 0,
      qualityParksInWindow: qualityParks.length,
      legacyQualityParksInWindow: unclassifiedQualityParks.length,
      unclassifiedQualityParks: unclassifiedQualityParks.length,
      seriesFollowUpCount,
      topFollowUpIssues,
      healInWindow: heal.length,
      heal_theme_breakdown: healThemes.counts,
      heal_theme_breakdown_delta: healThemeDelta,
      heal_transient_tick_errors: healThemes.transientTickErrors,
      avgTokens,
      topTokenIssues: tokenRows.slice(0, 5),
      eventsInWindow: inWindow.length,
    },
    candidates: ranked,
    bottleneck: ranked[0] || null,
  };
}

/** @type {Array<[string, RegExp]>} */
const HEAL_THEME_RULES = [
  ['main_guard', /main[-_ ]?guard|origin\/main|refreshMainGuard|unexpected main|out-of-band/i],
  ['false_needs_input', /false[_ ]needs_input|needs_input unpark|unpark|gate\/reason mismatch/i],
  ['merge_queue', /merge[-_ ]?queue|stale active|non-ff|fast-forward|not a fast-forward/i],
  ['infra_transient', /infra_transient|api\.github\.com|error connecting|fetch failed/i],
  ['tick_errors', /\btick_errors\b/i],
  ['slot_idle', /slot_idle/i],
];

/**
 * Counts finished heal outcomes by reason code and summary keyword.
 * `transientTickErrors` is the subset whose only theme is a GitHub fetch blip.
 *
 * @param {Array<Record<string, unknown>>} rows
 */
export function summarizeHealThemes(rows) {
  /** @type {Record<string, number>} */
  const counts = {};
  let transientTickErrors = 0;
  for (const row of rows || []) {
    const themes = healThemesForRow(row);
    if (!themes.length) {
      counts.other = (counts.other || 0) + 1;
      continue;
    }
    for (const theme of themes) {
      counts[theme] = (counts[theme] || 0) + 1;
    }
    const operational = themes.filter((theme) => theme !== 'tick_errors');
    if (operational.length === 1 && operational[0] === 'infra_transient') {
      transientTickErrors += 1;
    }
  }
  return { counts, transientTickErrors };
}

/**
 * @param {Record<string, unknown>} row
 * @returns {string[]}
 */
function healThemesForRow(row) {
  /** @type {string[]} */
  const parts = [row.summary, row.reason, row.error].map((part) => String(part || ''));
  if (Array.isArray(row.reasons)) {
    for (const reason of row.reasons) {
      if (reason && typeof reason === 'object') {
        const coded = /** @type {{ code?: string, message?: string }} */ (reason);
        parts.push(String(coded.code || ''), String(coded.message || ''));
      } else {
        parts.push(String(reason || ''));
      }
    }
  }
  const text = parts.join(' ');
  /** @type {string[]} */
  const themes = [];
  for (const [code, pattern] of HEAL_THEME_RULES) {
    if (pattern.test(text)) {
      themes.push(code);
    }
  }
  return themes;
}

/**
 * @param {string} root
 */
function readPreviousHealThemeBreakdown(root) {
  const file = improveBriefPath(root);
  if (!fs.existsSync(file)) {
    return {};
  }
  try {
    const raw = JSON.parse(fs.readFileSync(file, 'utf8'));
    const counts = raw?.stats?.heal_theme_breakdown;
    return counts && typeof counts === 'object'
      ? /** @type {Record<string, number>} */ (counts)
      : {};
  } catch {
    return {};
  }
}

/**
 * @param {Record<string, number>} current
 * @param {Record<string, number>} previous
 */
function healThemeBreakdownDelta(current, previous) {
  const keys = new Set([...Object.keys(current), ...Object.keys(previous)]);
  /** @type {Record<string, number>} */
  const delta = {};
  for (const key of keys) {
    delta[key] = (current[key] || 0) - (previous[key] || 0);
  }
  return delta;
}

/**
 * @param {Record<string, number>} counts
 */
function formatThemeCounts(counts) {
  const keys = Object.keys(counts).sort();
  if (!keys.length) {
    return '(none)';
  }
  return keys.map((key) => `${key}=${counts[key]}`).join(', ');
}

/**
 * @param {Array<{ id: string, owner?: ImproveOwner, priority: ImprovePriority, score: number, title: string, evidence: string[] }>} candidates
 * @param {ImprovePriority[]} priorities
 */
export function rankCandidates(candidates, priorities) {
  const order = new Map(priorities.map((p, i) => [p, i]));
  return [...candidates].sort((a, b) => {
    const pa = order.has(a.priority) ? order.get(a.priority) : 99;
    const pb = order.has(b.priority) ? order.get(b.priority) : 99;
    if (pa !== pb) {
      return /** @type {number} */ (pa) - /** @type {number} */ (pb);
    }
    return b.score - a.score;
  });
}

/**
 * @param {string} root
 */
function readAllEvents(root) {
  const dir = path.join(dispatchHome(root), 'events');
  if (!fs.existsSync(dir)) {
    return [];
  }
  /** @type {Array<Record<string, unknown>>} */
  const out = [];
  for (const name of fs.readdirSync(dir)) {
    if (!name.endsWith('.jsonl')) {
      continue;
    }
    out.push(...readJsonl(path.join(dir, name)));
  }
  return out;
}

/**
 * @param {string} root
 */
function readHealLaunches(root) {
  const file = path.join(dispatchHome(root), 'heal', 'launches.jsonl');
  return readJsonl(file);
}

/**
 * @param {string} file
 */
function readJsonl(file) {
  if (!fs.existsSync(file)) {
    return [];
  }
  /** @type {Array<Record<string, unknown>>} */
  const out = [];
  for (const line of fs.readFileSync(file, 'utf8').split('\n')) {
    const raw = line.trim();
    if (!raw) {
      continue;
    }
    try {
      out.push(JSON.parse(raw));
    } catch {
      // skip
    }
  }
  return out;
}

/**
 * @param {string} file
 */
function readJson(file) {
  if (!fs.existsSync(file)) {
    return null;
  }
  try {
    return JSON.parse(fs.readFileSync(file, 'utf8'));
  } catch {
    return null;
  }
}
