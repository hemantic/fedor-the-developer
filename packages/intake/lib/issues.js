import {
  LABEL_GO,
  LABEL_PLAN_REQUIRED,
  LABEL_SHIP_AUTO,
  LABEL_SHIP_REVIEW,
  LABEL_SOURCE_AIKIDO,
  LABEL_SOURCE_GRAFANA,
  LABEL_SOURCE_QUALITY,
  LABEL_SOURCE_SENTRY,
  intakeMarker,
  parseIntakeMarker,
} from './labels.js';
import { commentIssue, createIssue, ghJson, setIssueLabels, updateIssueComment } from './gh.js';
import { maxOpenIntakeIssues } from './paths.js';

const SOURCE_LABEL = {
  sentry: LABEL_SOURCE_SENTRY,
  grafana: LABEL_SOURCE_GRAFANA,
  aikido: LABEL_SOURCE_AIKIDO,
  quality: LABEL_SOURCE_QUALITY,
};

/**
 * @typedef {object} IntakeTicket
 * @property {'sentry'|'grafana'|'aikido'|'quality'} source
 * @property {string} externalId
 * @property {string} title
 * @property {string} body
 * @property {'auto'|'review'} ship
 * @property {boolean} [withGo]
 * @property {boolean} [planRequired]
 */

/**
 * Count open issues that carry an intake source label.
 *
 * @param {string} root
 */
export function countOpenIntakeIssues(root) {
  const issues = listOpenIntakeIssues(root);
  return issues.length;
}

/**
 * @param {string} root
 * @returns {Array<{ number: number, title: string, body: string, labels: string[] }>}
 */
export function listOpenIntakeIssues(root) {
  /** @type {Map<number, { number: number, title: string, body: string, labels: string[] }>} */
  const byNumber = new Map();
  for (const label of [
    LABEL_SOURCE_SENTRY,
    LABEL_SOURCE_GRAFANA,
    LABEL_SOURCE_AIKIDO,
    LABEL_SOURCE_QUALITY,
  ]) {
    try {
      const rows = ghJson(
        [
          'issue',
          'list',
          '--state',
          'open',
          '--label',
          label,
          '--json',
          'number,title,body,labels',
          '--limit',
          '50',
        ],
        { cwd: root },
      );
      for (const row of rows || []) {
        byNumber.set(row.number, {
          number: row.number,
          title: row.title || '',
          body: row.body || '',
          labels: (row.labels || []).map((item) => item.name),
        });
      }
    } catch {
      // label may be missing on a fresh repo; ensureLabels runs earlier
    }
  }
  return [...byNumber.values()];
}

/**
 * Find an open issue for an external signal id (marker or state map).
 *
 * @param {string} root
 * @param {import('./state.js').IntakeState} state
 * @param {'sentry'|'grafana'|'aikido'|'quality'} source
 * @param {string} externalId
 */
export function findExistingIssue(root, state, source, externalId) {
  const key = `${source}:${externalId}`;
  const mapped = state.externalToIssue[key];
  if (mapped) {
    try {
      const view = ghJson(
        ['issue', 'view', String(mapped), '--json', 'number,state,title,body,labels'],
        {
          cwd: root,
        },
      );
      if (view?.state === 'OPEN') {
        return {
          number: view.number,
          title: view.title || '',
          body: view.body || '',
          labels: (view.labels || []).map((item) => item.name),
        };
      }
    } catch {
      // fall through to search
    }
  }
  const marker = intakeMarker(source, externalId);
  for (const issue of listOpenIntakeIssues(root)) {
    if (issue.body.includes(marker) || parseIntakeMarker(issue.body)?.id === externalId) {
      return issue;
    }
  }
  return null;
}

/**
 * Create or comment on an intake ticket. Honours the open-ticket ceiling.
 *
 * @param {string} root
 * @param {import('./state.js').IntakeState} state
 * @param {IntakeTicket} ticket
 * @returns {{ action: 'created'|'commented'|'skipped', issue?: number, reason?: string }}
 */
