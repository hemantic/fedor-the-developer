import fs from 'node:fs';
import path from 'node:path';
import { dispatchHome } from './paths.js';
import { buildStatus } from './status.js';

/**
 * @param {Date} day
 */
function dayKey(day) {
  return day.toISOString().slice(0, 10);
}

/**
 * @param {string} root
 * @param {{ now?: Date }} [opts]
 */
export function buildSummary(root, opts = {}) {
  const now = opts.now || new Date();
  const today = dayKey(now);
  const yesterdayDate = new Date(now);
  yesterdayDate.setUTCDate(yesterdayDate.getUTCDate() - 1);
  const yesterday = dayKey(yesterdayDate);

  const events = readAllHomeEvents(root);
  const status = buildStatus(root, { queue: false });

  return {
    today: summarizeDay(events, today),
    yesterday: summarizeDay(events, yesterday),
    needsYou: (status.slots || [])
      .filter((slot) =>
        ['awaiting_approve', 'needs_input', 'awaiting_series', 'review', 'blocked'].includes(
          slot.phase,
        ),
      )
      .map((slot) => ({
        issue: slot.issue,
        phase: slot.phase,
        waiting: slot.waiting,
      })),
  };
}

/**
 * @param {ReturnType<typeof buildSummary>} report
 */
export function formatSummary(report) {
  const lines = [];
  lines.push('## Today');
  lines.push(...formatDay(report.today));
  lines.push('');
  lines.push('## Yesterday');
  lines.push(...formatDay(report.yesterday));
  lines.push('');
  lines.push('## Needs you now');
  if (!report.needsYou.length) {
    lines.push('(none)');
  } else {
    for (const row of report.needsYou) {
      lines.push(`#${row.issue}  ${row.phase}  waiting on ${row.waiting}`);
    }
  }
  return lines.join('\n');
}

/**
 * @param {ReturnType<typeof summarizeDay>} day
 */
function formatDay(day) {
  const failBits = Object.entries(day.ciFailureClasses)
    .map(([name, count]) => `${name}=${count}`)
    .join(', ');
  return [
    `claimed: ${day.claimed}`,
    `reviewed: ${day.reviewed}`,
    `landed: ${day.landed}`,
    `needs-you: ${day.needsYou}`,
    `ci failures: ${failBits || 'none'}`,
  ];
}

/**
 * @param {Array<Record<string, unknown>>} events
 * @param {string} day
 */
function summarizeDay(events, day) {
  const inDay = events.filter((event) => String(event.at || '').startsWith(day));
  /** @type {Record<string, number>} */
  const ciFailureClasses = {};
  let claimed = 0;
  let reviewed = 0;
  let landed = 0;
  let needsYou = 0;
  for (const event of inDay) {
    const type = String(event.type || '');
    if (
      type === 'claimed' ||
      (type === 'phase' && event.to === 'provisioning' && event.from == null)
    ) {
      claimed += 1;
    }
    if (type === 'phase' && event.to === 'review') {
      reviewed += 1;
    }
    if (type === 'land_result' && (event.status === 'done' || event.ok === true)) {
      landed += 1;
    }
    if (
      type === 'phase' &&
      (event.to === 'needs_input' ||
        event.to === 'blocked' ||
        event.to === 'awaiting_approve' ||
        event.to === 'review')
    ) {
      needsYou += 1;
    }
    if (type === 'ci_class' && event.class) {
      const key = String(event.class);
      ciFailureClasses[key] = (ciFailureClasses[key] || 0) + 1;
    }
  }
  return { claimed, reviewed, landed, needsYou, ciFailureClasses };
}

/**
 * @param {string} root
 * @returns {Array<Record<string, unknown>>}
 */
function readAllHomeEvents(root) {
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
    const file = path.join(dir, name);
    const text = fs.readFileSync(file, 'utf8');
    for (const raw of text.split('\n')) {
      const line = raw.trim();
      if (!line) {
        continue;
      }
      try {
        out.push(JSON.parse(line));
      } catch {
        // skip
      }
    }
  }
  return out;
}
