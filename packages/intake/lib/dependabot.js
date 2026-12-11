import { qualityGateState } from '../../dispatch/lib/pr-gate.js';
import { gh, ghJson } from './gh.js';
import { evaluateDependabotShip } from './ship-gate.js';
import { rememberShippedSha } from './state.js';

/**
 * @param {unknown} files
 * @returns {string[]}
 */
function prFilePaths(files) {
  if (!Array.isArray(files)) {
    return [];
  }
  return files
    .map((file) => (typeof file === 'string' ? file : file?.path || file?.filename || ''))
    .filter(Boolean);
}

/**
 * Open Dependabot PRs eligible for autonomous merge.
 *
 * @param {string} root
 * @param {import('./state.js').IntakeState} state
 */
export async function shipDependabot(root, state) {
  /** @type {number[]} */
  const merged = [];
  /** @type {number[]} */
  const skipped = [];
  /** @type {string[]} */
  const errors = [];

  let prs = [];
  try {
    prs =
      ghJson(
        [
          'pr',
          'list',
          '--state',
          'open',
          '--author',
          'app/dependabot',
          '--json',
          'number,title,body,labels,files,statusCheckRollup,mergeable,author',
          '--limit',
          '20',
        ],
        { cwd: root },
      ) || [];
  } catch (err) {
    return { merged, skipped, errors: [String(err.message || err)] };
  }

  for (const pr of prs) {
    try {
      const gate = qualityGateState(pr.statusCheckRollup);
      if (gate !== 'green') {
        skipped.push(pr.number);
        continue;
      }
      if (pr.mergeable === 'CONFLICTING') {
        skipped.push(pr.number);
        continue;
      }

      let files = prFilePaths(pr.files);
      if (files.length === 0) {
        const listing = gh(['pr', 'diff', String(pr.number), '--name-only'], { cwd: root });
        files = listing
          .split('\n')
          .map((line) => line.trim())
          .filter(Boolean);
      }

      const labels = (pr.labels || []).map((label) => label.name || label);
      const verdict = evaluateDependabotShip({
        files,
        title: pr.title || '',
        labels,
        body: pr.body || '',
      });
      if (!verdict.ok) {
        skipped.push(pr.number);
        continue;
      }

      // TODO(dispatch-reliability): enqueue Dependabot PRs via dispatch land.js
      // (enqueueLand) once issue/branch mapping for bot PRs is straightforward.
      // Direct merge remains for now so cooldown-gated dependency bumps still ship.
      gh(['pr', 'merge', String(pr.number), '--merge', '--delete-branch'], {
        cwd: root,
        timeout: 120_000,
      });
      const mergeCommit = fetchMergeCommit(root, pr.number);
      if (mergeCommit) {
        rememberShippedSha(state, mergeCommit);
      }
      merged.push(pr.number);
    } catch (err) {
      errors.push(`PR #${pr.number}: ${err.message || err}`);
    }
  }

  return { merged, skipped, errors };
}

/**
 * @param {string} root
 * @param {number} prNumber
 */
function fetchMergeCommit(root, prNumber) {
  try {
    const view = ghJson(['pr', 'view', String(prNumber), '--json', 'mergeCommit'], { cwd: root });
    return view?.mergeCommit?.oid || null;
  } catch {
    return null;
  }
}
