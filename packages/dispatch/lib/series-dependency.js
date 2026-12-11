import fs from 'node:fs';
import path from 'node:path';
import { classifyPark, detectSeriesDependency, parkReasonConfidence } from './park-reason.js';
import { ghJson } from './gh.js';
import {
  backfillParkClassIntervalMs,
  backfillParkClassLogPath,
  backfillParkClassStatePath,
  dispatchHome,
  metricsCountersPath,
} from './paths.js';
import { safeAppendFile, safeExists, safeReadFile, safeWriteFileAtomic } from './safe-fs.js';

/**
 * @param {string} root
 * @param {number} issueNumber
 */
export function dependencyIssueOpen(root, issueNumber) {
  if (!Number.isFinite(issueNumber) || issueNumber <= 0) {
    return false;
  }
  try {
    const data = ghJson(['issue', 'view', String(issueNumber), '--json', 'state'], { cwd: root });
    return String(data?.state || '').toUpperCase() === 'OPEN';
  } catch {
    return true;
  }
}

/**
 * @param {string} root
 * @param {number} issue
 */
export function followUpCountForIssue(root, issue) {
  const file = metricsCountersPath(root);
  if (!fs.existsSync(file)) {
    return 0;
  }
  try {
    const counters = JSON.parse(fs.readFileSync(file, 'utf8'));
    return Number(counters?.rework?.[`${issue}:follow-up`] || 0);
  } catch {
    return 0;
  }
}

/**
 * Repeated follow-ups with the same park class require `/new batch` or `/retry`.
 *
 * @param {import('./registry.js').Slot} slot
 * @param {import('./decide.js').Observations} obs
 */
export function followUpNudgeGuardActive(slot, obs) {
  const count = obs.followUpCount ?? 0;
  if (count < 3) {
    return false;
  }
  if (!slot.parkClass || !slot.parkClassAtPark) {
    return false;
  }
  return slot.parkClass === slot.parkClassAtPark;
}

/**
 * @param {number} dependsOn
 * @param {string} [detail]
 */
export function seriesWaitIssueBody(dependsOn, detail) {
  const lines = [
    '<!-- dispatch-bot -->',
    `Dispatch is waiting on issue **#${dependsOn}** before this slot continues.`,
    '',
    detail ||
      `Unblock when #${dependsOn} is merged or closed; the dispatcher resumes automatically.`,
    '',
    'Comments here are held until the dependency lands (no follow-up batch).',
    'Use `/new batch` or `/retry` to override and send guidance to the agent anyway.',
  ];
  return lines.join('\n');
}

/**
 * @param {string} reason
 * @param {{ parkClass?: import('./park-reason.js').ParkClass, parkDetail?: string | null }} [hint]
 * @returns {{ parkClass: import('./park-reason.js').ParkClass, parkDetail: string | null, confidence: 'high'|'low' }}
 */
export function classifyNeedsInputEventRow(reason, hint = {}) {
  if (hint.parkClass) {
    return {
      parkClass: hint.parkClass,
      parkDetail: hint.parkDetail || null,
      confidence: 'high',
    };
  }
  const meta = classifyPark({
    reason: reason || undefined,
  });
  return {
    parkClass: meta.parkClass,
    parkDetail: meta.parkDetail,
    confidence: parkReasonConfidence(reason, meta),
  };
}

/**
 * @param {string} root
 * @param {{ dryRun?: boolean }} [opts]
 */
export function backfillParkClassInEvents(root, opts = {}) {
  const eventsDir = path.join(dispatchHome(root), 'events');
  const empty = {
    files: 0,
    updatedRows: 0,
    skippedReasonless: 0,
    lowConfidence: 0,
    lowConfidenceSamples: /** @type {string[]} */ ([]),
  };
  if (!fs.existsSync(eventsDir)) {
    return empty;
  }
  let updatedRows = 0;
  let skippedReasonless = 0;
  let lowConfidence = 0;
  /** @type {string[]} */
  const lowConfidenceSamples = [];
  let files = 0;

  for (const name of fs.readdirSync(eventsDir)) {
    if (!name.endsWith('.jsonl')) {
      continue;
    }
    const file = path.join(eventsDir, name);
    const lines = fs.readFileSync(file, 'utf8').split('\n');
    let changed = false;
    const out = [];
    for (const line of lines) {
      const raw = line.trim();
      if (!raw) {
        continue;
      }
      try {
        const row = JSON.parse(raw);
        const needsClass =
          (row.type === 'needs_input' && !row.park_class) ||
          (row.type === 'phase' && row.to === 'needs_input' && !row.park_class);
        if (!needsClass) {
          out.push(raw);
          continue;
        }
        // Classify from this row's reason only. The live slot's park class
        // belongs to a later state and would mis-label the historical line.
        const reason = row.reason == null ? '' : String(row.reason);
        if (!reason.trim()) {
          skippedReasonless += 1;
          out.push(raw);
          continue;
        }
        const classified = classifyNeedsInputEventRow(reason);
        if (classified.confidence === 'low') {
          lowConfidence += 1;
          if (lowConfidenceSamples.length < 8) {
            lowConfidenceSamples.push(`${name}: ${reason.trim().slice(0, 180)}`);
          }
        }
        row.park_class = classified.parkClass;
        row.park_detail = classified.parkDetail;
        updatedRows += 1;
        changed = true;
        out.push(JSON.stringify(row));
      } catch {
        out.push(raw);
      }
    }
    if (changed && !opts.dryRun) {
      fs.writeFileSync(file, `${out.join('\n')}\n`);
    }
    if (out.length) {
      files += 1;
    }
  }

  return { files, updatedRows, skippedReasonless, lowConfidence, lowConfidenceSamples };
}