/**
 * Stable marker for the single "signal seen again" comment per external id.
 * The timestamp stays fixed so the body can be rewritten in place.
 *
 * @param {'sentry'|'grafana'|'aikido'|'quality'} source
 * @param {string} externalId
 */
export function intakeUpdateMarker(source, externalId) {
  return `<!-- intake-update:${source}:${externalId} -->`;
}

/**
 * @param {string} root
 * @param {import('./state.js').IntakeState} state
 * @param {number} issue
 * @param {'sentry'|'grafana'|'aikido'|'quality'} source
 * @param {string} externalId
 * @param {string} body
 */
function upsertSignalUpdateComment(root, state, issue, source, externalId, body) {
  const key = `${source}:${externalId}`;
  const note = [
    intakeUpdateMarker(source, externalId),
    '',
    'Signal seen again by intake.',
    '',
    body,
  ].join('\n');
  const knownId = state.externalUpdateComment?.[key];
  if (knownId) {
    try {
      updateIssueComment(knownId, note, root);
      return;
    } catch {
      // comment may have been deleted; fall through to create
    }
  }
  const created = commentIssue(issue, note, root);
  if (created?.id) {
    state.externalUpdateComment = state.externalUpdateComment || {};
    state.externalUpdateComment[key] = created.id;
  }
}

export function upsertIntakeIssue(root, state, ticket) {
  const existing = findExistingIssue(root, state, ticket.source, ticket.externalId);
  if (existing) {
    upsertSignalUpdateComment(
      root,
      state,
      existing.number,
      ticket.source,
      ticket.externalId,
      ticket.body,
    );
    state.externalToIssue[`${ticket.source}:${ticket.externalId}`] = existing.number;
    return { action: 'commented', issue: existing.number };
  }

  if (ticket.source !== 'quality' && countOpenIntakeIssues(root) >= maxOpenIntakeIssues()) {
    return { action: 'skipped', reason: `open intake issues at cap (${maxOpenIntakeIssues()})` };
  }

  if (ticket.source === 'quality') {
    const openQuality = listOpenIntakeIssues(root).filter((issue) =>
      issue.labels.includes(LABEL_SOURCE_QUALITY),
    );
    if (openQuality.length > 0) {
      commentIssue(openQuality[0].number, ticket.body, root);
      return { action: 'commented', issue: openQuality[0].number };
    }
  }

  const labels = [SOURCE_LABEL[ticket.source]];
  const shipLabel = ticket.ship === 'auto' ? LABEL_SHIP_AUTO : LABEL_SHIP_REVIEW;
  labels.push(shipLabel);
  if (ticket.withGo !== false && ticket.ship === 'auto') {
    labels.push(LABEL_GO);
  }
  if (ticket.withGo === true) {
    if (!labels.includes(LABEL_GO)) {
      labels.push(LABEL_GO);
    }
  }
  if (ticket.planRequired) {
    labels.push(LABEL_PLAN_REQUIRED);
  }

  const body = [intakeMarker(ticket.source, ticket.externalId), '', ticket.body].join('\n');
  const number = createIssue(ticket.title, body, labels, root);
  state.externalToIssue[`${ticket.source}:${ticket.externalId}`] = number;
  return { action: 'created', issue: number };
}

/**
 * Demote ship:auto → ship:review with a reason comment.
 *
 * @param {string} root
 * @param {number} issue
 * @param {string[]} reasons
 */
export function demoteShipAuto(root, issue, reasons) {
  setIssueLabels(issue, [LABEL_SHIP_REVIEW], [LABEL_SHIP_AUTO], root);
  commentIssue(
    issue,
    [
      '<!-- intake:ship-demote -->',
      '',
      'Autonomous merge declined. Diff gate failed:',
      ...reasons.map((reason) => `- ${reason}`),
      '',
      'Label set to `ship:review`. Merge stays on `3. review` for a human.',
    ].join('\n'),
    root,
  );
}
