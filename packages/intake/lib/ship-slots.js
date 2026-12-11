import { enqueueLand } from '../../dispatch/lib/land.js';
import { qualityGateState } from '../../dispatch/lib/pr-gate.js';
import { findSlot, loadRegistry } from '../../dispatch/lib/registry.js';
import { commentIssue, gh, ghJson, setIssueLabels } from './gh.js';
import { demoteShipAuto } from './issues.js';
import { LABEL_REVIEW, LABEL_SHIP_AUTO, LABEL_SHIP_REVIEW } from './labels.js';
import { evaluateAutoShip } from './ship-gate.js';

/**
 * List open issues labelled ship:auto that are waiting on review.
 *
 * @param {string} root
 */
export function listShipAutoReviewIssues(root) {
  try {
    const rows = ghJson(
      [
        'issue',
        'list',
        '--state',
        'open',
        '--label',
        LABEL_SHIP_AUTO,
        '--json',
        'number,title,labels',
        '--limit',
        '30',
      ],
      { cwd: root },
    );
    return (rows || []).filter((row) =>
      (row.labels || []).some((label) => label.name === LABEL_REVIEW),
    );
  } catch {
    return [];
  }
}

/**
 * Resolve the open PR that the merge queue will land for this issue.
 * Prefer the dispatch slot branch so the gated files match the land target.
 *
 * @param {string} root
 * @param {number} issue
 */
export function prFilesForIssue(root, issue) {
  try {
    const registry = loadRegistry(root);
    const slot = findSlot(registry, issue);
    if (slot?.branch) {
      const branchPrs = ghJson(
        [
          'pr',
          'list',
          '--head',
          slot.branch,
          '--state',
          'open',
          '--json',
          'number,headRefName,files,statusCheckRollup,mergeable,title,body',
          '--limit',
          '5',
        ],
        { cwd: root },
      );
      if (Array.isArray(branchPrs) && branchPrs[0]) {
        return branchPrs[0];
      }
    }
  } catch {
    // fall through to issue-linked search
  }

  const branchPrs = ghJson(
    [
      'pr',
      'list',
      '--state',
      'open',
      '--json',
      'number,headRefName,files,statusCheckRollup,mergeable,title,body',
      '--limit',
      '50',
    ],
    { cwd: root },
  );
  const byBranch = (branchPrs || []).find((pr) => {
    const head = String(pr.headRefName || '');
    return head === `${issue}-` || head.startsWith(`${issue}-`);
  });
  if (byBranch) {
    return byBranch;
  }

  for (const pr of branchPrs || []) {
    try {
      const view = ghJson(
        [
          'pr',
          'view',
          String(pr.number),
          '--json',
          'body,closingIssuesReferences,files,statusCheckRollup,mergeable,title',
        ],
        { cwd: root },
      );
      const refs = view?.closingIssuesReferences || [];
      if (refs.some((ref) => Number(ref.number) === Number(issue))) {
        return {
          ...pr,
          files: view.files,
          statusCheckRollup: view.statusCheckRollup,
          mergeable: view.mergeable,
          title: view.title,
          body: view.body,
        };
      }
      // Word-boundary match so #12 does not match #123.
      if (new RegExp(`(?:^|\\W)#${issue}(?:\\W|$)`).test(String(view?.body || ''))) {
        return {
          ...pr,
          files: view.files,
          statusCheckRollup: view.statusCheckRollup,
          mergeable: view.mergeable,
          title: view.title,
          body: view.body,
        };
      }
    } catch {
      // try next
    }
  }
  return null;
}

/**
 * Normalize gh pr files field to path strings.
 *
 * @param {unknown} files
 * @returns {string[]}
 */
export function normalizePrFiles(files) {
  if (!Array.isArray(files)) {
    return [];
  }
  return files
    .map((file) => {
      if (typeof file === 'string') {
        return file;
      }
      return file?.path || file?.filename || '';
    })
    .filter(Boolean);
}

/**
 * Auto-merge review slots whose issues carry ship:auto and whose PR diff qualifies.
 *
 * @param {string} root
 * @param {import('./state.js').IntakeState} _state
 */
export async function shipAutoSlots(root, _state) {
  /** @type {number[]} */
  const enqueued = [];
  /** @type {number[]} */
  const demoted = [];
  /** @type {string[]} */
  const errors = [];
  /** @type {number[]} */
  const waiting = [];

  for (const issue of listShipAutoReviewIssues(root)) {
    try {
      const pr = prFilesForIssue(root, issue.number);
      if (!pr) {
        waiting.push(issue.number);
        continue;
      }
      const gate = qualityGateState(pr.statusCheckRollup);
      if (gate !== 'green') {
        waiting.push(issue.number);
        continue;
      }
      if (pr.mergeable === 'CONFLICTING') {
        demoteShipAuto(root, issue.number, ['pull request conflicts with the base branch']);
        demoted.push(issue.number);
        continue;
      }

      let files = normalizePrFiles(pr.files);
      if (files.length === 0) {
        const view = ghJson(['pr', 'view', String(pr.number), '--json', 'files'], { cwd: root });
        files = normalizePrFiles(view?.files);
      }
      if (files.length === 0) {
        const listing = gh(['pr', 'diff', String(pr.number), '--name-only'], { cwd: root });
        files = listing
          .split('\n')
          .map((line) => line.trim())
          .filter(Boolean);
      }
      if (files.length === 0) {
        demoteShipAuto(root, issue.number, ['could not list PR files for the diff gate']);
        demoted.push(issue.number);
        continue;
      }

      const verdict = evaluateAutoShip(files);
      if (!verdict.ok) {
        demoteShipAuto(root, issue.number, verdict.reasons);
        demoted.push(issue.number);
        continue;
      }

      try {
        await enqueueLand({
          root,
          issue: issue.number,
          branch: pr.headRefName || undefined,
          prNumber: pr.number,
        });
        enqueued.push(issue.number);
        commentIssue(
          issue.number,
          `<!-- intake:ship-enqueued -->\n\nEnqueued PR #${pr.number} on the merge queue after green Quality and diff gate.`,
          root,
        );
      } catch (err) {
        const message = String(err.message || err);
        if (/review|CODEOWNERS|required status|protected branch/i.test(message)) {
          setIssueLabels(issue.number, [LABEL_SHIP_REVIEW], [LABEL_SHIP_AUTO], root);
          commentIssue(
            issue.number,
            [
              '<!-- intake:ship-merge-blocked -->',
              '',
              'Autonomous land blocked:',
              '```',
              message.slice(0, 500),
              '```',
              '',
              'Left on `3. review` for a human (or a future GitHub App reviewer).',
            ].join('\n'),
            root,
          );
          demoted.push(issue.number);
        } else {
          errors.push(`#${issue.number}: ${message}`);
        }
      }
    } catch (err) {
      errors.push(`#${issue.number}: ${err.message || err}`);
    }
  }

  // Keep `merged` as an alias for callers that still expect the old key.
  return { enqueued, merged: enqueued, demoted, waiting, errors };
}