/**
 * Daemon hook: rewrite legacy park classes on start and again after the
 * weekly interval. Dry-run reports counts and does not touch event files
 * or the last-run stamp.
 *
 * @param {string} root
 * @param {{ force?: boolean, dryRun?: boolean, now?: Date, log?: boolean, intervalMs?: number }} [opts]
 * @returns {{
 *   skipped: string | null,
 *   updatedRows: number,
 *   skippedReasonless: number,
 *   lowConfidence: number,
 *   at: string | null,
 *   dryRun?: boolean,
 *   files?: number,
 *   lowConfidenceSamples?: string[],
 * }}
 */
export function maybeBackfillParkClass(root, opts = {}) {
  const now = opts.now || new Date();
  const interval = Number.isFinite(opts.intervalMs)
    ? opts.intervalMs
    : backfillParkClassIntervalMs();
  const stateFile = backfillParkClassStatePath(root);
  /** @type {{ at?: string } | null} */
  let last = null;
  if (safeExists(root, stateFile)) {
    try {
      last = JSON.parse(safeReadFile(root, stateFile));
    } catch {
      last = null;
    }
  }
  const lastMs = Date.parse(String(last?.at || ''));
  if (!opts.force && Number.isFinite(lastMs) && now.getTime() - lastMs < interval) {
    return {
      skipped: 'interval',
      updatedRows: 0,
      skippedReasonless: 0,
      lowConfidence: 0,
      at: last?.at || null,
    };
  }
  const result = backfillParkClassInEvents(root, { dryRun: Boolean(opts.dryRun) });
  const row = {
    skipped: null,
    at: now.toISOString(),
    dryRun: Boolean(opts.dryRun),
    ...result,
  };
  if (!opts.dryRun) {
    safeWriteFileAtomic(root, stateFile, `${JSON.stringify(row, null, 2)}\n`);
    safeAppendFile(root, backfillParkClassLogPath(root), `${JSON.stringify(row)}\n`);
  }
  if (opts.log !== false) {
    console.log(
      `dispatch backfill-park-class: updatedRows=${result.updatedRows} skippedReasonless=${result.skippedReasonless} lowConfidence=${result.lowConfidence} dryRun=${Boolean(opts.dryRun)}`,
    );
  }
  return row;
}

/**
 * @param {string} root
 * @param {number} issue
 */
export function lastParkClassForIssue(root, issue) {
  const file = path.join(dispatchHome(root), 'events', `${issue}.jsonl`);
  if (!fs.existsSync(file)) {
    return null;
  }
  let last = null;
  for (const line of fs.readFileSync(file, 'utf8').split('\n')) {
    const raw = line.trim();
    if (!raw) {
      continue;
    }
    try {
      const row = JSON.parse(raw);
      if (row.type === 'needs_input' && row.park_class) {
        last = String(row.park_class);
      }
    } catch {
      // skip
    }
  }
  return last;
}

/**
 * Count follow-ups where the issue's last needs_input park was series_dependency.
 *
 * @param {string} root
 * @param {Record<string, number>} rework
 */
export function seriesFollowUpCountFromEvents(root, rework) {
  /** @type {Record<string, number>} */
  const totals = {};
  for (const key of Object.keys(rework)) {
    const [issue, kind] = key.split(':');
    if (kind === 'follow-up' && issue) {
      totals[issue] = (totals[issue] || 0) + (Number(rework[key]) || 0);
    }
  }
  let count = 0;
  for (const [issue, n] of Object.entries(totals)) {
    if (lastParkClassForIssue(root, Number(issue)) === 'series_dependency') {
      count += n;
    }
  }
  return count;
}

export { detectSeriesDependency };
