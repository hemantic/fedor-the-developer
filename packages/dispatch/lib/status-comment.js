import { gh, repoSlug } from './gh.js';
import { formatMergeQueueStatusLines } from './merge-queue-status.js';
import { slotWaiting } from './status.js';

export const DISPATCH_STATUS_MARKER = '<!-- dispatch-status -->';

const STATUS_THROTTLE_MS = 60_000;

/**
 * @param {{ statusCommentAt?: string }} slot
 * @param {{ phaseChanged?: boolean, mergeQueueChanged?: boolean, now?: number }} [opts]
 */
export function shouldUpsertStatusComment(slot, opts = {}) {
  const now = opts.now ?? Date.now();
  if (opts.phaseChanged || opts.mergeQueueChanged) {
    return true;
  }
  const last = slot.statusCommentAt ? Date.parse(slot.statusCommentAt) : 0;
  if (!Number.isFinite(last) || last <= 0) {
    return true;
  }
  return now - last >= STATUS_THROTTLE_MS;
}

/**
 * @param {{
 *   issue?: number,
 *   phase: string,
 *   owner?: string,
 *   resumesUsed?: number,
 *   prepushResumesUsed?: number,
 *   ciLastChanceUsed?: boolean,
 *   lastFailureClass?: string,
 *   needsInputReason?: string,
 *   parkClass?: string,
 * }} slot
 * @param {{
 *   waiting?: string,
 *   prUrl?: string|null,
 *   failureClass?: string|null,
 *   root?: string,
 *   mergeQueueView?: import('./merge-queue-status.js').IssueMergeQueueView|null,
 * }} [extra]
 */
export function formatStatusCommentBody(slot, extra = {}) {
  const waiting =
    extra.waiting ||
    slotWaiting(
      /** @type {import('./registry.js').Slot} */ ({
        phase: slot.phase,
        owner: slot.owner || 'sdk',
        issue: slot.issue || 0,
        branch: '',
        worktree: '',
        resumesUsed: slot.resumesUsed,
        needsInputReason: slot.needsInputReason,
        parkClass: slot.parkClass,
      }),
      null,
      extra.mergeQueueView,
    );
  const lines = [
    DISPATCH_STATUS_MARKER,
    '',
    `**Phase:** \`${slot.phase}\``,
    `**Waiting on:** ${waiting}`,
    `**CI resumes:** ${slot.resumesUsed || 0}` +
      (slot.ciLastChanceUsed ? ' (last chance used)' : ''),
    `**Prepush resumes:** ${slot.prepushResumesUsed || 0}`,
  ];
  const mqLines = formatMergeQueueStatusLines(extra.mergeQueueView);
  if (mqLines.length) {
    lines.push(...mqLines);
  } else if (slot.phase === 'review' && extra.mergeQueueView?.state === 'off_train') {
    lines.push(
      '**Merge queue:** Green on CI — add `land` or comment `/land` when you want it on the next train.',
    );
  }
  if (extra.failureClass || slot.lastFailureClass) {
    lines.push(`**Last failure class:** ${extra.failureClass || slot.lastFailureClass}`);
  }
  if (extra.prUrl) {
    lines.push(`**PR:** ${extra.prUrl}`);
  }
  if (slot.needsInputReason) {
    lines.push('', slot.needsInputReason);
  }
  return lines.join('\n');
}

/**
 * Create or PATCH the single status comment for an issue. Stores the comment
 * id on the slot (`statusCommentId`).
 *
 * @param {number} issue
 * @param {string} body
 * @param {string} root
 * @param {import('./registry.js').Slot} slot
 */
export function upsertStatusComment(issue, body, root, slot) {
  const text = body.includes(DISPATCH_STATUS_MARKER)
    ? body
    : `${DISPATCH_STATUS_MARKER}\n\n${body}`;

  if (!slot.statusCommentId) {
    const found = findStatusCommentId(issue, root);
    if (found) {
      slot.statusCommentId = found;
    }
  }

  if (slot.statusCommentId) {
    try {
      gh(
        [
          'api',
          `repos/{owner}/{repo}/issues/comments/${slot.statusCommentId}`,
          '--method',
          'PATCH',
          '--input',
          '-',
        ],
        { cwd: root, input: JSON.stringify({ body: text }) },
      );
      slot.statusCommentAt = new Date().toISOString();
      return { id: slot.statusCommentId, updated: true };
    } catch (err) {
      if (!/404|Not Found/i.test(String(err.message || err))) {
        throw err;
      }
      slot.statusCommentId = undefined;
    }
  }

  const out = gh(
    ['api', `repos/{owner}/{repo}/issues/${issue}/comments`, '--method', 'POST', '--input', '-'],
    { cwd: root, input: JSON.stringify({ body: text }) },
  );
  let id = null;
  try {
    id = Number(JSON.parse(out).id);
  } catch {
    id = null;
  }
  if (id) {
    slot.statusCommentId = id;
  }
  slot.statusCommentAt = new Date().toISOString();
  return { id, updated: false };
}

/**
 * Best-effort: find an existing status comment if the slot lost its id.
 *
 * @param {number} issue
 * @param {string} root
 * @returns {number|null}
 */
export function findStatusCommentId(issue, root) {
  try {
    const slug = repoSlug(root);
    const out = gh(
      [
        'api',
        `repos/${slug}/issues/${issue}/comments`,
        '--paginate',
        '-q',
        `.[] | select(.body | contains("${DISPATCH_STATUS_MARKER}")) | .id`,
      ],
      { cwd: root },
    );
    if (!out) {
      return null;
    }
    const lines = out
      .trim()
      .split('\n')
      .map((line) => Number(line.trim()))
      .filter((n) => Number.isInteger(n) && n > 0);
    return lines.length ? lines[lines.length - 1] : null;
  } catch {
    return null;
  }
}
