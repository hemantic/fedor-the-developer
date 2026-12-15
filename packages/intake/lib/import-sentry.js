import { upsertIntakeIssue } from './issues.js';
import { buildSentryTicketBody, isSentryNoise, sanitizeTitle } from './sentry.js';
import { loadState, saveState } from './state.js';

/**
 * Normalize one issue blob from Sentry MCP (`search_issues` / `get_sentry_resource`)
 * into the shape `buildSentryTicketBody` expects.
 *
 * @param {object} raw
 */
export function normalizeSentryIssue(raw) {
  const shortId = String(raw.shortId || raw.short_id || raw.id || '').trim();
  const title = String(raw.title || raw.metadata?.title || raw.culprit || 'unresolved error');
  const culprit = String(raw.culprit || raw.metadata?.filename || '');
  const count = Number(raw.count ?? raw.userCount ?? raw.times_seen ?? 0);
  return {
    shortId,
    id: raw.id || shortId,
    title,
    culprit,
    count,
    firstSeen: raw.firstSeen || raw.first_seen || '',
    level: raw.level || '',
    platform: raw.platform || '',
    permalink: raw.permalink || raw.web_url || raw.url || '',
  };
}

/**
 * Import issues collected via the Sentry MCP / `sentry-debug-issue` skill.
 * Use for one-off imports when the Sentry module is off or MCP is unavailable from the daemon.
 *
 * @param {string} root
 * @param {object[]} issues
 * @param {{ minEvents?: number }} [opts]
 */
export function importSentryIssues(root, issues, opts = {}) {
  const state = loadState(root);
  const minEvents = opts.minEvents ?? 1;
  /** @type {number[]} */
  const created = [];
  /** @type {number[]} */
  const commented = [];
  /** @type {string[]} */
  const skipped = [];

  for (const raw of issues || []) {
    const issue = normalizeSentryIssue(raw);
    if (!issue.shortId) {
      skipped.push('missing shortId');
      continue;
    }
    if (Number.isFinite(issue.count) && issue.count > 0 && issue.count < minEvents) {
      skipped.push(`${issue.shortId}: below event threshold`);
      continue;
    }
    if (isSentryNoise(issue.title, issue.culprit)) {
      skipped.push(`${issue.shortId}: noise filter`);
      continue;
    }
    const result = upsertIntakeIssue(root, state, {
      source: 'sentry',
      externalId: issue.shortId,
      title: `Sentry: ${issue.shortId} ${sanitizeTitle(issue.title)}`,
      body: buildSentryTicketBody(issue),
      ship: 'auto',
      withGo: true,
    });
    if (result.action === 'created' && result.issue) {
      created.push(result.issue);
    } else if (result.action === 'commented' && result.issue) {
      commented.push(result.issue);
    } else if (result.action === 'skipped') {
      skipped.push(result.reason || 'skipped');
    }
  }

  saveState(state, root);
  return { created, commented, skipped };
}
